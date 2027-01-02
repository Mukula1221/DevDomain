package mask

import (
	"encoding/json"
	"strings"
	"testing"
)

// 這裡的 token、帳號、號碼都是編的。
func TestText(t *testing.T) {
	jwt := "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJkZW1vIn0.c2lnbmF0dXJlLWRlbW8"
	for in, want := range map[string]string{
		// 標頭
		"Authorization: Basic ZGVtbzpkZW1v":                      "Authorization: <已遮蔽:密鑰>",
		"authorization: Bearer abc123def456ghi789":               "authorization: <已遮蔽:密鑰>",
		"Cookie: sid=abc; theme=dark":                            "Cookie: <已遮蔽:密鑰>",
		"set-cookie: sid=abc; Path=/; HttpOnly":                  "set-cookie: <已遮蔽:密鑰>",
		"送出 Bearer abc123def456ghi789 之後":                        "送出 Bearer <已遮蔽:密鑰> 之後",
		"X-Api-Key: 0123456789abcdef":                            "X-Api-Key: <已遮蔽:密鑰>",
		"{ headers: { Authorization: 'Bearer abc123def456ghi' }": "{ headers: { Authorization: '<已遮蔽:密鑰>' }",

		// 看名稱
		`password=hunter2 user=demo`:         `password=<已遮蔽:密鑰> user=demo`,
		`Password = "p@ss word"`:             `Password = "<已遮蔽:密鑰>"`,
		`DB_PASSWORD='abc'`:                  `DB_PASSWORD='<已遮蔽:密鑰>'`,
		`clientSecret: s3cr3t-value,`:        `clientSecret: <已遮蔽:密鑰>,`,
		`access_token=0123456789abcdef&x=1`:  `access_token=<已遮蔽:密鑰>&x=1`,
		`csrfToken: "k3J9xQ2mZp"`:            `csrfToken: "<已遮蔽:密鑰>"`,
		`session_id=9f8e7d6c5b4a`:            `session_id=<已遮蔽:密鑰>`,
		`{"password":12345,"a":1}`:           `{"password":"<已遮蔽:密鑰>","a":1}`,
		`Server=db;User Id=sa;Password=x1;`:  `Server=db;User Id=sa;Password=<已遮蔽:密鑰>;`,
		`Server=db;Uid=sa;Pwd=x1;Pooling=1`:  `Server=db;Uid=sa;Pwd=<已遮蔽:密鑰>;Pooling=1`,
		`AccountKey=abcd1234+/==;Endpoint=x`: `AccountKey=<已遮蔽:密鑰>;Endpoint=x`,

		// 簡寫、中文和指令的參數
		`DB_PASS=hunter2`:                          `DB_PASS=<已遮蔽:密鑰>`,
		`SMTP_PASS: "hunter2"`:                     `SMTP_PASS: "<已遮蔽:密鑰>"`,
		`auth: { user: 'demo', pass: 'x1' }`:       `auth: { user: 'demo', pass: '<已遮蔽:密鑰>' }`,
		`{"user":"demo","smtpPass":"hunter2"}`:     `{"user":"demo","smtpPass":"<已遮蔽:密鑰>"}`,
		`預設密碼：hunter2，請盡快修改`:                       `預設密碼：<已遮蔽:密鑰>，請盡快修改`,
		`密碼: hunter2`:                              `密碼: <已遮蔽:密鑰>`,
		`node app.js --password hunter2 --port 1`:  `node app.js --password <已遮蔽:密鑰> --port 1`,
		`node app.js --db-pass "p@ss word" --port`: `node app.js --db-pass "<已遮蔽:密鑰>" --port`,

		`psql --no-password --token abc123def`: `psql --no-password --token <已遮蔽:密鑰>`,
		`加上--password hunter2`:                 `加上--password <已遮蔽:密鑰>`,
		`args: ["--password hunter2"]`:         `args: ["--password <已遮蔽:密鑰>"]`,

		// JSON 當成文字再印一次，引號前面會有反斜線
		`body: {\"user\":\"demo\",\"password\":\"hunter2\"}`: `body: {\"user\":\"demo\",\"password\":\"<已遮蔽:密鑰>\"}`,
		`{\"password\":\"hun\\\"ter2\",\"a\":1}`:             `{\"password\":\"<已遮蔽:密鑰>\",\"a\":1}`,
		`{\"password\":12345,\"a\":1}`:                       `{\"password\":\"<已遮蔽:密鑰>\",\"a\":1}`,
		`{\\\"password\\\":\\\"hunter2\\\",\\\"a\\\":1}`:     `{\\\"password\\\":\\\"<已遮蔽:密鑰>\\\",\\\"a\\\":1}`,
		`{\"Authorization\":\"Basic ZGVtbzpkZW1v\",\"a\":1}`: `{\"Authorization\":\"<已遮蔽:密鑰>\",\"a\":1}`,
		`{\"cookie\":\"sid=abc; theme=dark\",\"a\":1}`:       `{\"cookie\":\"<已遮蔽:密鑰>\",\"a\":1}`,

		// 看格式
		"token 是 " + jwt + "。":                                                    "token 是 <已遮蔽:密鑰>。",
		"key sk-ant-api03-abcdefghijklmnop end":                                   "key <已遮蔽:密鑰> end",
		"用 ghp_abcdefghijklmnopqrstuvwxyz012345 登入":                               "用 <已遮蔽:密鑰> 登入",
		"用 glpat-abcdefghijklmnop1234 登入":                                         "用 <已遮蔽:密鑰> 登入",
		"id AKIAABCDEFGHIJKLMNOP":                                                 "id <已遮蔽:密鑰>",
		"-----BEGIN PRIVATE KEY-----\nMIIabc\ndef\n-----END PRIVATE KEY-----\n後面": "<已遮蔽:密鑰>\n後面",
		"postgres://demo:secret@localhost:5432/shop":                              "postgres://<已遮蔽:帳號密碼>@localhost:5432/shop",
		"redis://:secret@localhost:6379":                                          "redis://<已遮蔽:帳號密碼>@localhost:6379",
		"GET /cb?code=4%2F0Abc&state=1&page=2":                                    "GET /cb?code=<已遮蔽:密鑰>&state=1&page=2",
		"GET /x?csrf=abc123&page=2":                                               "GET /x?csrf=<已遮蔽:密鑰>&page=2",
		"https://a.localhost/x?page=2&sig=abc%3D#top":                             "https://a.localhost/x?page=2&sig=<已遮蔽:密鑰>#top",
		"寄給 wang.demo+1@example.com.tw 了":                                         "寄給 <已遮蔽:email> 了",
		"<demo@example.com>":                                                      "<<已遮蔽:email>>",
		"手機 0912-345-678、0912345678、+886 912 345 678":                             "手機 <已遮蔽:手機>、<已遮蔽:手機>、<已遮蔽:手機>",
		"身分證 A123456789 錯誤":                                                       "身分證 <已遮蔽:身分證> 錯誤",
		"卡號 4111 1111 1111 1111、4111111111111111、5555-5555-5555-4444":             "卡號 <已遮蔽:信用卡>、<已遮蔽:信用卡>、<已遮蔽:信用卡>",
		"兩個 password=a1 password=b2":                                              "兩個 password=<已遮蔽:密鑰> password=<已遮蔽:密鑰>",
	} {
		if got := Text(in); got != want {
			t.Errorf("%q\n得到 %q\n要的 %q", in, got, want)
		}
	}
}

