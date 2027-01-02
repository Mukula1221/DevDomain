package journal

import (
	"bufio"
	"errors"
	"io"
	"os"
	"path/filepath"
)

// Clear 刪掉全部寫完的。還沒結束的留著，不要的話先用 Drop。
func (j *Journal) Clear() error {
	if err := j.apart(); err != nil {
		return err
	}
	j.chores.Lock()
	defer j.chores.Unlock()
	j.forget(j.written()...)
	return nil
}

// Remove 刪掉符合的，真的從檔案拿掉，回傳刪了幾筆。做到一半當掉的話，沒做完的那個檔案還是原本的樣子。
// match 會同時在好幾個 goroutine 裡執行。
func (j *Journal) Remove(match func(*Entry) bool) (n int, err error) {
	if err := j.apart(); err != nil {
		return 0, err
	}
	j.chores.Lock()
	defer j.chores.Unlock()
	for _, f := range j.written() {
		j.mu.Lock()
		now := f.still()
		j.mu.Unlock()
		unwanted := map[int64]bool{}
		places := func(e *Entry) int64 {
			if match(e) {
				return e.place
			}
			return -1
		}
		each(now, false, places, func(at int64) bool {
			if at >= 0 {
				unwanted[at] = true
			}
			return true
		})
		switch {
		case len(unwanted) == 0 && !now.stray:
			continue
		case len(unwanted) == now.count:
			j.forget(f)
		default:
			if err := j.rewrite(f, now, unwanted); err != nil {
				return n, err
			}
		}
		n += len(unwanted)
	}
	return n, nil
}

// apart 換一個新的檔案，之後只動寫滿的。停下來的時候沒有正在寫的檔案，不用換。
func (j *Journal) apart() error {
	<-j.loaded
	if err := j.do(&op{roll: true}); err != nil && j.Err() == nil {
		return err
	}
	return nil
}

// written 是寫滿的檔案。
func (j *Journal) written() []*file {
	j.mu.Lock()
	defer j.mu.Unlock()
	return append([]*file(nil), j.files...)
}

// rewrite 把要留的寫成新的檔案，再換掉舊的。索引檔最後才寫，打開時看到有索引檔的，才算寫完。
func (j *Journal) rewrite(f *file, now file, unwanted map[int64]bool) error {
	next := &file{path: filepath.Join(j.o.Dir, name(f.n, f.gen+1)), n: f.n, gen: f.gen + 1, index: newIndex()}
	if err := next.copyFrom(now, unwanted); err != nil {
		discard([]*file{next})
		return err
	}
	j.mu.Lock()
	found := false
	for i, x := range j.files {
		if x == f { // 做的時候可能剛好過期，被刪掉了
			files := append([]*file(nil), j.files...)
			files[i], found = next, true
			j.files = files
			break
		}
	}
	next.index = nil
	j.generation++
	j.mu.Unlock()
	if !found {
		discard([]*file{next})
	}
	discard([]*file{f})
	return nil
}

func (f *file) copyFrom(old file, unwanted map[int64]bool) (err error) {
	r, err := os.Open(old.path + logExt)
	if err != nil {
		return err
	}
	defer r.Close()
	w, err := os.OpenFile(f.path+logExt, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		if closed := w.Close(); err == nil && !errors.Is(closed, os.ErrClosed) {
			err = closed
		}
	}()
	out := bufio.NewWriterSize(w, 1<<20)
	each(old, false, same, func(e *Entry) bool {
		if unwanted[e.place] {
			return true
		}
		for i, p := range e.parts {
			n := headSize + int64(p.size)
			if _, err = io.Copy(out, io.NewSectionReader(r, p.at, n)); err != nil {
				return false
			}
			e.parts[i].at = f.size
			f.size += n
		}
		b := frame(kindEnd, e.ID, ending(e.At, e.parts), e.State)
		if _, err = out.Write(b); err != nil {
			return false
		}
		f.add(e.ID, f.size, e.At)
		f.size += int64(len(b))
		return true
	})
	if err != nil {
		return err
	}
	if err := errors.Join(out.Flush(), w.Sync(), w.Close()); err != nil {
		return err
	}
	return f.index.save(f)
}
