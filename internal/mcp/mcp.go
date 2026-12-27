// Package mcp 是 MCP 協定的伺服器端：AI 工具用 HTTP 問有哪些功能，再呼叫功能。不知道 DevDomain 的事。
// 規格在 https://modelcontextprotocol.io/specification/2026-07-28
package mcp

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"runtime/debug"
	"slices"
	"strings"
	"time"
	"unicode"
)

// Tool 是 AI 可以用的一個功能。
type Tool struct {
	Name, Title, Description string
	Input                    map[string]any // 參數的 JSON Schema

	ReadOnly   bool // 不會改變任何東西
	Repeatable bool // 用同樣的參數再呼叫一次也沒關係
	Risky      bool // 會停掉或蓋掉東西
	AlwaysAsk  bool // Claude Code 每次都要先問使用者，不管在哪一種模式
	Slow       bool // 要等一陣子，邊等邊回報進度

	// Run 回傳給 AI 看的文字。做不到時回傳錯誤，AI 會看到原因。
	Run func(ctx context.Context, c Call) (string, error)
}

// Call 是一次呼叫。
type Call struct {
	Client string            // AI 工具的名稱，例如 claude-code
	Args   json.RawMessage   // 一定是物件
	Tell   func(text string) // 回報進度，Slow 的功能才有用
}

// Server 回答 AI 工具的請求。
type Server struct {
	Name, Title, Version string
	Instructions         string // 給 AI 的規則，一接上就會讀到
	Tools                []Tool
	Beat                 time.Duration // 等的時候多久回報一次，沒填是 5 秒
}

const maxBody = 1 << 20

// 從這一版開始，每個請求自己帶著版本。更早的要先送 initialize 打招呼。
const firstModern = "2026-07-28"

const latestLegacy = "2025-11-25"

var versions = []string{firstModern, latestLegacy, "2025-06-18"}

// 協定規定的錯誤代碼。
const (
	badJSON            = -32700
	badRequest         = -32600
	noMethod           = -32601
	badParams          = -32602
	headerMismatch     = -32020
	unsupportedVersion = -32022
)

// refusal 是請求本身有問題。功能做不到不算，那個要讓 AI 看到原因。
type refusal struct {
	status, code int
	message      string
	data         any
}