// 遮太多的話，AI 就看不出問題在哪裡。
func TestLeavesUsefulText(t *testing.T) {
	for _, in := range []string{
		"SyntaxError: Unexpected token: }",
		"SyntaxError: Unexpected token '}', \"{\"a\":}\" is not valid JSON",
		"Unexpected token: punc (})",
		"IDX10223: Lifetime validation failed. The token is expired.",
		"token expired",
		"token: expired",
		"apiKey: undefined",
		"password: null",
		`password: ""`,
		"password: must be at least 8 characters",
		"密碼 password: 不能是空的",
		`{"errors":{"Password":["The Password field is required."]}}`,
		`{"password":"The password is too short"}`,
		`{\"password\":\"The password is too short\"}`,
		`{\"password\":\"\",\"token\":null}`,
		"[Parameters=[@password='?' (Size = 4000)]",
		"password=*****",
		"bypass: 10.0.0.1",
		"compass=north",
		"byPass: true",
		"pass: 12, fail: 1", // 測試的結果
		"pass: string",
		"密碼：必填",
		"密碼: 至少 8 碼",
		"密碼錯誤",
		"  --password string   登入的密碼",
		"--password --verbose",
		"use --password or --password-stdin",
		"✓ Compiled /reset-password in 812ms",
		"GET /reset-password HTTP/1.1",
		"○ /forgot-password 1.2 kB",
		"POST /api/refresh-token v2 200 in 34ms",
		"API key is required",
		"max_tokens: 4096",
		"tokenType: Bearer",
		"WWW-Authenticate: Bearer error=\"invalid_token\"",
		"Bearer was not authenticated. Failure message: No SecurityTokenValidator available",
		"AuthenticationScheme: Bearer was challenged.",
		"+ vite@7.0.1",
		"+ @scope/pkg@1.2.3-beta.rc",
		"icon@2x.png",
		"git@github.com:demo/shop.git",
		"  ▲ Next.js 16.1.0 (Turbopack)\n  - Local:        http://localhost:3000\n ✓ Ready in 812ms",
		" GET /cart?page=2&sort=price 200 in 34ms",
		"https://shop-fix-cart.localhost/cart?page=2#code=1",
		"info: Microsoft.Hosting.Lifetime[14]\n      Now listening on: http://localhost:5000",
		"fail: Microsoft.EntityFrameworkCore.Database.Command[20102]\n      Failed executing DbCommand (5ms) [Parameters=[@p0='?' (DbType = Int32)], CommandType='Text', CommandTimeout='30']",
		"System.InvalidOperationException: No service for type 'Shop.ICart' has been registered.\n   at Shop.Program.Main() in C:\\work\\shop\\Program.cs:line 12",
		"time=1766822400000 id=17668224000001234 size=0912",
		"A123456788 B999999999", // 檢查碼不對的不是身分證
		"4111 1111 1111 1112",   // 檢查碼不對的不是信用卡
		"127.0.0.1 - 10.0.0.5:5432",
		"commit 9e85d40 keyboard: us monkey=1",
		"[key=value] key: name",
	} {
		if got := Text(in); got != in {
			t.Errorf("不能動到\n原本 %q\n變成 %q", in, got)
		}
	}
}

