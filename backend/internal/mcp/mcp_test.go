package mcp

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

func demo() *Server {
	return &Server{
		Name: "demo", Title: "示範", Version: "1.2.3", Instructions: "給 AI 的規則",
		Tools: []Tool{
			{Name: "look", Title: "查", Description: "查東西", Input: map[string]any{"type": "object"}, ReadOnly: true, Run: func(_ context.Context, c Call) (string, error) {
				return c.Client + " " + string(c.Args), nil
			}},
			{Name: "break", Title: "弄壞", Description: "一定失敗", Input: map[string]any{"type": "object"}, Risky: true, Run: func(context.Context, Call) (string, error) {
				return "", errors.New("做不到，因為 <原因>")
			}},
		},
	}
}

type reply struct {
	JSONRPC string
	ID      any
	Result  map[string]any
	Error   *struct {
		Code    int
		Message string
		Data    map[string]any
	}
}

// send 送一個請求。headers 兩個一組，值是空白代表不要送那個標頭。
func send(t *testing.T, s *Server, method, body string, headers ...string) (*httptest.ResponseRecorder, reply) {
	t.Helper()
	r := httptest.NewRequest(method, "/mcp", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json, text/event-stream")
	for i := 0; i < len(headers); i += 2 {
		if r.Header.Del(headers[i]); headers[i+1] != "" {
			r.Header.Set(headers[i], headers[i+1])
		}
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	var got reply
	if w.Body.Len() > 0 && strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatalf("%v：%s", err, w.Body)
		}
	}
	return w, got
}

const meta = `"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientInfo":{"name":"claude-code","version":"9"},"io.modelcontextprotocol/clientCapabilities":{}}`

// now 用新協定送。params 是 _meta 以外的參數，要自己加逗號。
func now(t *testing.T, s *Server, method, name, params string, headers ...string) (*httptest.ResponseRecorder, reply) {
	t.Helper()
	all := append([]string{"MCP-Protocol-Version", "2026-07-28", "Mcp-Method", method, "Mcp-Name", name}, headers...)
	return send(t, s, "POST", fmt.Sprintf(`{"jsonrpc":"2.0","id":"a1","method":%q,"params":{%s%s}}`, method, params, meta), all...)
}

func at(v any, path ...any) any {
	for _, p := range path {
		switch p := p.(type) {
		case string:
			m, _ := v.(map[string]any)
			v = m[p]
		case int:
			list, _ := v.([]any)
			if p >= len(list) {
				return nil
			}
			v = list[p]
		}
	}
	return v
}

func TestModern(t *testing.T) {
	s := demo()
	w, got := now(t, s, "server/discover", "", "")
	if w.Code != 200 || got.JSONRPC != "2.0" || got.ID != "a1" || got.Error != nil {
		t.Fatalf("得到 %d %s", w.Code, w.Body)
	}
	if v := fmt.Sprint(got.Result["supportedVersions"]); v != "[2026-07-28 2025-11-25 2025-06-18]" {
		t.Errorf("支援的版本是 %s", v)
	}
	if at(got.Result, "capabilities", "tools") == nil || got.Result["instructions"] != "給 AI 的規則" {
		t.Errorf("得到 %s", w.Body)
	}
	_, list := now(t, s, "tools/list", "", "")
	for name, r := range map[string]map[string]any{"server/discover": got.Result, "tools/list": list.Result} {
		if r["resultType"] != "complete" || r["ttlMs"] != 300000.0 || r["cacheScope"] != "private" {
			t.Errorf("%s 少了規定的欄位：%v", name, r)
		}
		if info := at(r, "_meta", "io.modelcontextprotocol/serverInfo"); at(info, "name") != "demo" || at(info, "version") != "1.2.3" || at(info, "title") != "示範" {
			t.Errorf("%s 沒有說自己是誰：%v", name, info)
		}
	}
	if a, b := at(list.Result, "tools", 0, "name"), at(list.Result, "tools", 1, "name"); a != "look" || b != "break" {
		t.Errorf("順序要固定，得到 %v %v", a, b)
	}
	if at(list.Result, "tools", 0, "inputSchema", "type") != "object" || at(list.Result, "tools", 0, "description") != "查東西" {
		t.Errorf("得到 %v", list.Result)
	}

	_, call := now(t, s, "tools/call", "look", `"name":"look","arguments":{"q":1},`)
	if call.Result["resultType"] != "complete" || call.Result["isError"] != false || at(call.Result, "content", 0, "type") != "text" || at(call.Result, "content", 0, "text") != `claude-code {"q":1}` {
		t.Errorf("得到 %+v", call)
	}
	if _, call = now(t, s, "tools/call", "look", `"name":"look",`); at(call.Result, "content", 0, "text") != "claude-code {}" {
		t.Errorf("沒有參數時要給空的，得到 %+v", call)
	}
	// 做不到的原因要讓 AI 看得到，不能當成協定的錯誤
	w, call = now(t, s, "tools/call", "break", `"name":"break","arguments":{},`)
	if w.Code != 200 || call.Error != nil || call.Result["isError"] != true || at(call.Result, "content", 0, "text") != "做不到，因為 <原因>" {
		t.Errorf("得到 %d %s", w.Code, w.Body)
	}
	if strings.Contains(w.Body.String(), `\u003c`) {
		t.Error("AI 看的內容不用換成 HTML 的寫法，會多花 token")
	}
}

