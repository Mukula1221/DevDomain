package journal

import (
	"bytes"
	"encoding/binary"
	"io"
	"os"
	"slices"

	"github.com/Mukula1221/Gokula/filesys"
)

// index 是一個檔案裡每一筆的「結束」在哪裡。正在寫的檔案才放在記憶體，寫滿的存成旁邊的 .idx。
type index struct {
	by    map[ID]int64
	order []int64 // 照結束的順序
}

func newIndex() *index { return &index{by: map[ID]int64{}} }

func (x *index) add(id ID, at int64) {
	if old, ok := x.by[id]; ok { // 編號一樣的只留新的，兩份清單的筆數才會一樣
		x.order = slices.DeleteFunc(slices.Clone(x.order), func(at int64) bool { return at == old })
	}
	x.by[id] = at
	x.order = append(x.order, at)
}

// 索引檔：開頭是記號 8、內容檔多大 8、有幾筆 8、最早和最晚的時間各 8、stray 8。
// 接著是照編號排的（編號 16、位置 8），再來是照時間排的（位置 8）。
var magic = []byte("DDINDEX1")

const indexHead, byID, byTime = 48, 24, 8

func indexSize(count int) int64 { return indexHead + int64(count)*(byID+byTime) }

func (x *index) save(f *file) error {
	type pair struct {
		id ID
		at int64
	}
	all := make([]pair, 0, len(x.by))
	for id, at := range x.by {
		all = append(all, pair{id, at})
	}
	slices.SortFunc(all, func(a, b pair) int { return bytes.Compare(a.id[:], b.id[:]) })
	b := make([]byte, 0, indexSize(len(all)))
	b = append(b, magic...)
	stray := int64(0)
	if f.stray {
		stray = 1
	}
	for _, n := range []int64{f.size, int64(len(all)), f.first, f.last, stray} {
		b = binary.LittleEndian.AppendUint64(b, uint64(n))
	}
	for _, p := range all {
		b = append(b, p.id[:]...)
		b = binary.LittleEndian.AppendUint64(b, uint64(p.at))
	}
	for _, at := range x.order {
		b = binary.LittleEndian.AppendUint64(b, uint64(at))
	}
	return filesys.WriteFile(f.path+indexExt, b, 0o600)
}

// readIndexHead 看索引檔是不是這個內容檔的。不是的話要重做。
func readIndexHead(path string) (f file, ok bool) {
	r, err := os.Open(path + indexExt)
	if err != nil {
		return file{}, false
	}
	defer r.Close()
	b := make([]byte, indexHead)
	if _, err := io.ReadFull(r, b); err != nil || !bytes.Equal(b[:8], magic) {
		return file{}, false
	}
	n := func(i int) int64 { return int64(binary.LittleEndian.Uint64(b[i:])) }
	f = file{path: path, size: n(8), count: int(n(16)), first: n(24), last: n(32), stray: n(40) != 0}
	log, err := os.Stat(path + logExt)
	if err != nil || log.Size() != f.size {
		return file{}, false
	}
	info, err := r.Stat()
	return f, err == nil && info.Size() == indexSize(f.count)
}

// search 在索引檔裡找編號在 low 和 high 之間的第一筆。先用二分法縮小到一塊，再整塊讀進來，不用把整份放進記憶體。
func search(r io.ReaderAt, count int, low, high ID) (at int64, ok bool, err error) {
	const block = 128
	from, to := 0, count // 第一個不小於 low 的在這中間
	var key ID
	for to-from > block {
		mid := (from + to) / 2
		if _, err := r.ReadAt(key[:], indexHead+int64(mid)*byID); err != nil {
			return 0, false, err
		}
		if bytes.Compare(key[:], low[:]) < 0 {
			from = mid + 1
		} else {
			to = mid
		}
	}
	b := make([]byte, (min(to+1, count)-from)*byID)
	if _, err := r.ReadAt(b, indexHead+int64(from)*byID); err != nil {
		return 0, false, err
	}
	for ; len(b) > 0; b = b[byID:] {
		if bytes.Compare(b[:16], low[:]) >= 0 {
			return int64(binary.LittleEndian.Uint64(b[16:])), bytes.Compare(b[:16], high[:]) <= 0, nil
		}
	}
	return 0, false, nil
}

// between 跟 search 一樣，在記憶體裡找。
func (x *index) between(low, high ID) (at int64, ok bool) {
	if low == high {
		at, ok = x.by[low]
		return at, ok
	}
	var first ID
	for id, place := range x.by {
		if bytes.Compare(id[:], low[:]) >= 0 && bytes.Compare(id[:], high[:]) <= 0 && (!ok || bytes.Compare(id[:], first[:]) < 0) {
			first, at, ok = id, place, true
		}
	}
	return at, ok
}

// readOrder 讀照時間排的第 from 到 to 個。
func readOrder(r io.ReaderAt, count, from, to int) ([]int64, error) {
	b := make([]byte, (to-from)*byTime)
	if _, err := r.ReadAt(b, indexHead+int64(count)*byID+int64(from)*byTime); err != nil {
		return nil, err
	}
	out := make([]int64, to-from)
	for i := range out {
		out[i] = int64(binary.LittleEndian.Uint64(b[i*byTime:]))
	}
	return out, nil
}
