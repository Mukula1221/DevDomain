// Package accesslog 讀 Caddy 寫的記錄檔，給畫面和指令顯示。
package accesslog

import (
	"encoding/json"
	"strings"
	"time"
)

// Message 是 Caddy 自己的訊息。
type Message struct {
	Time  time.Time `json:"time"`
	Level string    `json:"level"`
	Text  string    `json:"text"`
}

// Failed 是需要注意的。
func (m Message) Failed() bool { return m.Level != "INFO" && m.Level != "DEBUG" }

func seconds(ts float64) time.Time { return time.UnixMicro(int64(ts * 1e6)) }

// Page 是讀到的一段，舊的在前面。
type Page[T any] struct {
	Entries []T    `json:"entries"`
	Matched int    `json:"matched"` // 這一段有幾筆符合。太多時 Entries 只留新的
	More    bool   `json:"more"`    // 太多了沒有數完，實際上比 Matched 多
	Next    string `json:"next"`    // 給下一次用
}

// Keep 加進一筆符合的。limit 是 Entries 最多留幾筆，0 是全部。
func (p *Page[T]) Keep(x T, limit int) {
	p.Matched++
	if limit > 0 && len(p.Entries) >= 2*limit { // 長到兩倍才整理一次，不用每多一筆就搬
		p.Entries = append(p.Entries[:0], p.Entries[len(p.Entries)-limit+1:]...)
	}
	p.Entries = append(p.Entries, x)
}

// Last 只留最後 limit 筆。
func (p *Page[T]) Last(limit int) {
	if limit > 0 && len(p.Entries) > limit {
		p.Entries = p.Entries[len(p.Entries)-limit:]
	}
}

// Requests 讀游標之後符合的連線。cursor 空白是最新的 limit 筆，回傳的 Next 給下一次用。
func Requests(path string, here Here, cursor string, f Filter, limit int) (Page[Request], error) {
	return page(path, cursor, limit, func(line []byte) (Request, float64, bool) {
		r, ts, ok := here.read(line)
		return r, ts, ok && f.Match(r)
	})
}

// Messages 讀 Caddy 自己的訊息，用法跟 Requests 一樣。
func Messages(path, cursor string, f Filter, limit int) (Page[Message], error) {
	return page(path, cursor, limit, func(line []byte) (Message, float64, bool) {
		m, ts, ok := readMessage(line)
		return m, ts, ok && f.MatchMessage(m)
	})
}

func page[T any](path, cursor string, limit int, read func(line []byte) (T, float64, bool)) (Page[T], error) {
	if cursor == "" && limit > 0 {
		return newest(path, limit, read)
	}
	out := Page[T]{Entries: []T{}}
	mark, err := follow(path, parseMark(cursor), func(line []byte, after float64) float64 {
		x, ts, ok := read(line)
		if ok && ts > after {
			out.Keep(x, limit)
		}
		return ts
	})
	out.Last(limit)
	out.Next = mark.String()
	return out, err
}

func readMessage(line []byte) (m Message, ts float64, ok bool) {
	var e struct {
		TS                 float64 `json:"ts"`
		Level, Msg, Error  string
		Identifier, Logger string
	}
	if json.Unmarshal(line, &e) != nil || e.Msg == "" {
		return Message{}, e.TS, false
	}
	text := e.Msg
	for _, extra := range []string{e.Identifier, e.Error} {
		if extra != "" {
			text += ": " + extra // Caddy 的訊息都是英文
		}
	}
	return Message{Time: seconds(e.TS), Level: strings.ToUpper(e.Level), Text: text}, e.TS, true
}
