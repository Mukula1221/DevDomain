// Package journal 把資料一段一段接在檔案後面，寫進檔案才回來。同時來的合成一次寫。
//
// 寫進檔案是交給作業系統，程式當掉也不會不見。另外每隔一段時間請作業系統存進磁碟，斷電時最多少掉這段時間的。
package journal

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"iter"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"devdomain/lang"
)

const logExt, indexExt = ".log", ".idx"

var (
	ErrFull   = lang.T("已達總大小上限")
	ErrSlow   = lang.T("磁碟沒有回應")
	errClosed = errors.New("the journal is closed")
	errLost   = errors.New("the journal stopped while this was being written")
)

// Limits 是最多留多少，之後可以用 SetLimits 改。
type Limits struct {
	File  int64         // 一個檔案最大多少
	Total int64         // 全部加起來最大多少，0 是不限
	Hold  time.Duration // 留多久，0 是不刪除
	Sync  time.Duration // 多久存進磁碟一次
	Wait  time.Duration // 一次寫入最多等多久
}

// file 是一個檔案最多多大。總量不大時用小一點的，刪掉最舊的一個才不會少掉太多。
func (l Limits) file() int64 {
	if l.Total > 0 {
		return min(l.File, l.Total/4)
	}
	return l.File
}

// age 是一個檔案最多寫多久。刪除是整個檔案一起刪，放太久的話，舊的會跟著新的一起留著。
func (l Limits) age() time.Duration { return max(l.Hold/14, time.Minute) }

type Options struct {
	Dir    string
	Limits Limits
	// Interrupted 把還沒結束的樣子換成中途停掉的。上一次沒有正常關掉時才會用到。
	// when 是大概什麼時候停掉的，kept 是某一種留下幾段、多大。
	Interrupted func(state []byte, when time.Time, kept func(Kind) (n int, size int64)) []byte
	// Failed 是寫不進去，已經停下來了。要等 Resume 才會再寫。
	Failed func(error)
	// Report 是某個舊檔案讀不出來，不影響其他的。
	Report func(error)
}

// file 是一個寫滿的檔案。放進 Journal.files 之後，只有 index 會改。
type file struct {
	path        string // 不含副檔名
	n, gen      int    // 第幾個檔案、清除時重寫過幾次
	size        int64
	count       int
	first, last int64  // 最早和最晚的一筆什麼時候結束，微秒
	stray       bool   // 裡面有不在索引裡的內容：搬到下一個檔案的，或不要了的。清除時要一起拿掉
	index       *index // 存成索引檔之後是 nil
}

func (f *file) used() int64 {
	if f.count == 0 {
		return f.size
	}
	return f.size + indexSize(f.count)
}

func (f *file) add(id ID, at int64, when time.Time) {
	f.index.add(id, at)
	us := when.UnixMicro()
	if f.count == 0 {
		f.first, f.last = us, us
	}
	f.count = len(f.index.order)
	f.first, f.last = min(f.first, us), max(f.last, us)
}

// current 是正在寫的檔案。w 和 carried 只有 run 在用。
type current struct {
	file
	w       *os.File
	carried int64 // 從上一個檔案搬過來的有多大
	born    time.Time
	dirty   bool // 還有沒存進磁碟的
}

type Journal struct {
	o     Options
	write func(*os.File, []byte) (int, error) // 測試用來模擬磁碟出錯
	sync  func(*os.File) error

	in     chan *op
	broke  chan struct{} // 出錯了，請 run 收尾
	quit   chan struct{}
	ended  chan struct{} // run 做完了
	loaded chan struct{}
	work   sync.WaitGroup
	once   sync.Once

	chores sync.Mutex // 讀舊檔案、存索引、清除，一次只做一件。要先拿這個再拿 mu

	mu         sync.Mutex
	limits     Limits
	files      []*file // 寫滿的，舊的在前面
	now        *current
	next       int
	items      map[*Item]bool
	err        error
	generation int64
}

// Open 馬上就能寫。舊的檔案在背景讀，讀好之前找不到舊的。
func Open(o Options) *Journal {
	j := prepare(o)
	j.start()
	return j
}

