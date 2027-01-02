package journal

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"devdomain/lang"
)

var nameRE = regexp.MustCompile(`^(\d+)(?:-(\d+))?\.(?:log|idx)$`)

// list 看資料夾裡有哪些檔案，用第幾個找，值是重寫過幾次的。next 是下一個要用第幾個。
func (j *Journal) list() (old map[int][]int, next int) {
	old = map[int][]int{}
	all, err := os.ReadDir(j.o.Dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		j.report(err)
	}
	for _, x := range all {
		if strings.HasPrefix(x.Name(), ".tmp-") { // 索引存到一半就停掉的
			if err := os.Remove(filepath.Join(j.o.Dir, x.Name())); err != nil {
				j.report(err)
			}
			continue
		}
		m := nameRE.FindStringSubmatch(x.Name())
		if m == nil {
			continue
		}
		n, _ := strconv.Atoi(m[1])
		gen, _ := strconv.Atoi(m[2]) // 沒有寫就是 0
		if next = max(next, n); !slices.Contains(old[n], gen) {
			old[n] = append(old[n], gen)
		}
	}
	return old, next + 1
}

// load 讀舊的檔案。從新的往回讀，還沒結束的那幾筆才知道是不是搬到下一個檔案了。
func (j *Journal) load(old map[int][]int) {
	j.chores.Lock()
	defer j.chores.Unlock()
	defer close(j.loaded)
	var ready []*file
	for _, n := range slices.Backward(slices.Sorted(maps.Keys(old))) {
		f, err := j.adopt(n, old[n], ready)
		if err != nil {
			j.report(lang.T("無法讀取「{file}」：{why}", name(n, 0)+logExt, err))
		}
		if f != nil {
			ready = append(ready, f)
		}
	}
	slices.Reverse(ready)
	j.mu.Lock()
	defer j.mu.Unlock()
	if len(ready) > 0 {
		j.files = append(ready, j.files...)
		j.generation++
	}
}

// adopt 挑出要用的那一份。清到一半就停掉時會有兩份，有索引檔的新的那份才算寫完。
func (j *Journal) adopt(n int, gens []int, newer []*file) (*file, error) {
	slices.Sort(gens)
	at := func(gen int) *file { return &file{path: filepath.Join(j.o.Dir, name(n, gen)), n: n, gen: gen} }
	use, whole := at(gens[0]), false
	for _, gen := range gens {
		if f, ok := readIndexHead(at(gen).path); ok {
			f.n, f.gen = n, gen
			use, whole = &f, true
		}
	}
	for _, gen := range gens {
		if gen != use.gen {
			discard([]*file{at(gen)})
		}
	}
	if whole {
		return use, nil
	}
	return j.repair(use, newer)
}

// repair 把沒有正常關掉的檔案補完整：切掉寫到一半的，還沒結束的寫成中途停掉，再做出索引。
func (j *Journal) repair(f *file, newer []*file) (_ *file, err error) {
	w, err := os.OpenFile(f.path+logExt, os.O_RDWR, 0o600)
	if errors.Is(err, os.ErrNotExist) { // 只剩索引檔
		discard([]*file{f})
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() {
		if closed := w.Close(); err == nil {
			err = closed
		}
	}()
	info, err := w.Stat()
	if err != nil {
		return nil, err
	}
	type open struct {
		id    ID
		state part
		parts []part
	}
	running := map[ID]*open{}
	f.index = newIndex()
	f.size, err = scan(w, func(kind Kind, id ID, at int64, data []byte) error {
		x := running[id]
		if x == nil {
			x = &open{id: id}
			running[id] = x
		}
		p := part{kind, at, uint32(len(data))}
		switch kind {
		case kindState:
			x.state = p
		case kindEnd:
			e, err := parseEnd(id, f.path, data)
			if err != nil {
				return err
			}
			f.add(id, at, e.At)
			delete(running, id)
		default:
			x.parts = append(x.parts, p)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if f.size < info.Size() {
		if err := w.Truncate(f.size); err != nil {
			return nil, err
		}
	}
	when := time.UnixMicro(max(info.ModTime().UnixMicro(), f.last))
	var more []byte
	for _, x := range slices.SortedFunc(maps.Values(running), func(a, b *open) int { return int(a.state.at - b.state.at) }) {
		if x.state.kind == 0 || moved(x.id, newer) {
			f.stray = true
			continue
		}
		state, err := readPart(w, x.id, x.state)
		if err != nil {
			return nil, err
		}
		if j.o.Interrupted != nil {
			state = j.o.Interrupted(state, when, func(kind Kind) (n int, size int64) {
				for _, p := range x.parts {
					if p.kind == kind {
						n, size = n+1, size+int64(p.size)
					}
				}
				return n, size
			})
		}
		at := f.size + int64(len(more))
		more = append(more, frame(kindEnd, x.id, ending(when, x.parts), state)...)
		f.add(x.id, at, when)
	}
	if f.count == 0 {
		discard([]*file{f})
		return nil, nil
	}
	if _, err := w.WriteAt(more, f.size); err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(f.path), err)
	}
	f.size += int64(len(more))
	if err := errors.Join(w.Sync(), f.index.save(f)); err != nil {
		return f, err // 索引存不了時先留在記憶體，一樣看得到
	}
	f.index = nil
	return f, nil
}

// moved 是這一筆搬到後面的檔案了。
func moved(id ID, newer []*file) bool {
	return slices.ContainsFunc(newer, func(f *file) bool {
		if f.index != nil {
			_, ok := f.index.by[id]
			return ok
		}
		r, err := os.Open(f.path + indexExt)
		if err != nil {
			return false
		}
		defer r.Close()
		_, ok, err := search(r, f.count, id, id)
		return ok && err == nil
	})
}
