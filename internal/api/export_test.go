package api

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"devdomain/internal/accesslog"
	"devdomain/internal/export"
)

func TestDownloadCutOff(t *testing.T) {
	csv, err := export.Find(export.Notes, "csv")
	if err != nil {
		t.Fatal(err)
	}
	for name, x := range map[string]struct {
		canceled bool
		logged   bool
	}{"寫到一半出錯要留下原因": {false, true}, "使用者取消的不是錯誤": {true, false}} {
		t.Run(name, func(t *testing.T) {
			var said bytes.Buffer
			old := log.Writer()
			log.SetOutput(&said)
			defer log.SetOutput(old)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			r := httptest.NewRequestWithContext(ctx, "GET", "/api/events/export", nil)
			defer func() {
				if got := recover(); got != http.ErrAbortHandler {
					t.Errorf("要斷線，瀏覽器才不會留下不完整的檔案，但是是 %v", got)
				}
				if got := strings.Contains(said.String(), "disk"); got != x.logged {
					t.Errorf("log 寫了 %q", said.String())
				}
			}()
			_ = download(httptest.NewRecorder(), r, csv, "events", func(w io.Writer) error {
				if _, err := w.Write([]byte("time")); err != nil {
					return err
				}
				if x.canceled {
					cancel()
				}
				return errors.New("disk")
			})
		})
	}
}

// 匯出到一半問得到讀到哪裡，匯出完就不留著。
func TestExportProgress(t *testing.T) {
	s := &Server{}
	ask := func() string {
		t.Helper()
		r := httptest.NewRequest("GET", "/api/exports/abc", nil)
		r.SetPathValue("ticket", "abc")
		w := httptest.NewRecorder()
		if err := s.exportProgress(w, r); err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(w.Body.String())
	}
	path := filepath.Join(t.TempDir(), "caddy.log")
	line := `{"level":"info","ts":1798235000.5,"msg":"hello"}` + "\n"
	if err := os.WriteFile(path, []byte(strings.Repeat(line, 10)), 0o600); err != nil {
		t.Fatal(err)
	}
	m, done := s.meter(httptest.NewRequest("GET", "/api/messages/export?ticket=abc", nil))
	if err := m.EachMessage(path, time.Time{}, func(accesslog.Message) error { return nil }); err != nil {
		t.Fatal(err)
	}
	size := strconv.Itoa(10 * len(line))
	if got := ask(); got != `{"done":`+size+`,"total":`+size+`}` {
		t.Errorf("得到 %s", got)
	}
	done()
	if got := ask(); got != `{"done":0,"total":0}` {
		t.Errorf("匯出完得到 %s", got)
	}
	for _, query := range []string{"", "?ticket=" + strings.Repeat("a", 65)} {
		if m, _ := s.meter(httptest.NewRequest("GET", "/api/messages/export"+query, nil)); m != nil {
			t.Errorf("%q 不用記", query)
		}
	}
}
