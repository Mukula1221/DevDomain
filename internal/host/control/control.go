// Package control 是怎麼跟 devdomain-host 說話：路徑、token 和回答的格式。
// 管理程式、指令和 devdomain-host 自己都用這一份。
package control

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strconv"
	"time"

	"devdomain/internal/host/runner"
	"devdomain/internal/host/view"
	"devdomain/internal/reply"
)

const (
	// Path 底下是給管理程式和指令用的，其他路徑都是要轉送的連線。
	Path = "/.devdomain/host/"
	// TokenHeader 沒有帶對的 token 就不能操作。
	TokenHeader = "X-DevDomain-Token"

	maxAnswer = 4 << 20
)

// Picked 是使用者選的資料夾，取消是空白。
type Picked struct {
	Folder string `json:"folder"`
}

// ErrDown 是 devdomain-host 沒有在跑。
var ErrDown = errors.New("devdomain-host 沒有在跑。執行 devdomain up 就會開起來")

// Client 跟 devdomain-host 說話。
type Client struct {
	Address string // 主機和 port，例如 127.0.0.1:8901
	Token   string
	HTTP    *http.Client
}

// Local 給同一台電腦上的指令用，從 devdomain-host 的資料夾找出開在哪個 port。
func Local(o Options) *Client {
	at := info{o.Port}
	if b, err := os.ReadFile(o.InfoFile()); err == nil {
		json.Unmarshal(b, &at) // 讀不懂就用預設的 port，連不到時會說明
	}
	token, _ := o.ReadToken(false)                                                                       // 沒有 token 代表還沒啟動過，送出請求時會說明
	return &Client{"127.0.0.1:" + strconv.Itoa(at.Port), token, &http.Client{Timeout: 10 * time.Minute}} // 停止 server 可能要等很久
}

// Do 送出請求，回答照原樣交回來。
func (c *Client) Do(ctx context.Context, method, action string, body []byte) (status int, answer []byte, err error) {
	req, err := http.NewRequestWithContext(ctx, method, "http://"+c.Address+Path+action, bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set(TokenHeader, c.Token)
	res, err := c.HTTP.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return 0, nil, ctx.Err()
		}
		return 0, nil, ErrDown
	}
	defer res.Body.Close()
	answer, err = io.ReadAll(io.LimitReader(res.Body, maxAnswer))
	return res.StatusCode, answer, err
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

// Log 是某個 server 有哪幾次的 log，和其中一次的一段內容。
type Log struct {
	Runs []LogRun `json:"runs"` // 新的在前面
	Run  string   `json:"run"`
	runner.Chunk
}

// Attached 是 devdomain run 要用的資料。
type Attached struct {
	Port   int    `json:"port"`  // 給它用的 port
	Usual  int    `json:"usual"` // 平常的 port
	Domain string `json:"domain"`
	Copy   string `json:"copy"`
}

// Reach 是要檢查的 port 和資料夾，回答裡只有連得到的和還在的。
type Reach struct {
	Ports   []int    `json:"ports"`
	Folders []string `json:"folders"`
}
