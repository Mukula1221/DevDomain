// Package export 把記錄轉成別的工具讀得懂的格式。邊讀邊寫，記錄再多也不會全部放進記憶體。
//
// 每種格式的名稱、欄位和跳脫的方式都照官方文件，連結在各自的檔案和 docs 裡的設計文件。
package export

import (
	"bufio"
	"io"
	"slices"
	"strings"
	"time"

	"devdomain/internal/accesslog"
	"devdomain/internal/mask"
	"devdomain/lang"
)

// Format 是一種格式。
type Format struct {
	Name string // 指令和網址用的代碼
	Ext  string // 檔案的副檔名
	Type string // Content-Type
}

const (
	plain  = "text/plain; charset=utf-8"
	ndjson = "application/x-ndjson"
)

var (
	excelFile = Format{"xlsx", "xlsx", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"}
	csvFile   = Format{"csv", "csv", "text/csv; charset=utf-8"}
	jsonLines = Format{"jsonl", "jsonl", ndjson}
	syslog    = Format{"syslog", "log", plain}

	// Requests 是連線可以匯出成哪幾種。
	Requests = []Format{
		excelFile, csvFile, {"combined", "log", plain}, {"common", "log", plain}, {"vcombined", "log", plain}, {"w3c", "log", plain},
		jsonLines, {"har", "har", "application/json"}, {"ecs", "ndjson", ndjson}, {"otlp", "jsonl", ndjson},
	}
	// Notes 是事件和 Caddy 訊息可以匯出成哪幾種。
	Notes = []Format{excelFile, csvFile, jsonLines, syslog}
)

// Find 用代碼找格式。
func Find(all []Format, name string) (Format, error) {
	if i := slices.IndexFunc(all, func(f Format) bool { return f.Name == name }); i >= 0 {
		return all[i], nil
	}
	names := make([]string, len(all))
	for i, f := range all {
		names[i] = f.Name
	}
	return Format{}, lang.T("不支援「{format}」格式。可用的格式：{names}", name, lang.Join(names))
}

// File 是下載的檔名，例如 devdomain-requests-20261229-1403.csv。
func (f Format) File(what string, at time.Time) string {
	return "devdomain-" + what + "-" + at.Format("20060102-1504") + "." + f.Ext
}

// Source 是連線從哪裡來、要哪些。
type Source struct {
	Path    string // 連線記錄的檔案
	Here    accesslog.Here
	Filter  accesslog.Filter
	Raw     bool   // 不遮掉密碼、token 和個資
	Version string // DevDomain 的版本，有些格式要寫是誰產生的
	Kept    Kept   // 記下的完整內容，HAR 才放得進去。沒有是 nil
	Lang    lang.Code
	Meter   *accesslog.Meter // 讀到哪裡，不用知道是 nil
}

// encoder 一筆一筆寫成某一種格式。
type encoder interface {
	begin() error
	add(accesslog.Request) error
	end() error
}

// buffered 累積一段再送出去，不用每一筆都送一次。
func buffered(w io.Writer, write func(io.Writer) error) error {
	b := bufio.NewWriterSize(w, 64<<10)
	if err := write(b); err != nil {
		return err
	}
	return b.Flush()
}

// Write 把連線照格式寫到 w，舊的在前面。
func Write(w io.Writer, f Format, s Source) error {
	return buffered(w, func(b io.Writer) error { return s.write(b, f) })
}

// Count 是匯出成這種格式會有幾筆。跟 Write 走同一段程式，數字才會一樣。
func Count(f Format, s Source) (int, error) {
	n := counter(0)
	err := s.each(&n, f)
	return int(n), err
}

type counter int

func (*counter) begin() error                  { return nil }
func (n *counter) add(accesslog.Request) error { *n++; return nil }
func (*counter) end() error                    { return nil }

func (s Source) write(b io.Writer, f Format) error {
	var e encoder
	switch f.Name {
	case "common", "combined", "vcombined":
		e = ncsa{b, f.Name, time.Local}
	case "w3c":
		e = w3c{b, s.Version, time.Now()}
	case "csv", "xlsx":
		e = &requests{w: b, format: f, lang: s.Lang}
	case "jsonl":
		e = lines{newJSON(b)}
	case "har":
		e = &har{w: b, version: s.Version, kept: s.Kept, raw: s.Raw}
	case "ecs":
		e = ecs{newJSON(b), s.Version}
	case "otlp":
		e = otlp{newJSON(b), s.Version}
	}
	return s.each(e, f)
}

// lag 是連線記錄最多比記下的內容晚多久。Caddy 送完才寫記錄，那時候內容早就記好了。
const lag = 10 * time.Minute

// each 把要的連線一筆一筆交給 e。
func (s Source) each(e encoder, f Format) error {
	hide := newHider()
	add := func(r accesslog.Request) error {
		if !s.Filter.Match(r) {
			return nil
		}
		if !s.Raw {
			r = hide.request(r)
		}
		return e.add(r)
	}
	if err := e.begin(); err != nil {
		return err
	}
	var logged time.Time
	if s.Kept != nil {
		// 記下的內容可能留得比連線記錄久，更早的那一段先寫
		logged = accesslog.Oldest(s.Path).Add(-lag)
		for x := range s.Kept.Oldest(s.Filter.Since) {
			if x.Ended.IsZero() || !x.Ended.Before(logged) {
				break
			}
			if err := add(x.Request); err != nil {
				return err
			}
		}
	}
	seen := map[string]bool{}
	if err := s.Meter.Each(s.Path, s.Here, s.Filter.Since, func(r accesslog.Request) error {
		if s.Kept != nil {
			seen[r.UUID] = true
			if r.Cut() { // 傳到一半斷線時 Caddy 來不及寫這幾項，中間層知道
				if x, kept := s.Kept.Near(r.UUID, r.Time); kept {
					r.Millis, r.Wait, r.Target, r.Branch, r.By, r.Type = x.Millis, x.Wait, x.Target, x.Branch, x.By, x.Type
				}
			}
		}
		return add(r)
	}); err != nil {
		return err
	}
	if s.Kept == nil {
		return e.end()
	}
	// 重送的和還在進行中的，連線記錄裡沒有。進行中的只有 HAR 寫得進去，別的格式會看起來像中斷
	since := logged
	if s.Filter.Since.After(since) {
		since = s.Filter.Since
	}
	for x := range s.Kept.Oldest(since) {
		running := x.Ended.IsZero()
		if seen[x.UUID] || (running && f.Name != "har") || (!running && x.Ended.Before(logged)) {
			continue
		}
		if err := add(x.Request); err != nil {
			return err
		}
	}
	return e.end()
}

// hider 遮掉連線裡的密碼、token 和個資。標記一律用英文，檔案會交給別的工具或別人。
type hider struct{ seen map[string]string }

func newHider() hider { return hider{map[string]string{}} }

func (h hider) request(r accesslog.Request) accesslog.Request {
	r.URI, r.Error = h.text(r.URI), h.text(r.Error)
	r.Referer, r.Agent, r.User = h.again(r.Referer), h.again(r.Agent), h.again(r.User)
	return r
}

func (h hider) text(s string) string { return mask.TextIn(lang.English, s) }

// again 是同樣的內容會一直出現的，例如瀏覽器，記住上次的結果。
func (h hider) again(s string) string {
	if s == "" {
		return ""
	}
	done, ok := h.seen[s]
	if !ok {
		if len(h.seen) > 1000 { // 每一筆都不一樣時，不要一直長大
			clear(h.seen)
		}
		done = h.text(s)
		h.seen[s] = done
	}
	return done
}

// status 是給只認得三位數字的格式用的。還沒回應就斷線時 Caddy 記成 0，寫成 499，跟 nginx 一樣。
func status(r accesslog.Request) int {
	if r.Status == 0 {
		return 499
	}
	return r.Status
}

// split 把網址分成路徑和問號後面的。
func split(uri string) (path, query string) {
	path, query, _ = strings.Cut(uri, "?")
	return path, query
}

// port 是網址的 port，沒寫的照協定。
func port(r accesslog.Request) int {
	switch {
	case r.Port != 0:
		return r.Port
	case r.Scheme() == "http":
		return 80
	}
	return 443
}