// request 是 AI 工具送來的一個請求。
type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`

	params params
	modern bool
}

type params struct {
	Name            string          `json:"name"`
	Arguments       json.RawMessage `json:"arguments"`
	ProtocolVersion string          `json:"protocolVersion"` // initialize 才有
	Meta            struct {
		Version string `json:"io.modelcontextprotocol/protocolVersion"`
		Client  struct {
			Name string `json:"name"`
		} `json:"io.modelcontextprotocol/clientInfo"`
		Capabilities  json.RawMessage `json:"io.modelcontextprotocol/clientCapabilities"`
		ProgressToken json.RawMessage `json:"progressToken"`
	} `json:"_meta"`
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost { // 舊協定會用 GET 等通知，這裡沒有通知要送
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "只收 POST", http.StatusMethodNotAllowed)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	var tooBig *http.MaxBytesError
	switch {
	case errors.As(err, &tooBig):
		http.Error(w, "內容太大了", http.StatusRequestEntityTooLarge)
		return
	case err != nil:
		http.Error(w, "內容沒有收完", http.StatusBadRequest)
		return
	}
	q, no := read(body)
	if no == nil && q.ID == nil { // 沒有 id 的是通知，不用回答
		w.WriteHeader(http.StatusAccepted)
		return
	}
	if no == nil {
		no = q.check(r.Header)
	}
	var result any
	if no == nil && q.Method == "tools/call" {
		no = s.call(w, r, q)
		if no == nil {
			return
		}
	} else if no == nil {
		result, no = s.describe(q)
	}
	if no != nil {
		writeJSON(w, no.status, answer{ID: q.ID, Error: &failure{no.code, no.message, no.data}})
		return
	}
	writeJSON(w, http.StatusOK, answer{ID: q.ID, Result: result})
}

func read(body []byte) (*request, *refusal) {
	q := &request{}
	if bytes.HasPrefix(bytes.TrimLeft(body, " \t\r\n"), []byte("[")) {
		return q, &refusal{http.StatusBadRequest, badRequest, "一次只能送一個請求", nil}
	}
	if err := json.Unmarshal(body, q); err != nil {
		*q = request{}
		return q, &refusal{http.StatusBadRequest, badJSON, "看不懂送來的內容：" + err.Error(), nil}
	}
	if q.ID != nil && q.ID[0] != '"' && q.ID[0] != '-' && (q.ID[0] < '0' || q.ID[0] > '9') {
		q.ID = nil
		return q, &refusal{http.StatusBadRequest, badRequest, "id 要是文字或數字", nil}
	}
	if q.JSONRPC != "2.0" || q.Method == "" {
		return q, &refusal{http.StatusBadRequest, badRequest, "不是 JSON-RPC 2.0 的請求", nil}
	}
	if len(q.Params) > 0 {
		if err := json.Unmarshal(q.Params, &q.params); err != nil {
			return q, &refusal{http.StatusBadRequest, badParams, "看不懂 params：" + err.Error(), nil}
		}
	}
	return q, nil
}

// check 看請求用哪一種協定，標頭跟內容有沒有對上。
func (q *request) check(h http.Header) *refusal {
	version, meta := h.Get("MCP-Protocol-Version"), q.params.Meta
	unsupported := &refusal{http.StatusBadRequest, unsupportedVersion, "不支援這個版本的 MCP", map[string]any{"supported": versions, "requested": version}}
	if q.modern = version >= firstModern || meta.Version >= firstModern; !q.modern {
		// 規格說沒帶版本的當成 2025-03-26
		if version != "" && version != "2025-03-26" && !slices.Contains(versions, version) {
			return unsupported
		}
		return nil
	}
	same := func(name, got, want string) *refusal {
		if got == want {
			return nil
		}
		return &refusal{http.StatusBadRequest, headerMismatch, fmt.Sprintf("標頭 %s 是「%s」，跟內容的「%s」不一樣", name, got, want), nil}
	}
	name, wanted := "", ""
	if q.Method == "tools/call" {
		name, wanted = decodeHeader(h.Get("Mcp-Name")), q.params.Name
	}
	if no := cmp.Or(same("MCP-Protocol-Version", version, meta.Version), same("Mcp-Method", h.Get("Mcp-Method"), q.Method), same("Mcp-Name", name, wanted)); no != nil {
		return no
	}
	if !slices.Contains(versions, version) {
		return unsupported
	}
	if len(meta.Capabilities) == 0 || meta.Capabilities[0] != '{' {
		return &refusal{http.StatusBadRequest, badParams, "_meta 裡少了 io.modelcontextprotocol/clientCapabilities", nil}
	}
	return nil
}

// decodeHeader 名稱不是英文時，標頭會寫成 =?base64?…?=。解不開就照原樣，後面比對時會不一樣。
func decodeHeader(v string) string {
	rest, a := strings.CutPrefix(v, "=?base64?")
	text, b := strings.CutSuffix(rest, "?=")
	if !a || !b {
		return v
	}
	out, err := base64.StdEncoding.DecodeString(text)
	if err != nil {
		return v
	}
	return string(out)
}

// describe 回答呼叫功能以外的方法。
func (s *Server) describe(q *request) (any, *refusal) {
	abilities := map[string]any{"tools": map[string]any{}}
	switch {
	case q.modern && q.Method == "server/discover":
		return s.cached(q, map[string]any{"supportedVersions": versions, "capabilities": abilities, "instructions": s.Instructions}), nil
	case !q.modern && q.Method == "initialize":
		version := q.params.ProtocolVersion
		if version == firstModern || !slices.Contains(versions, version) {
			version = latestLegacy
		}
		return map[string]any{"protocolVersion": version, "capabilities": abilities, "serverInfo": s.info(), "instructions": s.Instructions}, nil
	case !q.modern && q.Method == "ping":
		return struct{}{}, nil
	case q.Method == "tools/list":
		list := make([]map[string]any, len(s.Tools))
		for i, t := range s.Tools {
			list[i] = t.describe()
		}
		return s.cached(q, map[string]any{"tools": list}), nil
	}
	status := http.StatusOK
	if q.modern {
		status = http.StatusNotFound
	}
	return nil, &refusal{status, noMethod, "沒有 " + q.Method + " 這個方法", nil}
}

func (s *Server) info() map[string]any {
	return map[string]any{"name": s.Name, "title": s.Title, "version": s.Version}
}

// complete 補上新協定的每個結果都要有的欄位。
func (s *Server) complete(q *request, result map[string]any) map[string]any {
	if q.modern {
		result["resultType"] = "complete"
		result["_meta"] = map[string]any{"io.modelcontextprotocol/serverInfo": s.info()}
	}
	return result
}

// cached 告訴 AI 工具，結果可以記住 5 分鐘。功能更新 DevDomain 才會變。
func (s *Server) cached(q *request, result map[string]any) map[string]any {
	if q.modern {
		result["ttlMs"], result["cacheScope"] = 300_000, "private"
	}
	return s.complete(q, result)
}

func (t Tool) describe() map[string]any {
	out := map[string]any{
		"name": t.Name, "title": t.Title, "description": t.Description, "inputSchema": t.Input,
		"annotations": map[string]any{"readOnlyHint": t.ReadOnly, "idempotentHint": t.Repeatable, "destructiveHint": t.Risky, "openWorldHint": false},
	}
	if t.AlwaysAsk {
		out["_meta"] = map[string]any{"anthropic/requiresUserInteraction": true}
	}
	return out
}

func (s *Server) call(w http.ResponseWriter, r *http.Request, q *request) *refusal {
	i := slices.IndexFunc(s.Tools, func(t Tool) bool { return t.Name == q.params.Name })
	if i < 0 {
		return &refusal{http.StatusOK, badParams, "沒有 " + q.params.Name + " 這個功能", nil}
	}
	t, args := s.Tools[i], q.params.Arguments
	if len(args) == 0 || string(args) == "null" {
		args = json.RawMessage("{}")
	}
	if args[0] != '{' {
		return &refusal{http.StatusOK, badParams, "arguments 要是物件", nil}
	}
	c := Call{Client: clientName(q.params.Meta.Client.Name, r.UserAgent()), Args: args, Tell: func(string) {}}
	run := func(tell func(string)) answer {
		if tell != nil {
			c.Tell = tell
		}
		text, err := t.safely(r.Context(), c)
		if err != nil {
			text = err.Error()
		}
		return answer{ID: q.ID, Result: s.complete(q, map[string]any{"content": []any{map[string]any{"type": "text", "text": text}}, "isError": err != nil})}
	}
	if t.Slow {
		s.stream(w, r, q.params.Meta.ProgressToken, run)
	} else {
		writeJSON(w, http.StatusOK, run(nil))
	}
	return nil
}

// safely 功能出錯時只有這一次失敗。慢的功能在另外的 goroutine 跑，沒接住的話整個程式都會停掉。
func (t Tool) safely(ctx context.Context, c Call) (text string, err error) {
	defer func() {
		if p := recover(); p != nil {
			log.Printf("MCP 的 %s 出錯：%v\n%s", t.Name, p, debug.Stack())
			err = fmt.Errorf("DevDomain 出錯了：%v", p)
		}
	}()
	return t.Run(ctx, c)
}

// 只看得出是用什麼寫的，看不出是哪個 AI 工具。
var generic = []string{"node", "undici", "mozilla", "axios", "bun", "deno", "go-http-client", "python-httpx", "python-requests", "curl"}

// clientName 是 AI 工具的名稱。舊協定不會每次都說自己是誰，從 User-Agent 看。
func clientName(name, agent string) string {
	if name == "" {
		name, _, _ = strings.Cut(agent, "/")
		if slices.Contains(generic, strings.ToLower(name)) {
			name = ""
		}
	}
	// 會寫進 log，對方送什麼都有可能
	name = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return -1
	}, name))
	if letters := []rune(name); len(letters) > 40 {
		name = string(letters[:40])
	}
	return cmp.Or(name, "AI 工具")
}