func TestLegacy(t *testing.T) {
	s := demo()
	for asked, want := range map[string]string{"2025-11-25": "2025-11-25", "2025-06-18": "2025-06-18", "2024-11-05": "2025-11-25", "2099-01-01": "2025-11-25"} {
		w, got := send(t, s, "POST", `{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":"`+asked+`","capabilities":{},"clientInfo":{"name":"claude-code","version":"1"}}}`)
		if w.Code != 200 || got.ID != 0.0 || got.Result["protocolVersion"] != want || at(got.Result, "serverInfo", "name") != "demo" || got.Result["instructions"] != "給 AI 的規則" || at(got.Result, "capabilities", "tools") == nil {
			t.Errorf("要 %s 得到 %d %s", asked, w.Code, w.Body)
		}
		if w.Header().Get("Mcp-Session-Id") != "" {
			t.Error("不需要 session")
		}
	}
	header := []string{"MCP-Protocol-Version", "2025-11-25", "User-Agent", "claude-code/2.1.310 (cli)"}
	if w, _ := send(t, s, "POST", `{"jsonrpc":"2.0","method":"notifications/initialized"}`, header...); w.Code != 202 || w.Body.Len() != 0 {
		t.Errorf("通知要回 202，沒有內容，得到 %d %s", w.Code, w.Body)
	}
	if w, got := send(t, s, "POST", `{"jsonrpc":"2.0","id":1,"method":"ping"}`, header...); w.Code != 200 || got.Result == nil || len(got.Result) != 0 {
		t.Errorf("ping 得到 %d %s", w.Code, w.Body)
	}
	if _, got := send(t, s, "POST", `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`, header...); at(got.Result, "tools", 1, "name") != "break" {
		t.Errorf("得到 %+v", got)
	}
	if _, got := send(t, s, "POST", `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"look","arguments":{"q":1},"_meta":{"progressToken":7}}}`, header...); at(got.Result, "content", 0, "text") != `claude-code {"q":1}` {
		t.Errorf("得到 %+v", got)
	}
	// 沒帶版本的當成舊的
	if w, _ := send(t, s, "POST", `{"jsonrpc":"2.0","id":4,"method":"tools/list"}`); w.Code != 200 {
		t.Errorf("得到 %d %s", w.Code, w.Body)
	}
}

