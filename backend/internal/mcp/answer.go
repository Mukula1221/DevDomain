package mcp

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

type answer struct {
	ID     json.RawMessage
	Result any
	Error  *failure
}

type failure struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

func (a answer) MarshalJSON() ([]byte, error) {
	out := map[string]any{"jsonrpc": "2.0"}
	if a.ID != nil {
		out["id"] = a.ID
	}
	if a.Error != nil {
		out["error"] = a.Error
	} else {
		out["result"] = a.Result
	}
	return encode(out), nil
}

// encode 不把 < 換成 \u003c。內容是給 AI 看的，換了只會多花 token。
func encode(v any) []byte {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if err := e.Encode(v); err != nil {
		panic(err) // 都是自己組的資料，只有程式寫錯才會發生
	}
	return bytes.TrimRight(b.Bytes(), "\n")
}

func writeJSON(w http.ResponseWriter, status int, a answer) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	w.Write(encode(a)) // 對方已經斷線的話，寫不進去也沒關係
}

// stream 邊等邊回報進度，最後才送結果。太久沒有消息，AI 工具會當成斷線。
func (s *Server) stream(w http.ResponseWriter, r *http.Request, token json.RawMessage, run func(tell func(string)) answer) {
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no") // 中間的轉送程式不要等湊滿了才送
	w.WriteHeader(http.StatusOK)
	out := http.NewResponseController(w)
	out.Flush()

	ctx := r.Context()
	told, done := make(chan string), make(chan answer, 1)
	go func() {
		done <- run(func(text string) {
			select {
			case told <- text:
			case <-ctx.Done():
			}
		})
	}()
	beat := time.NewTicker(cmp.Or(s.Beat, 5*time.Second))
	defer beat.Stop()
	message := ""
	for step := 1; ; step++ {
		select {
		case <-ctx.Done(): // 對方不等了。功能也看得到 ctx，會自己收尾
			return
		case a := <-done:
			event(w, a)
			out.Flush()
			return
		case message = <-told:
		case <-beat.C:
		}
		if token == nil {
			io.WriteString(w, ":\n\n")
		} else {
			event(w, map[string]any{"jsonrpc": "2.0", "method": "notifications/progress", "params": map[string]any{"progressToken": token, "progress": step, "message": message}})
		}
		out.Flush()
	}
}

func event(w io.Writer, v any) { fmt.Fprintf(w, "event: message\ndata: %s\n\n", encode(v)) }