func prepare(o Options) *Journal {
	return &Journal{
		o: o, limits: o.Limits, write: (*os.File).Write, sync: (*os.File).Sync, items: map[*Item]bool{},
		in: make(chan *op, 256), broke: make(chan struct{}, 1), quit: make(chan struct{}), ended: make(chan struct{}), loaded: make(chan struct{}),
	}
}

func (j *Journal) start() {
	old, next := j.list()
	j.next = next
	j.work.Go(j.run)
	j.work.Go(j.keep)
	j.work.Go(func() { j.load(old) })
}

// Close 寫完手上的才回來。還沒結束的，下次打開時會寫成中途停掉。
func (j *Journal) Close() error {
	j.once.Do(func() { close(j.quit) })
	j.work.Wait()
	return nil
}

func (j *Journal) SetLimits(l Limits) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.limits = l
}

// Err 是為什麼停下來，沒有停是 nil。
func (j *Journal) Err() error {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.err
}

// Resume 在停下來之後再試一次，從新的檔案開始。
func (j *Journal) Resume() {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.err != errClosed {
		j.err = nil
	}
}

// Generation 變了，代表有寫好的被刪掉，或舊的檔案剛讀好。
func (j *Journal) Generation() int64 {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.generation
}

// Usage 是寫完的有幾筆，全部的檔案用了多少。
func (j *Journal) Usage() (count int, bytes int64) {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.usage()
}

func (j *Journal) usage() (count int, bytes int64) {
	for _, f := range j.files {
		count, bytes = count+f.count, bytes+f.used()
	}
	if j.now != nil {
		count, bytes = count+j.now.count, bytes+j.now.used()
	}
	return count, bytes
}

// op 是請 run 做的一件事。
type op struct {
	item  *Item
	kind  Kind
	frame []byte // 準備好的一段。結束的那一段要等 run 知道各段在哪裡才做得出來
	drop  int    // 先丟掉幾段同一種的
	begin bool
	end   bool
	at    time.Time
	state []byte
	roll  bool // 換下一個檔案
	done  chan error
}

// do 等到寫好，或等太久。
func (j *Journal) do(o *op) error {
	j.mu.Lock()
	err, wait := j.err, j.limits.Wait
	j.mu.Unlock()
	if err != nil {
		return err
	}
	o.done = make(chan error, 1)
	late := time.NewTimer(wait)
	defer late.Stop()
	select {
	case j.in <- o:
	case <-late.C:
		return j.fail(ErrSlow)
	case <-j.quit:
		return errClosed
	}
	select {
	case err := <-o.done:
		return err
	case <-late.C:
		return j.fail(ErrSlow)
	case <-j.ended:
		return errClosed
	}
}

// fail 停下來。只有第一個原因算數，回傳的就是那一個。
func (j *Journal) fail(why error) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.err != nil {
		return j.err
	}
	j.err = why
	select {
	case j.broke <- struct{}{}:
	default:
	}
	if j.o.Failed != nil {
		go j.o.Failed(why)
	}
	return why
}

const mostTogether = 1 << 20 // 一次最多合在一起寫多少

// run 是唯一會寫檔的。正在寫的時候又來的，下一次一起寫。
func (j *Journal) run() {
	defer close(j.ended)
	for {
		select {
		case o := <-j.in:
			j.gather(o)
		case <-j.broke:
			j.abandon()
		case <-j.quit:
			for {
				select {
				case o := <-j.in:
					j.gather(o)
					continue
				default:
				}
				break
			}
			j.finish()
			return
		}
	}
}

func (j *Journal) gather(o *op) {
	b := batch{j: j}
	for {
		b.add(o)
		if b.size < mostTogether {
			select {
			case o = <-j.in:
				continue
			default:
			}
		}
		b.flush()
		return
	}
}

// batch 是合在一起寫的那幾段。
type batch struct {
	j    *Journal
	ops  []*op
	size int
}

func (b *batch) add(o *op) {
	if o.roll {
		b.flush()
		o.done <- b.j.roll()
		return
	}
	// 結束的那一段要寫前面幾段在哪裡，所以前面的要先寫好
	if o.end && slices.ContainsFunc(b.ops, func(x *op) bool { return x.item == o.item }) {
		b.flush()
	}
	if o.end {
		b.j.mu.Lock()
		parts := slices.Clone(o.item.parts)
		b.j.mu.Unlock()
		o.frame = frame(kindEnd, o.item.id, ending(o.at, parts), o.state)
	}
	b.ops = append(b.ops, o)
	b.size += len(o.frame)
}

