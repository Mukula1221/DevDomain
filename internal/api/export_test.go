package api

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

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
