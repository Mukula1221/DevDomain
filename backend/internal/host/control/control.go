// Package control 是怎麼跟 devdomain-host 說話：路徑、token 和回答的格式。
// 管理程式、指令和 devdomain-host 自己都用這一份。
package control

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"time"

	"devdomain/internal/events"
	"devdomain/internal/host/registry"
	"devdomain/internal/host/runner"
	"devdomain/internal/host/view"
	"devdomain/internal/reply"
	"devdomain/lang"
)

const (
	// Path 底下是給管理程式和指令用的，其他路徑都是要轉送的連線。
	Path = "/.devdomain/host/"
	// TokenHeader 沒有帶對的 token 就不能操作。
	TokenHeader = "X-DevDomain-Token"
	// LangHeader 是回答要用哪一種語言。
	LangHeader = "X-DevDomain-Lang"
	// ChosenHeader 是使用者在管理畫面選的語言，背景程式照著換右下角圖示的語言。
	ChosenHeader = "X-DevDomain-Chosen-Lang"
	// NewerHeader 是管理程式查到的新版，右下角的清單才能提供更新。沒有新版時是空白。
	NewerHeader = "X-DevDomain-Newer"
	// ByHeader 是誰做的，記在事件裡。AI 工具的名稱什麼字都有可能，要編碼。
	ByHeader = "X-DevDomain-By"
	// NoChoice 是使用者沒有選，要跟著瀏覽器和系統。
	NoChoice lang.Code = "auto"

	maxAnswer = 4 << 20
)

// Picked 是使用者選的資料夾，取消是空白。
type Picked struct {
	Folder string `json:"folder"`
}

// ErrDown 是 devdomain-host 沒有在跑。
var ErrDown = lang.T("devdomain-host 未執行。請執行 devdomain up")

// Client 跟 devdomain-host 說話。
type Client struct {
	Address string // 主機和 port，例如 127.0.0.1:8901
	Token   string
	HTTP    *http.Client
	Lang    lang.Code // 空白是原文
	Chosen  lang.Code // 使用者選的。空白是不知道，不用告訴對方
	Newer   *string   // DevDomain 的新版。nil 是不知道，不用告訴對方
	By      string    // 是誰做的。ctx 裡有寫的話以那個為準
}

// In 是回答改用另一種語言的 Client。
func (c *Client) In(l lang.Code) *Client {
	out := *c
	out.Lang = l
	return &out
}

// Local 給同一台電腦上的指令用，從 devdomain-host 的資料夾找出開在哪個 port。
func Local(o Options) *Client {
	at := info{o.Port}
	if b, err := os.ReadFile(o.InfoFile()); err == nil {
		json.Unmarshal(b, &at) // 讀不懂就用預設的 port，連不到時會說明
	}
	token, _ := o.ReadToken(false)                                                                                                           // 沒有 token 代表還沒啟動過，送出請求時會說明
	return &Client{Address: "127.0.0.1:" + strconv.Itoa(at.Port), Token: token, HTTP: &http.Client{Timeout: 10 * time.Minute}, Lang: o.Lang} // 停止 server 可能要等很久
}

// ByWho 是請求說的，是誰做的。
func ByWho(r *http.Request) string {
	by, err := url.QueryUnescape(r.Header.Get(ByHeader))
	if err != nil {
		return events.Self
	}
	return by
}

// Do 送出請求，回答照原樣交回來。
func (c *Client) Do(ctx context.Context, method, action string, body []byte) (status int, answer []byte, err error) {
	res, err := c.Open(ctx, method, action, body)
	if err != nil {
		return 0, nil, err
	}
	defer res.Body.Close()
	answer, err = io.ReadAll(io.LimitReader(res.Body, maxAnswer))
	return res.StatusCode, answer, err
}

// Open 送出請求，回答邊收邊讀，用完要關掉。檔案這種很大的才用。
func (c *Client) Open(ctx context.Context, method, action string, body []byte) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, "http://"+c.Address+Path+action, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set(TokenHeader, c.Token)
	if c.Lang != "" {
		req.Header.Set(LangHeader, string(c.Lang))
	}
	if c.Chosen != "" {
		req.Header.Set(ChosenHeader, string(c.Chosen))
	}
	if c.Newer != nil {
		req.Header.Set(NewerHeader, *c.Newer)
	}
	if by := cmp.Or(events.By(ctx), c.By); by != "" {
		req.Header.Set(ByHeader, url.QueryEscape(by))
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, ErrDown
	}
	return res, nil
}

// Call 送出 body，再把回答讀進 into。對方說做不到時，錯誤就是原因。
func (c *Client) Call(ctx context.Context, method, action string, body, into any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	status, answer, err := c.Do(ctx, method, action, b)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		var failed reply.Error
		if json.Unmarshal(answer, &failed) != nil || failed.Message == "" {
			return ErrDown // 那個 port 是別的程式
		}
		if len(failed.Problems) > 0 {
			return failed.Problems
		}
		return &failed
	}
	if into == nil {
		return nil
	}
	return json.Unmarshal(answer, into)
}

// State 是現在有哪些專案、各自在跑什麼。
func (c *Client) State(ctx context.Context) (s view.State, err error) {
	err = c.Call(ctx, http.MethodGet, "state", nil, &s)
	return s, err
}

// LogRun 是一次啟動留下的 log。
type LogRun struct {
	runner.Run
	Title  string `json:"title"`
	Active bool   `json:"active"` // 還在跑，之後還會有新的內容
}

// LogAt 是某個時間點在跑的那一次。以前的事件只記了專案，用這個找。沒有是空白。
type LogAt struct {
	Server string `json:"server"`
	Run    string `json:"run"`
}

// Log 是某個 server 有哪幾次的 log，和其中一次的一段內容。
type Log struct {
	Runs []LogRun `json:"runs"` // 新的在前面
	Run  string   `json:"run"`
	Gone bool     `json:"gone"` // 要看的那一次已經清掉了
	runner.Chunk
}

// Said 是換成某一種語言的。
func (l Log) Said(c lang.Code) any {
	l.Runs = slices.Clone(l.Runs)
	for i, r := range l.Runs {
		l.Runs[i].Title = registry.CopyTitle(r.Copy).In(c)
	}
	return l
}

// Attached 是 devdomain run 要用的資料。
type Attached struct {
	Port   int    `json:"port"`  // 給它用的 port
	Usual  int    `json:"usual"` // 平常的 port
	Domain string `json:"domain"`
	Copy   string `json:"copy"`
}

// Events 是一段事件，舊的在前面。Next 是讀到哪裡，給下一次用。
type Events struct {
	Entries []events.Entry `json:"entries"`
	Next    int64          `json:"next"`
}

// Reach 是要檢查的 port 和資料夾，回答裡只有連得到的和還在的。
type Reach struct {
	Ports   []int    `json:"ports"`
	Folders []string `json:"folders"`
}
