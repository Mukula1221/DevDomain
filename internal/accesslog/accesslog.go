// Package accesslog 讀 Caddy 寫的記錄檔，給畫面和指令顯示。
package accesslog

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"syscall"
	"time"
)

// 第一次讀的時候只看檔案最後這一段，檔案再大也不會慢。大約是 1500 筆連線。
const firstWindow = 1 << 20

// 一次最多讀這麼多，避免記錄暴增時吃掉太多記憶體。
const maxChunk = 4 << 20

// Message 是 Caddy 自己的訊息。
type Message struct {
	Time  time.Time `json:"time"`
	Level string    `json:"level"`
	Text  string    `json:"text"`
}

func seconds(ts float64) time.Time { return time.UnixMicro(int64(ts * 1e6)) }

// Requests 讀游標之後的連線記錄。cursor 空白代表從最近的開始，回傳的 next 給下一次用。
func Requests(path string, here Here, cursor string, limit int) (out []Request, next string, err error) {
	lines, next, err := read(path, cursor)
	out = []Request{}
	for _, l := range lines {
		if r, _, ok := here.read(l); ok {
			out = append(out, r)
		}
	}
	return last(out, limit), next, err
}

// Messages 讀 Caddy 自己的訊息，用法跟 Requests 一樣。
func Messages(path, cursor string, limit int) (out []Message, next string, err error) {
	lines, next, err := read(path, cursor)
	out = []Message{}
	for _, l := range lines {
		if m, ok := readMessage(l); ok {
			out = append(out, m)
		}
	}
	return last(out, limit), next, err
}

func readMessage(line []byte) (Message, bool) {
	var e struct {
		TS                 float64 `json:"ts"`
		Level, Msg, Error  string
		Identifier, Logger string
	}
	if json.Unmarshal(line, &e) != nil || e.Msg == "" {
		return Message{}, false
	}
	text := e.Msg
	for _, extra := range []string{e.Identifier, e.Error} {
		if extra != "" {
			text += ": " + extra // Caddy 的訊息都是英文
		}
	}
	return Message{Time: seconds(e.TS), Level: strings.ToUpper(e.Level), Text: text}, true
}

func last[T any](in []T, limit int) []T {
	if limit > 0 && len(in) > limit {
		return in[len(in)-limit:]
	}
	return in
}

// read 用 inode 認出檔案有沒有換過。Caddy 把記錄檔換新時，從新檔案的開頭繼續讀。
func read(path, cursor string) ([][]byte, string, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, "", nil // 還沒有任何記錄
	}
	if err != nil {
		return nil, cursor, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, cursor, err
	}
	var inode uint64
	if sys, ok := info.Sys().(*syscall.Stat_t); ok {
		inode = sys.Ino
	}

	var oldInode uint64
	var offset int64
	skipPartial := false
	if n, _ := fmt.Sscanf(cursor, "%d-%d", &oldInode, &offset); n != 2 {
		offset = max(0, info.Size()-firstWindow)
		skipPartial = offset > 0
	} else if oldInode != inode || offset > info.Size() || !afterNewline(f, offset) {
		offset = 0 // 換了新檔，或記錄被清空後又寫了新的
	}
	if behind := info.Size() - offset; behind > maxChunk {
		offset, skipPartial = info.Size()-maxChunk, true
	}

	b, err := io.ReadAll(io.NewSectionReader(f, offset, info.Size()-offset))
	if err != nil {
		return nil, cursor, err
	}
	end := bytes.LastIndexByte(b, '\n') + 1 // 還沒寫完的那一行留到下次
	next := fmt.Sprintf("%d-%d", inode, offset+int64(end))
	lines := bytes.Split(b[:end], []byte("\n"))
	if skipPartial && len(lines) > 0 {
		lines = lines[1:]
	}
	return lines, next, nil
}

// afterNewline 看游標是不是剛好在一行的開頭。不是的話，代表檔案內容已經換過了。
func afterNewline(f *os.File, offset int64) bool {
	if offset == 0 {
		return true
	}
	var b [1]byte
	_, err := f.ReadAt(b[:], offset-1)
	return err == nil && b[0] == '\n'
}

// Clear 清空記錄檔，換下來的舊檔直接刪掉。Caddy 還開著現在這一個，不能刪，只能清成空的。
func Clear(path string) error {
	list, err := files(path, time.Time{})
	if err != nil {
		return err
	}
	var failed error
	for _, old := range list[:len(list)-1] {
		for _, name := range []string{old, strings.TrimSuffix(old, ".gz") + ".gz"} { // 壓縮到一半的也要刪
			if err := os.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
				failed = errors.Join(failed, err)
			}
		}
	}
	if err := os.Truncate(path, 0); err != nil && !errors.Is(err, os.ErrNotExist) {
		failed = errors.Join(failed, err)
	}
	return failed
}