func TestRefuses(t *testing.T) {
	s := demo()
	call := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"look",` + meta + `}}`
	list := `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{` + meta + `}}`
	other := func(version string) string { return strings.Replace(list, "2026-07-28", version, 1) }
	modern := func(extra ...string) []string {
		return append([]string{"MCP-Protocol-Version", "2026-07-28", "Mcp-Method", "tools/list"}, extra...)
	}
	for name, x := range map[string]struct {
		body    string
		headers []string
		status  int
		code    int
	}{
		"沒帶版本的標頭":     {list, modern("MCP-Protocol-Version", ""), 400, -32020},
		"版本的標頭對不上":    {list, modern("MCP-Protocol-Version", "2025-11-25"), 400, -32020},
		"內容沒有版本":      {`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, modern(), 400, -32020},
		"沒帶方法的標頭":     {list, modern("Mcp-Method", ""), 400, -32020},
		"方法的標頭對不上":    {list, modern("Mcp-Method", "tools/call"), 400, -32020},
		"沒帶名稱的標頭":     {call, modern("Mcp-Method", "tools/call"), 400, -32020},
		"名稱的標頭對不上":    {call, modern("Mcp-Method", "tools/call", "Mcp-Name", "break"), 400, -32020},
		"還沒有的新版本":     {other("2027-01-01"), modern("MCP-Protocol-Version", "2027-01-01"), 400, -32022},
		"看不懂的舊版本":     {`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, []string{"MCP-Protocol-Version", "1.0"}, 400, -32022},
		"沒說支援什麼":      {strings.Replace(list, `,"io.modelcontextprotocol/clientCapabilities":{}`, "", 1), modern(), 400, -32602},
		"新協定沒有的方法":    {strings.Replace(list, "tools/list", "prompts/list", 1), modern("Mcp-Method", "prompts/list"), 404, -32601},
		"新協定沒有打招呼":    {strings.Replace(list, "tools/list", "initialize", 1), modern("Mcp-Method", "initialize"), 404, -32601},
		"舊協定沒有的方法":    {`{"jsonrpc":"2.0","id":1,"method":"prompts/list"}`, nil, 200, -32601},
		"沒有的功能":       {strings.Replace(call, `"look"`, `"nope"`, 1), modern("Mcp-Method", "tools/call", "Mcp-Name", "nope"), 200, -32602},
		"參數不是物件":      {`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"look","arguments":[1]}}`, nil, 200, -32602},
		"看不懂的 JSON":   {`{"jsonrpc":`, nil, 400, -32700},
		"後面多了東西":      {`{"jsonrpc":"2.0","id":1,"method":"ping"} {}`, nil, 400, -32700},
		"一次送好幾個":      {`[{"jsonrpc":"2.0","id":1,"method":"ping"}]`, nil, 400, -32600},
		"id 是 null":   {`{"jsonrpc":"2.0","id":null,"method":"ping"}`, nil, 400, -32600},
		"id 是物件":      {`{"jsonrpc":"2.0","id":{},"method":"ping"}`, nil, 400, -32600},
		"不是 JSON-RPC": {`{"hello":1}`, nil, 400, -32600},
	} {
		w, got := send(t, s, "POST", x.body, x.headers...)
		if w.Code != x.status || got.Error == nil || got.Error.Code != x.code || got.Error.Message == "" {
			t.Errorf("%s：得到 %d %s", name, w.Code, w.Body)
			continue
		}
		if x.code == -32022 && fmt.Sprint(got.Error.Data["supported"]) != "[2026-07-28 2025-11-25 2025-06-18]" {
			t.Errorf("%s：要說支援哪些版本，得到 %v", name, got.Error.Data)
		}
	}
	for _, method := range []string{"GET", "DELETE", "PUT"} {
		if w, _ := send(t, s, method, ""); w.Code != 405 || w.Header().Get("Allow") != "POST" {
			t.Errorf("%s 得到 %d", method, w.Code)
		}
	}
	if w, _ := send(t, s, "POST", `{"jsonrpc":"2.0","id":1,"method":"ping","params":{"x":"`+strings.Repeat("x", 1<<20)+`"}}`); w.Code != 413 {
		t.Errorf("太大的要擋掉，得到 %d", w.Code)
	}
}

// 名稱不是英文時，標頭會用 base64 寫。
func TestEncodedName(t *testing.T) {
	s := demo()
	s.Tools[0].Name = "查"
	encoded := "=?base64?" + base64.StdEncoding.EncodeToString([]byte("查")) + "?="
	if w, got := now(t, s, "tools/call", encoded, `"name":"查",`); w.Code != 200 || got.Error != nil {
		t.Errorf("得到 %d %s", w.Code, w.Body)
	}
	if w, got := now(t, s, "tools/call", "=?base64?%%%?=", `"name":"查",`); w.Code != 400 || got.Error.Code != -32020 {
		t.Errorf("解不開的要擋掉，得到 %d %s", w.Code, w.Body)
	}
}

func TestToolHints(t *testing.T) {
	s := demo()
	s.Tools = append(s.Tools, Tool{Name: "switch", Repeatable: true, AlwaysAsk: true, Input: map[string]any{"type": "object"}})
	_, got := now(t, s, "tools/list", "", "")
	hints := func(i int) string {
		a := at(got.Result, "tools", i, "annotations")
		return fmt.Sprint(at(a, "readOnlyHint"), at(a, "idempotentHint"), at(a, "destructiveHint"), at(a, "openWorldHint"), at(got.Result, "tools", i, "_meta", "anthropic/requiresUserInteraction"))
	}
	for i, want := range []string{"true false false false <nil>", "false false true false <nil>", "false true false false true"} {
		if hints(i) != want {
			t.Errorf("第 %d 個得到 %s，要的是 %s", i, hints(i), want)
		}
	}
}

func TestClientName(t *testing.T) {
	s := demo()
	for agent, want := range map[string]string{
		"claude-code/2.1.310 (cli)": "claude-code",
		"codex_cli_rs/0.9":          "codex_cli_rs",
		"node":                      "AI 工具", // 只看得出是用什麼寫的
		"Mozilla/5.0 (Windows)":     "AI 工具",
		"":                          "AI 工具",
	} {
		if _, got := send(t, s, "POST", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"look"}}`, "User-Agent", agent); at(got.Result, "content", 0, "text") != want+" {}" {
			t.Errorf("%q 得到 %v", agent, got.Result)
		}
	}
	long := strings.Replace(meta, `"claude-code"`, `"a\u001b[31m\n`+strings.Repeat("長", 60)+`"`, 1)
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"look",` + long + `}}`
	_, got := send(t, s, "POST", body, "MCP-Protocol-Version", "2026-07-28", "Mcp-Method", "tools/call", "Mcp-Name", "look")
	text, _ := at(got.Result, "content", 0, "text").(string)
	if name := strings.TrimSuffix(text, " {}"); name != "a[31m"+strings.Repeat("長", 35) {
		t.Errorf("會寫進 log，要去掉控制字元，最多 40 個字，得到 %q", name)
	}
}

// events 讀 SSE，每一段給一個字串。註解照原樣給。
func events(t *testing.T, res *http.Response) <-chan string {
	t.Helper()
	out := make(chan string, 100)
	go func() {
		defer close(out)
		lines := bufio.NewScanner(res.Body)
		for lines.Scan() {
			if text := lines.Text(); strings.HasPrefix(text, "data: ") || strings.HasPrefix(text, ":") {
				out <- strings.TrimPrefix(text, "data: ")
			}
		}
	}()
	return out
}

func TestSlowTool(t *testing.T) {
	stopped := make(chan struct{}, 1)
	goOn := make(chan struct{})
	s := &Server{Name: "demo", Beat: 20 * time.Millisecond, Tools: []Tool{{Name: "wait", Slow: true, Input: map[string]any{"type": "object"}, Run: func(ctx context.Context, c Call) (string, error) {
		c.Tell("第一步")
		select {
		case <-goOn:
			return "好了", nil
		case <-ctx.Done():
			stopped <- struct{}{}
			return "", ctx.Err()
		}
	}}}}
	server := httptest.NewServer(s)
	defer server.Close()
	open := func(ctx context.Context, extra string) *http.Response {
		r, _ := http.NewRequestWithContext(ctx, "POST", server.URL, strings.NewReader(`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"wait","_meta":{`+extra+`}}}`))
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		if got := res.Header.Get("Content-Type"); got != "text/event-stream" || res.Header.Get("X-Accel-Buffering") != "no" {
			t.Fatalf("得到 %s %v", got, res.Header)
		}
		return res
	}

	res := open(t.Context(), `"progressToken":"tok"`)
	defer res.Body.Close()
	var messages []string
	last := 0.0
	for data := range events(t, res) {
		var got struct {
			ID     any
			Method string
			Params struct {
				ProgressToken any
				Progress      float64
				Message       string
			}
			Result map[string]any
		}
		if err := json.Unmarshal([]byte(data), &got); err != nil {
			t.Fatalf("%v：%s", err, data)
		}
		if got.Method == "" {
			messages = append(messages, fmt.Sprint(got.ID, " ", at(got.Result, "content", 0, "text")))
			continue
		}
		if got.Method != "notifications/progress" || got.Params.ProgressToken != "tok" || got.Params.Progress <= last {
			t.Errorf("進度不對：%s", data)
		}
		last = got.Params.Progress
		if messages = append(messages, got.Params.Message); len(messages) == 3 {
			close(goOn)
		}
	}
	if len(messages) < 4 || messages[0] != "第一步" || messages[1] != "第一步" || messages[len(messages)-1] != "5 好了" {
		t.Errorf("得到 %q", messages)
	}

	goOn = make(chan struct{})
	ctx, cancel := context.WithCancel(t.Context())
	quiet := open(ctx, "")
	defer quiet.Body.Close()
	if first := <-events(t, quiet); !strings.HasPrefix(first, ":") {
		t.Errorf("沒有要看進度的，只送註解，得到 %q", first)
	}
	cancel()
	select {
	case <-stopped:
	case <-time.After(3 * time.Second):
		t.Error("對方斷線了，功能還在跑")
	}
}

// 功能出錯不能讓整個管理程式停掉。
func TestPanic(t *testing.T) {
	for _, slow := range []bool{false, true} {
		s := &Server{Name: "demo", Tools: []Tool{{Name: "boom", Slow: slow, Input: map[string]any{"type": "object"}, Run: func(context.Context, Call) (string, error) {
			var list []int
			return fmt.Sprint(list[slices.Index(list, 1)]), nil
		}}}}
		w, _ := send(t, s, "POST", `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"boom"}}`)
		if w.Code != 200 || !strings.Contains(w.Body.String(), `"isError":true`) {
			t.Errorf("得到 %d %s", w.Code, w.Body)
		}
	}
}