func TestTextInJSON(t *testing.T) {
	in := `{"level":"info","user":"demo","accessToken":"abc\"def123","nested":{"password":"x","count":3,"tokens":12},"refresh_token":null,"msg":"ok","apiKey":"k-0123456789"}`
	out := Text(in)
	var got struct {
		Level, User, AccessToken, Msg, APIKey string
		Nested                                struct {
			Password      string
			Count, Tokens int
		}
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("遮完要還是 JSON：%v\n%s", err, out)
	}
	const gone = "<已遮蔽:密鑰>"
	if got.AccessToken != gone || got.Nested.Password != gone || got.APIKey != gone || got.Level != "info" || got.User != "demo" || got.Msg != "ok" || got.Nested.Count != 3 || got.Nested.Tokens != 12 {
		t.Errorf("得到 %s", out)
	}
}

func TestLongText(t *testing.T) {
	in := strings.Repeat("GET /cart?page=2 200 in 3ms\n", 10_000) + "password=abc"
	if out := Text(in); !strings.HasSuffix(out, "password=<已遮蔽:密鑰>") || len(out) < len(in) {
		t.Error("很長的內容也要遮到最後")
	}
}

func TestSecretHeader(t *testing.T) {
	for _, name := range []string{"Authorization", "Proxy-Authorization", "Cookie", "Set-Cookie", "X-Api-Key", "x-functions-key", "X-Auth-Token", "X-Secret", "X-Auth", "X-Api-Auth", "X-Session", "X-Signature", "X-Hub-Signature", "X-CSRF", "X-JWT", "Session"} {
		if !SecretHeader(name, "demo") {
			t.Errorf("%s 是登入用的", name)
		}
	}
	for _, name := range []string{"X-Debug", "Content-Type", "Access-Control-Allow-Credentials", "Cache-Control", "WWW-Authenticate", "X-Author", "X-Design", "X-Status-Code"} {
		if SecretHeader(name, "true") {
			t.Errorf("%s 不是登入用的", name)
		}
	}
	if !SecretHeader("X-Custom", "ghp_abcdefghijklmnopqrstuvwxyz012345") {
		t.Error("名稱看不出來時，要看內容")
	}
}

func TestCommand(t *testing.T) {
	for in, want := range map[string]string{
		"dotnet Shop.dll --Db:Password=abc --port 1": "dotnet Shop.dll --Db:Password=*** --port 1",
		"dotnet x.dll --api-key abc":                 "dotnet x.dll --api-key ***",
		"node x.js --db-pass abc --port 1":           "node x.js --db-pass *** --port 1",
		"node passport.js --port 1":                  "node passport.js --port 1",
		"node server.js":                             "node server.js",
	} {
		if got := Command(in); got != want {
			t.Errorf("%q 得到 %q，要的是 %q", in, got, want)
		}
	}
}
