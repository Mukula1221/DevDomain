package bench

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"slices"

	"devdomain/lang"
	"github.com/Mukula1221/Gokula/filesys"
)

const schema = 1

type saved struct {
	Schema int      `json:"schema"`
	Runs   []Result `json:"runs"` // 新的在前面
}

// Book 是最近量過的，存成一個檔案。網頁和指令是不同的程式，要一起用。
type Book struct{ Path string }

// List 是全部的，新的在前面。
func (b Book) List() ([]Result, error) {
	text, err := os.ReadFile(b.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return []Result{}, nil
	}
	if err != nil {
		return nil, err
	}
	var s saved
	if err := json.Unmarshal(text, &s); err != nil {
		return nil, lang.T("無法讀取測試結果：{why}", err)
	}
	return append([]Result{}, s.Runs...), nil
}

// Add 記下一次，回傳有編號的。每個網域最多留 keep 次，0 是不刪除。
func (b Book) Add(r Result, keep int) (Result, error) {
	r.ID = newID(r.At)
	return r, b.edit(func(list []Result) []Result {
		same := 0
		return slices.DeleteFunc(append([]Result{r}, list...), func(x Result) bool {
			if x.Host == r.Host {
				same++
			}
			return x.Host == r.Host && keep > 0 && same > keep
		})
	})
}

// Remove 刪掉一次。
func (b Book) Remove(id string) (found bool, err error) {
	err = b.edit(func(list []Result) []Result {
		return slices.DeleteFunc(list, func(x Result) bool {
			found = found || x.ID == id
			return x.ID == id
		})
	})
	return found, err
}

func (b Book) edit(change func([]Result) []Result) error {
	unlock, err := filesys.Lock(b.Path + ".lock")
	if err != nil {
		return err
	}
	defer unlock()
	list, err := b.List()
	if err != nil {
		list = nil // 檔案壞掉了，留著也讀不出來，不能因為這樣就不能再量
	}
	text, err := json.Marshal(saved{schema, change(list)})
	if err != nil {
		return err
	}
	return filesys.WriteFile(b.Path, text, 0o600)
}
