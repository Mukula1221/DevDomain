package edge

import (
	"cmp"
	"io"
	"mime"
	"net/http"
	"regexp"
	"slices"
	"strconv"

	"devdomain/internal/edge/mailbox"
	"devdomain/internal/reply"
	"devdomain/internal/storage"
)

// MailList 是「信件」的清單。
type MailList struct {
	Letters []mailbox.Letter `json:"letters"` // 新的在前面
	Unread  int              `json:"unread"`  // 這兩個是全部的，不是找到的
	Total   int              `json:"total"`
	More    bool             `json:"more"` // 還有更舊的沒有列出來
}

// MailDetail 是點進一封信看到的。
type MailDetail struct {
	mailbox.Letter
	mailbox.Message
}

// mailPage 是一次最多列幾封。
const mailPage = 200

// MailPolicy 是信的網頁要守的規則。信是別的程式產生的，不能執行程式、不能送出表單，也不能碰到管理畫面。
// sandbox 讓它變成另一個來源，就算在新分頁直接打開也一樣。images 是要不要載入外面的圖片。
func MailPolicy(images bool) string {
	from := "data:"
	if images {
		from += " http: https:"
	}
	return "sandbox allow-popups allow-popups-to-escape-sandbox; default-src 'none'; style-src 'unsafe-inline'; font-src data:; img-src " + from + "; frame-ancestors 'self'; form-action 'none'; base-uri 'none'"
}

var (
	linkTag   = regexp.MustCompile(`(?i)<link\b[^>]*>`)
	anchorTag = regexp.MustCompile(`(?i)<(?:a|area)\s[^>]*>`)
	targetIn  = regexp.MustCompile(`(?i)\starget\s*=\s*(?:"[^"]*"|'[^']*'|[^\s>]+)`)
	// 要加東西的話放在哪一個後面，依序找。放在 <!doctype> 前面的話，瀏覽器會改用舊的排版方式
	tops = []*regexp.Regexp{regexp.MustCompile(`(?i)<head\b[^>]*>`), regexp.MustCompile(`(?i)<html\b[^>]*>`), regexp.MustCompile(`(?i)<!doctype\b[^>]*>`)}
)

// framed 讓信裡的連結開在新分頁。原本寫的 _top 在框框裡點了不會有反應，所以先拿掉。
// <link> 可以讓瀏覽器先去查外面的網址，規則擋不住，也拿掉。
func framed(page []byte) []byte {
	page = linkTag.ReplaceAll(page, nil)
	page = anchorTag.ReplaceAllFunc(page, func(tag []byte) []byte { return targetIn.ReplaceAll(tag, nil) })
	at := 0
	for _, tag := range tops {
		if found := tag.FindIndex(page); found != nil {
			at = found[1]
			break
		}
	}
	return slices.Concat(page[:at], []byte(`<base target="_blank">`), page[at:])
}

// attach 請瀏覽器存成檔案，不要打開。
func attach(w http.ResponseWriter, name, kind string) {
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
}

// mailRoutes 是信件的 API。answer 回答 JSON，raw 自己寫回答。
func (e *Edge) mailRoutes(answer func(string, func(*http.Request) (any, error)), raw func(string, func(http.ResponseWriter, *http.Request) error)) {
	id := func(r *http.Request) int { // 不是數字的話是 0，沒有這封信
		n, _ := strconv.Atoi(r.PathValue("id"))
		return n
	}
	// box 在放信的資料夾打不開時說明原因
	box := func() (*mailbox.Box, error) {
		if e.post.box == nil {
			return nil, reply.Because(http.StatusServiceUnavailable, e.post.broken)
		}
		return e.post.box, nil
	}
	do := func(work func(b *mailbox.Box, r *http.Request) error) func(*http.Request) (any, error) {
		return func(r *http.Request) (any, error) {
			b, err := box()
			if err == nil {
				err = work(b, r)
			}
			return map[string]bool{"ok": true}, err
		}
	}
	answer("GET /mail", func(r *http.Request) (any, error) {
		b, err := box()
		if err != nil {
			return nil, err
		}
		all, err := b.Find(r.URL.Query().Get("q"))
		if err != nil {
			return nil, err
		}
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		if limit <= 0 {
			limit = mailPage
		}
		list := MailList{Letters: all[:min(len(all), limit)], More: len(all) > limit}
		list.Unread, list.Total = b.Count()
		return list, nil
	})
	answer("GET /mail/storage", func(r *http.Request) (any, error) {
		b, err := box()
		if err != nil {
			return nil, err
		}
		return b.Used(), nil
	})
	cut := func(really bool) func(r *http.Request) (any, error) {
		return func(r *http.Request) (any, error) {
			b, err := box()
			if err != nil {
				return nil, err
			}
			before, err := storage.ParseBefore(r.URL.Query().Get("before"))
			if err != nil {
				return nil, reply.Because(http.StatusBadRequest, err)
			}
			return b.Cut(before, really)
		}
	}
	answer("GET /mail/storage/cut", cut(false))
	answer("DELETE /mail/storage/cut", cut(true))
	answer("GET /mail/{id}", func(r *http.Request) (any, error) {
		b, err := box()
		if err != nil {
			return nil, err
		}
		l, m, err := b.Message(id(r))
		return MailDetail{l, m}, err
	})
	answer("POST /mail/{id}/read", do(func(b *mailbox.Box, r *http.Request) error { return b.MarkRead(id(r)) }))
	answer("DELETE /mail/{id}", do(func(b *mailbox.Box, r *http.Request) error { return b.Delete(id(r)) }))
	answer("DELETE /mail", do(func(b *mailbox.Box, _ *http.Request) error { return b.Clear() }))

	raw("GET /mail/{id}/html", func(w http.ResponseWriter, r *http.Request) error {
		b, err := box()
		if err != nil {
			return err
		}
		page, charset, err := b.HTML(id(r))
		if err != nil {
			return err
		}
		kind := "text/html"
		if charset != "" {
			kind += "; charset=" + charset
		}
		w.Header().Set("Content-Type", kind)
		w.Header().Set("Content-Security-Policy", MailPolicy(r.URL.Query().Get("images") == "1"))
		_, err = w.Write(framed(page))
		return err
	})
	raw("GET /mail/{id}/raw", func(w http.ResponseWriter, r *http.Request) error {
		b, err := box()
		if err != nil {
			return err
		}
		f, err := b.Raw(id(r))
		if err != nil {
			return err
		}
		defer f.Close()
		if info, err := f.Stat(); err == nil {
			w.Header().Set("Content-Length", strconv.FormatInt(info.Size(), 10))
		}
		attach(w, strconv.Itoa(id(r))+".eml", "message/rfc822")
		_, err = io.Copy(w, f)
		return err
	})
	raw("GET /mail/{id}/part/{n}", func(w http.ResponseWriter, r *http.Request) error {
		b, err := box()
		if err != nil {
			return err
		}
		n, _ := strconv.Atoi(r.PathValue("n"))
		return b.Part(id(r), n, func(name, kind string, body io.Reader) error {
			attach(w, cmp.Or(name, "attachment-"+strconv.Itoa(n)), kind)
			_, err := io.Copy(w, body)
			return err
		})
	})
}
