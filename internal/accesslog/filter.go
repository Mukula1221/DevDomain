package accesslog

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	"devdomain/internal/config"
	"devdomain/lang"
)

// Among 看 host 是不是這幾個網域之一，*.shop.localhost 會對到所有子網域。沒有寫就是全部。
func Among(hosts []string, host string) bool {
	for _, want := range hosts {
		if want == host {
			return true
		}
		if suffix, ok := strings.CutPrefix(want, "*"); ok && strings.HasSuffix(host, suffix) {
			return true
		}
	}
	return len(hosts) == 0
}

// Problems 是 Filter.Status 的一種，跟畫面上的「只看有問題的」一樣。
const Problems = "problems"

// Filter 是只要哪些連線。沒寫的就不限制。
type Filter struct {
	Hosts        []string
	Since, Until time.Time
	Status       string // 4xx 這種一類的、404 這種剛好的，或 Problems
	Search       string // 不分大小寫。會找方法、網址、狀態碼、目標、分支和瀏覽器
}

// Moment 讀使用者寫的時間。1h、7d 是多久以前，也可以寫日期，或程式給的 RFC 3339。
func Moment(text string, now time.Time) (time.Time, error) {
	if ago, err := config.ParseDuration(text); err == nil {
		return now.Add(-ago), nil
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02 15:04", time.DateOnly} {
		if at, err := time.ParseInLocation(layout, text, time.Local); err == nil {
			return at, nil
		}
	}
	return time.Time{}, lang.T("時間「{what}」看不懂，要像 1h、7d 或 2026-12-29 這樣", text)
}

var statusRE = regexp.MustCompile(`^[1-5](?:xx|\d\d)$`)

func (f Filter) Check() error {
	if f.Status != "" && f.Status != Problems && !statusRE.MatchString(f.Status) {
		return lang.T("狀態碼「{what}」看不懂，要像 4xx、404 或 problems 這樣", f.Status)
	}
	return nil
}

func (f Filter) Match(r Request) bool {
	return Among(f.Hosts, r.Host) && !r.Time.Before(f.Since) && (f.Until.IsZero() || r.Time.Before(f.Until)) && f.status(r) &&
		(f.Search == "" || strings.Contains(words(r), strings.ToLower(f.Search)))
}

func (f Filter) status(r Request) bool {
	code := strconv.Itoa(r.Status)
	switch {
	case f.Status == "":
		return true
	case f.Status == Problems:
		return r.Failed()
	case strings.HasSuffix(f.Status, "xx"):
		return len(code) == 3 && code[0] == f.Status[0]
	}
	return code == f.Status
}

// words 是搜尋會比對的內容，跟網頁上的搜尋一樣。
func words(r Request) string {
	return strings.ToLower(strings.Join([]string{r.Method, r.Host + r.URI, strconv.Itoa(r.Status), r.Target, r.Branch, r.Agent}, " "))
}
