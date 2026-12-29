package edge

import (
	"errors"
	"net/http"

	"devdomain/internal/edge/mailbox"
	"devdomain/internal/reply"
	"devdomain/lang"
)

const maxPlan = 8 << 20

// Paths 是 Handler 回答的路徑，不含最前面的斜線。
var Paths = []string{"edge", "edge/", "mail", "mail/"}

// Revision 是照著哪一份設定在跑。
type Revision struct {
	Revision string `json:"revision"`
}

// Handler 是跟 Edge 說話的 API，devdomain-host 和 container 用同一份。
// 檢查身分、拿掉前面的路徑由外面處理。speaks 是回答要用的語言。
func (e *Edge) Handler(speaks func(r *http.Request) lang.Code) http.Handler {
	mux := http.NewServeMux()
	fail := func(w http.ResponseWriter, r *http.Request, err error) {
		if errors.Is(err, mailbox.ErrGone) || errors.Is(err, mailbox.ErrNoPart) {
			err = reply.Because(http.StatusNotFound, err)
		}
		status, body, _ := reply.Fail(err)
		reply.JSON(w, status, body.Said(speaks(r)))
	}
	answer := func(pattern string, h func(r *http.Request) (any, error)) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			r.Body = http.MaxBytesReader(w, r.Body, maxPlan)
			out, err := h(r)
			if err != nil {
				fail(w, r, err)
				return
			}
			if x, ok := out.(interface{ Said(lang.Code) any }); ok {
				out = x.Said(speaks(r))
			}
			reply.JSON(w, http.StatusOK, out)
		})
	}
	e.mailRoutes(answer, func(pattern string, h func(w http.ResponseWriter, r *http.Request) error) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			out := &begun{ResponseWriter: w}
			err := h(out, r)
			switch {
			case err == nil:
			case out.yes: // 已經送出一部分了。直接斷線，對方才知道不完整
				panic(http.ErrAbortHandler)
			default:
				fail(w, r, err)
			}
		})
	})
	// 管理程式每隔幾秒就來問一次，跟使用者在看畫面分開，才不會一直去試目標
	answer("GET /edge/revision", func(*http.Request) (any, error) {
		e.mu.Lock()
		defer e.mu.Unlock()
		return Revision{e.revision}, nil
	})
	answer("GET /edge", func(*http.Request) (any, error) { return e.State(), nil })
	answer("PUT /edge", func(r *http.Request) (any, error) {
		var p Plan
		if err := reply.Read(r, &p); err != nil {
			return nil, err
		}
		if err := e.Apply(p); err != nil {
			return nil, err
		}
		return e.State(), nil
	})
	answer("GET /edge/forward/{id}", func(r *http.Request) (any, error) { return e.found(r) })
	answer("POST /edge/forward/{id}/check", func(r *http.Request) (any, error) {
		e.Check(r.PathValue("id"))
		return e.found(r)
	})
	return mux
}

// begun 記得是不是已經開始送內容了。
type begun struct {
	http.ResponseWriter
	yes bool
}

func (b *begun) Write(p []byte) (int, error) {
	b.yes = true
	return b.ResponseWriter.Write(p)
}

func (e *Edge) found(r *http.Request) (any, error) {
	d, ok := e.Forward(r.PathValue("id"))
	if !ok {
		return nil, reply.Because(http.StatusNotFound, lang.T("找不到這筆轉送，可能已經刪掉了"))
	}
	return d, nil
}
