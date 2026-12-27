package host

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strconv"
	"time"

	"devdomain/internal/reply"
)

// ErrDown 是背景的程式沒有在跑。
var ErrDown = errors.New("devdomain-host 沒有在跑。執行 devdomain up 就會開起來")

// Client 讓指令跟背景的 devdomain-host 說話。
type Client struct {
	base, token string
	http        *http.Client
}

func NewClient(o Options) *Client {
	at := info{o.Port}
	if b, err := os.ReadFile(o.infoFile()); err == nil {
		json.Unmarshal(b, &at) // 讀不懂就用預設的 port，連不到時會說明
	}
	token, _ := o.readToken(false)                                                                                            // 沒有 token 代表還沒啟動過，送出請求時會說明
	return &Client{"http://127.0.0.1:" + strconv.Itoa(at.Port) + ControlPath, token, &http.Client{Timeout: 10 * time.Minute}} // 停止 server 可能要等很久
}

func (c *Client) State() (State, error) {
	var s State
	return s, c.send(http.MethodGet, "state", nil, &s)
}

func (c *Client) send(method, path string, body, into any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequest(method, c.base+path, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set(TokenHeader, c.token)
	res, err := c.http.Do(req)
	if err != nil {
		return ErrDown
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		var failed reply.Error
		if err := json.NewDecoder(res.Body).Decode(&failed); err != nil {
			return ErrDown // 那個 port 是別的程式
		}
		if len(failed.Problems) > 0 {
			return failed.Problems
		}
		return errors.New(failed.Message)
	}
	if into == nil {
		return nil
	}
	return json.NewDecoder(res.Body).Decode(into)
}