func (b *batch) flush() {
	if len(b.ops) == 0 {
		return
	}
	err := b.j.put(b.ops, b.size)
	for _, o := range b.ops {
		o.done <- err
	}
	b.ops, b.size = nil, 0
}

func (j *Journal) put(ops []*op, size int) error {
	before := j.now
	if err := j.room(int64(size + len(ops)*(byID+byTime))); err != nil {
		return err
	}
	if j.now != before { // 換了檔案，搬過來的幾段位置不一樣了
		for _, o := range ops {
			if o.end {
				j.mu.Lock()
				parts := slices.Clone(o.item.parts)
				j.mu.Unlock()
				o.frame = frame(kindEnd, o.item.id, ending(o.at, parts), o.state)
			}
		}
	}
	all := ops[0].frame
	if len(ops) > 1 {
		all = make([]byte, 0, size)
		for _, o := range ops {
			all = append(all, o.frame...)
		}
	}
	n := j.now
	if err := j.append(n, all); err != nil {
		return err
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.err != nil { // 寫到一半就等太久，已經說停下來了
		return j.err
	}
	at := n.size
	for _, o := range ops {
		o.item.wrote(j, o, at)
		at += int64(len(o.frame))
	}
	n.size, n.dirty = at, true
	return nil
}

func (j *Journal) append(c *current, b []byte) error {
	n, err := j.write(c.w, b)
	if err == nil && n < len(b) {
		err = io.ErrShortWrite
	}
	if err != nil {
		return j.fail(err)
	}
	return nil
}

// room 確定有檔案可以寫，而且再寫 more 個 byte 不會超過上限。
func (j *Journal) room(more int64) error {
	j.mu.Lock()
	err, l := j.err, j.limits
	j.mu.Unlock()
	if err != nil {
		return err
	}
	// 搬過來的就很大時，至少要再寫半個檔案才換下一個，不然會一直換
	if most := l.file(); j.now != nil && j.now.size+more > max(most, j.now.carried+most/2) {
		if err := j.roll(); err != nil {
			return err
		}
	}
	if j.now == nil {
		c, err := j.create()
		if err != nil {
			return err
		}
		j.mu.Lock()
		j.now = c
		j.mu.Unlock()
	}
	if l.Total == 0 {
		return nil
	}
	// 換檔案時搬過來的也算，所以換完才看
	j.mu.Lock()
	var old []*file
	_, used := j.usage()
	for full := used+more > l.Total; full && l.Hold > 0 && len(j.files) > 0; full = used+more > l.Total {
		old = append(old, j.files[0])
		j.files = j.files[1:]
		j.generation++
		_, used = j.usage()
	}
	j.mu.Unlock()
	if l.Hold == 0 && used+more > l.Total { // 選了不刪除
		return j.fail(ErrFull)
	}
	j.work.Go(func() { discard(old) }) // 刪很大的檔案要一點時間，不能讓寫的人等
	return nil
}

func name(n, gen int) string {
	if gen == 0 {
		return fmt.Sprintf("%08d", n)
	}
	return fmt.Sprintf("%08d-%d", n, gen)
}

func (j *Journal) create() (*current, error) {
	if err := os.MkdirAll(j.o.Dir, 0o700); err != nil {
		return nil, j.fail(err)
	}
	j.mu.Lock()
	n := j.next
	j.next++
	j.mu.Unlock()
	path := filepath.Join(j.o.Dir, name(n, 0))
	w, err := os.OpenFile(path+logExt, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if err != nil {
		return nil, j.fail(err)
	}
	return &current{file: file{path: path, n: n, index: newIndex()}, w: w, born: time.Now()}, nil
}

// roll 寫完目前的檔案。還沒結束的先在下一個檔案寫一份，舊檔案刪掉之後才不會少掉前面。
// 沒有的話先不開，等到有東西要寫。
func (j *Journal) roll() error {
	old := j.now
	if old == nil || old.size == old.carried && old.count == 0 && !old.stray {
		return j.Err()
	}
	type move struct {
		item  *Item
		state part
		parts []part
	}
	var moves []move
	j.mu.Lock()
	for i := range j.items {
		moves = append(moves, move{i, i.state, slices.Clone(i.parts)})
	}
	if len(moves) == 0 {
		j.close(old, nil)
		j.mu.Unlock()
		return nil
	}
	j.mu.Unlock()
	next, err := j.create()
	if err != nil {
		return err
	}
	var all []byte
	bring := func(p part) (part, error) {
		b := make([]byte, headSize+int(p.size))
		if _, err := old.w.ReadAt(b, p.at); err != nil {
			return p, j.fail(err)
		}
		p.at = next.size + int64(len(all))
		if all = append(all, b...); len(all) < mostTogether {
			return p, nil
		}
		err := j.append(next, all)
		next.size, all = next.size+int64(len(all)), all[:0]
		return p, err
	}
	bringAll := func() error {
		for k, m := range moves {
			for i, p := range m.parts {
				if m.parts[i], err = bring(p); err != nil {
					return err
				}
			}
			if moves[k].state, err = bring(m.state); err != nil {
				return err
			}
		}
		if len(all) == 0 {
			return nil
		}
		next.size += int64(len(all))
		return j.append(next, all)
	}
	if err := bringAll(); err != nil {
		next.w.Close()
		discard([]*file{&next.file})
		return err
	}
	next.carried, next.dirty = next.size, next.size > 0
	j.mu.Lock()
	for _, m := range moves {
		m.item.state, m.item.parts, m.item.path = m.state, m.parts, next.path
	}
	j.close(old, next)
	j.mu.Unlock()
	return nil
}

// close 換成寫 next。要拿著 mu。
func (j *Journal) close(old, next *current) {
	old.stray = old.stray || next != nil
	j.files = append(j.files, &old.file)
	j.now = next
	j.work.Go(func() { j.settle(&old.file, old.w) })
}

// settle 把寫滿的檔案存進磁碟，再存索引。
func (j *Journal) settle(f *file, w *os.File) {
	j.chores.Lock()
	defer j.chores.Unlock()
	err := j.sync(w)
	if closed := w.Close(); err == nil {
		err = closed
	}
	if err != nil {
		j.fail(err)
		return
	}
	if err := j.saveIndex(f); err != nil {
		j.fail(err)
	}
}

func (j *Journal) saveIndex(f *file) error {
	if f.count == 0 { // 裡面的都還沒結束，已經搬到下一個檔案了
		j.forget(f)
		return nil
	}
	if err := f.index.save(f); err != nil {
		return err
	}
	j.mu.Lock()
	still := slices.Contains(j.files, f)
	if still {
		f.index = nil
	}
	j.mu.Unlock()
	if !still { // 存的時候剛好被刪掉
		discard([]*file{f})
	}
	return nil
}

// forget 刪掉這幾個檔案。正在讀的人會讀不到，當成這一筆已經不見了。
func (j *Journal) forget(old ...*file) {
	j.mu.Lock()
	j.files = slices.DeleteFunc(slices.Clone(j.files), func(f *file) bool { return slices.Contains(old, f) })
	if slices.ContainsFunc(old, func(f *file) bool { return f.count > 0 }) {
		j.generation++
	}
	j.mu.Unlock()
	discard(old)
}

func discard(old []*file) {
	for _, f := range old {
		for _, ext := range []string{indexExt, logExt} {
			if err := os.Remove(f.path + ext); err != nil && !errors.Is(err, os.ErrNotExist) {
				log.Printf("remove %s: %v", filepath.Base(f.path+ext), err)
			}
		}
	}
}

// abandon 在出錯之後收尾。已經寫好的還要看得到，還沒結束的就斷了。
func (j *Journal) abandon() {
	c := j.now
	j.mu.Lock()
	for i := range j.items {
		i.lost = true
	}
	lost := len(j.items)
	clear(j.items)
	if c == nil {
		j.mu.Unlock()
		return
	}
	j.now, c.stray = nil, c.stray || lost > 0
	if c.count > 0 || lost > 0 {
		j.files = append(j.files, &c.file)
	}
	j.mu.Unlock()
	// 切掉寫到一半的。切不掉也沒關係，下次打開時會再切一次。沒有索引檔，那時候會從頭檢查
	err := c.w.Truncate(c.size)
	if err = errors.Join(err, c.w.Close()); err != nil {
		log.Printf("close %s: %v", filepath.Base(c.path), err)
	}
	if c.count == 0 && lost == 0 {
		discard([]*file{&c.file})
	}
}

// finish 是正常關掉。
func (j *Journal) finish() {
	j.mu.Lock()
	err, left := j.err, len(j.items)
	c := j.now
	j.err, j.now = errClosed, nil
	j.mu.Unlock()
	if err != nil || c == nil {
		return
	}
	if err := errors.Join(j.sync(c.w), c.w.Close()); err != nil {
		j.report(err)
		return
	}
	j.mu.Lock()
	j.files = append(j.files, &c.file)
	j.mu.Unlock()
	if left > 0 { // 沒有索引檔，下次打開時會把這幾筆寫成中途停掉
		return
	}
	j.chores.Lock()
	defer j.chores.Unlock()
	if err := j.saveIndex(&c.file); err != nil {
		j.report(err)
	}
}

func (j *Journal) report(err error) {
	if j.o.Report != nil {
		j.o.Report(err)
	}
}

// keep 定時存進磁碟，和刪掉過期的。
func (j *Journal) keep() {
	for looked := time.Now(); ; {
		j.mu.Lock()
		every := j.limits.Sync
		j.mu.Unlock()
		select {
		case <-j.quit:
			return
		case <-time.After(every):
		}
		j.flush()
		if now := time.Now(); now.Sub(looked) >= time.Second {
			looked = now
			j.tidy(now)
		}
	}
}

func (j *Journal) flush() {
	j.mu.Lock()
	c := j.now
	if j.err != nil || c == nil || !c.dirty {
		j.mu.Unlock()
		return
	}
	c.dirty = false
	j.mu.Unlock()
	// 剛好換了檔案，那邊會自己存
	if err := j.sync(c.w); err != nil && !errors.Is(err, os.ErrClosed) {
		j.fail(err)
	}
}

// tidy 換掉放太久的檔案，刪掉過期的。
func (j *Journal) tidy(now time.Time) {
	j.mu.Lock()
	l := j.limits
	aged := j.err == nil && l.Hold > 0 && j.now != nil && j.now.size > 0 && now.Sub(j.now.born) > l.age()
	j.mu.Unlock()
	if l.Hold == 0 {
		return
	}
	if aged {
		j.do(&op{roll: true}) // 換不了的話已經停下來，也說了原因
	}
	j.mu.Lock()
	var old []*file
	for _, f := range j.files {
		if f.count > 0 && f.last < now.Add(-l.Hold).UnixMicro() {
			old = append(old, f)
		}
	}
	j.mu.Unlock()
	if len(old) > 0 {
		j.forget(old...)
	}
}

// Item 是正在寫的一筆。
type Item struct {
	j  *Journal
	id ID

	// 這幾個要拿著 j.mu 才能讀寫
	path  string
	state part
	parts []part
	gone  bool // 結束或清掉了，之後來的都不用寫
	lost  bool // 寫到一半就停下來了
}

// Begin 開始寫一筆。
func (j *Journal) Begin(id ID, state []byte) (*Item, error) {
	i := &Item{j: j, id: id}
	return i, j.do(&op{item: i, begin: true, kind: kindState, frame: frame(kindState, id, state)})
}

func (i *Item) put(o *op) error {
	i.j.mu.Lock()
	gone, lost := i.gone, i.lost
	i.j.mu.Unlock()
	if gone {
		return nil
	}
	if lost {
		return cmp.Or(i.j.Err(), errLost)
	}
	o.item = i
	return i.j.do(o)
}

// State 換成新的樣子。當掉的話，留下的就是最後一份。
func (i *Item) State(state []byte) error {
	return i.put(&op{kind: kindState, frame: frame(kindState, i.id, state)})
}

// Add 接上一段。
func (i *Item) Add(kind Kind, data []byte) error { return i.Replace(kind, data, 0) }

// Replace 接上一段，並且不要最舊的 drop 段同一種的。
func (i *Item) Replace(kind Kind, data []byte, drop int) error {
	return i.put(&op{kind: kind, frame: frame(kind, i.id, data), drop: drop})
}

// Seal 結束這一筆，之後就找得到。
func (i *Item) Seal(at time.Time, state []byte) error {
	return i.put(&op{kind: kindEnd, end: true, at: at, state: state})
}

// Drop 不要這一筆了。已經寫的那幾段還在檔案裡，要用 Clear 或 Remove 才會拿掉。
func (i *Item) Drop() {
	i.j.mu.Lock()
	defer i.j.mu.Unlock()
	i.gone = true
	delete(i.j.items, i)
	if now := i.j.now; now != nil && now.path == i.path {
		now.stray = true
	}
}

// wrote 是這一段寫好了。要拿著 j.mu。
func (i *Item) wrote(j *Journal, o *op, at int64) {
	if i.gone {
		j.now.stray = true
		return
	}
	p := part{o.kind, at, uint32(len(o.frame) - headSize)}
	switch {
	case o.end:
		j.now.add(i.id, at, o.at)
		i.gone = true
		delete(j.items, i)
	case o.kind == kindState:
		i.state, i.path = p, j.now.path
		if o.begin {
			j.items[i] = true
		}
	default:
		i.parts = slices.DeleteFunc(i.parts, func(x part) bool {
			old := x.kind == o.kind && o.drop > 0
			if old {
				o.drop--
			}
			return old
		})
		i.parts = append(i.parts, p)
	}
}

// Read 讀某一種的每一段，照寫的順序。
func (i *Item) Read(kind Kind) ([][]byte, error) {
	i.j.mu.Lock()
	path, parts := i.path, slices.Clone(i.parts)
	i.j.mu.Unlock()
	return read(path, i.id, parts, kind)
}

// Read 讀某一種的每一段，照寫的順序。
func (e *Entry) Read(kind Kind) ([][]byte, error) { return read(e.path, e.ID, e.parts, kind) }

func read(path string, id ID, parts []part, kind Kind) (out [][]byte, err error) {
	if !slices.ContainsFunc(parts, func(p part) bool { return p.kind == kind }) {
		return nil, nil
	}
	f, err := os.Open(path + logExt)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	for _, p := range parts {
		if p.kind != kind {
			continue
		}
		b, err := readPart(f, id, p)
		if err != nil {
			return out, err
		}
		out = append(out, b)
	}
	return out, nil
}

// view 是某一刻的檔案清單，新的在前面。拿到之後不用再拿鎖。
func (j *Journal) view() (out []file) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.now != nil {
		out = append(out, j.now.still())
	}
	for _, f := range slices.Backward(j.files) {
		out = append(out, f.still())
	}
	return out
}

// still 複製一份，之後再加的不會出現。by 會一直改，所以不能帶走。
func (f *file) still() file {
	c := *f
	if f.index != nil {
		c.index = &index{order: f.index.order[:f.count:f.count]}
	}
	return c
}

// Find 找寫完的一筆。near 是大概什麼時候結束的，不知道就給零。
func (j *Journal) Find(id ID, near time.Time) (*Entry, bool) { return j.between(id, id, near) }

// Between 找編號在 low 和 high 之間的，有好幾筆時是其中一筆。
func (j *Journal) Between(low, high ID) (*Entry, bool) { return j.between(low, high, time.Time{}) }

func (j *Journal) between(low, high ID, near time.Time) (*Entry, bool) {
	const slack = int64(time.Minute / time.Microsecond)
	for range 3 { // 清除時會換成新的檔案，剛好碰到就再找一次
		again := false
		for _, f := range j.view() {
			if at := near.UnixMicro(); f.count == 0 || !near.IsZero() && (at < f.first-slack || at > f.last+slack) {
				continue
			}
			e, err := j.find(f, low, high)
			if e != nil {
				return e, true
			}
			again = again || err != nil
		}
		if !again {
			break
		}
	}
	return nil, false
}

func (j *Journal) find(f file, low, high ID) (*Entry, error) {
	at, ok, inMemory := j.lookup(f, low, high)
	if !inMemory {
		r, err := os.Open(f.path + indexExt)
		if err != nil {
			return nil, err
		}
		defer r.Close()
		if at, ok, err = search(r, f.count, low, high); err != nil {
			return nil, err
		}
	}
	if !ok {
		return nil, nil
	}
	r, err := os.Open(f.path + logExt)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return readEnd(r, f.path, at)
}

// lookup 在記憶體的索引裡找。拿到 f 之後，它的索引可能剛好存成檔案了。
func (j *Journal) lookup(f file, low, high ID) (at int64, ok, inMemory bool) {
	if f.index == nil {
		return 0, false, false
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	x := f.index
	if j.now != nil && j.now.path == f.path {
		x = j.now.index
	} else if i := slices.IndexFunc(j.files, func(x *file) bool { return x.path == f.path }); i >= 0 {
		x = j.files[i].index
	}
	if x == nil || x.by == nil {
		return 0, false, false
	}
	at, ok = x.between(low, high)
	return at, ok, true
}

// Newest 是 until 之前結束的，新的在前面。until 是零就是全部。
func (j *Journal) Newest(until time.Time) iter.Seq[*Entry] { return NewestAs(j, until, same) }

// Oldest 是 since 之後結束的，舊的在前面。since 是零就是全部。
func (j *Journal) Oldest(since time.Time) iter.Seq[*Entry] { return OldestAs(j, since, same) }

func same(e *Entry) *Entry { return e }

// NewestAs 跟 Newest 一樣，每一筆先換成 as 的結果。as 會同時在好幾個 goroutine 裡執行，順序不變。
func NewestAs[T any](j *Journal, until time.Time, as func(*Entry) T) iter.Seq[T] {
	return func(yield func(T) bool) {
		for _, f := range j.view() {
			if !until.IsZero() && f.first >= until.UnixMicro() {
				continue
			}
			if !each(f, true, as, yield) {
				return
			}
		}
	}
}

// OldestAs 跟 Oldest 一樣，每一筆先換成 as 的結果。
func OldestAs[T any](j *Journal, since time.Time, as func(*Entry) T) iter.Seq[T] {
	return func(yield func(T) bool) {
		for _, f := range slices.Backward(j.view()) {
			if !since.IsZero() && f.last < since.UnixMicro() {
				continue
			}
			if !each(f, false, as, yield) {
				return
			}
		}
	}
}

// each 一批一批讀，照順序給。檔案讀到一半被刪掉，就當成後面的都不見了。回傳 false 是 yield 說不用了。
func each[T any](f file, newest bool, as func(*Entry) T, yield func(T) bool) bool {
	r, err := os.Open(f.path + logExt)
	if err != nil {
		return true
	}
	defer r.Close()
	some := func(from, to int) ([]int64, error) { return f.index.order[from:to], nil }
	if f.index == nil {
		x, err := os.Open(f.path + indexExt)
		if err != nil {
			return true
		}
		defer x.Close()
		some = func(from, to int) ([]int64, error) { return readOrder(x, f.count, from, to) }
	}
	// 第一批少一點，只要最新幾筆的不用等。後面的多一點，才不會一直等最慢的那一個
	for done, step := 0, 128; done < f.count; done, step = done+step, min(step*4, 4096) {
		from, to := done, min(done+step, f.count)
		if newest {
			from, to = f.count-to, f.count-from
		}
		places, err := some(from, to)
		if err != nil {
			return true
		}
		if newest {
			places = slices.Clone(places)
			slices.Reverse(places)
		}
		for _, x := range together(places, func(at int64) *T {
			e, err := readEnd(r, f.path, at)
			if err != nil {
				return nil
			}
			x := as(e)
			return &x
		}) {
			if x != nil && !yield(*x) {
				return false
			}
		}
	}
	return true
}

// together 同時做好幾個，結果照原本的順序。
func together[A, B any](in []A, do func(A) B) []B {
	const atOnce = 32 // 一次拿幾個
	out := make([]B, len(in))
	var next atomic.Int64
	var wait sync.WaitGroup
	for range min(runtime.GOMAXPROCS(0), 8, (len(in)+atOnce-1)/atOnce) {
		wait.Go(func() {
			for {
				to := int(next.Add(atOnce))
				if to-atOnce >= len(in) {
					return
				}
				for i := to - atOnce; i < min(to, len(in)); i++ {
					out[i] = do(in[i])
				}
			}
		})
	}
	wait.Wait()
	return out
}
