package importing

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"devdomain/internal/caddy/command"
	"devdomain/internal/moving"
	"devdomain/internal/testkit/plantext"
	"devdomain/lang"
)

func adapt(ctx context.Context, text string) (string, error) {
	return command.Adapt(ctx, "caddy", text)
}

func want(t *testing.T, text, want string) {
	t.Helper()
	plan, err := Read(t.Context(), adapt, text, moving.NewNamer("Caddyfile", func(string) bool { return false }))
	plantext.Want(t, plan, err, want)
}

func TestSites(t *testing.T) {
	want(t, `{
	email me@example.com
	admin off
}

(common) {
	encode gzip
	header X-From {args[0]}
}

# 主要的網站
shop.example.com, www.shop.example.com { # 註解
	import common shop
	tls /a.pem /a.key
	log
	@old path /old/* /older
	handle_path /api/* {
		rewrite * /v2{uri}
		reverse_proxy localhost:4000
	}
	reverse_proxy /ws localhost:5000
	redir @old /new 301
	reverse_proxy 127.0.0.1:3000
	import /etc/caddy/more/*.caddy
}

www.example.com {
	redir https://shop.example.com{uri} permanent
}

http://shop.example.com {
	redir https://{host}{uri}
}

import sites/*`, `
		shop.localhost http localhost:3000
		  /api 換成 /v2 http localhost:4000
		  /old 轉到 /new 301 false
		  = /older 轉到 /new 301 false
		  = /ws http localhost:5000
		  responseHeaders=[{"op":"set","name":"X-From","value":"shop"}]
		example.localhost 轉到 https://shop.localhost 301 true
		其他
		  24：沒有讀這個檔案，要的話另外匯入
		  35：沒有讀這個檔案，要的話另外匯入`)
}

func TestOnlyWWW(t *testing.T) {
	want(t, "www.Shop.test {\n\tredir https://shop.test{uri}\n}\nshop.test {\n\treverse_proxy localhost:3000\n}\n", `
		shop.localhost http localhost:3000`)
}

// 只有一個網域時可以不寫大括號，環境變數只看得到預設值。
func TestOneSite(t *testing.T) {
	want(t, "{$DOMAIN:shop.test}\n\nreverse_proxy {$APP}localhost:3000\nroot * /srv\n", `
		shop.localhost http localhost:3000
		其他
		  3：看不到環境變數 APP 的內容，先當成空白`)
	want(t, ":8080\nrespond \"a { b\"\n", `
		site.localhost 回 200 "a { b" text/plain; charset=utf-8`)
}

func TestProxyOptions(t *testing.T) {
	want(t, `a.localhost {
	reverse_proxy localhost:3000 localhost:3001 app:80 {
		lb_policy weighted_round_robin 3 1 1
		lb_try_duration 5s
		fail_duration 90s
		max_fails 2
		unhealthy_status 5xx 429
		health_uri /up
		health_interval 1m
		health_status 200
		health_body ok
		header_up Host shop.test
		header_up X-Real-IP {remote_host}
		header_up -Cookie
		header_down -Server
		transport http {
			dial_timeout 2s
			response_header_timeout 1m30s
			compression off
		}
	}
	handle /x/* {
		reverse_proxy localhost:4000
	}
}
b.localhost {
	reverse_proxy https://api.example.com {
		transport http {
			tls_insecure_skip_verify
		}
	}
	reverse_proxy /grpc/* h2c://localhost:50051
	reverse_proxy /sock/* unix//run/a.sock
}
c.localhost {
	reverse_proxy localhost:1 localhost:2
}`, `
		a.localhost http localhost:3000(3) localhost:3001 app:80
		  /x http localhost:4000
		  hostHeader="custom"
		  hostHeaderValue="shop.test"
		  balance="round_robin"
		  dialTimeout="2s"
		  responseTimeout="1m30s"
		  waitFor="5s"
		  retryAfter="1m30s"
		  maxFails=2
		  failStatus="5xx 429"
		  healthPath="/up"
		  healthEvery="1m"
		  healthStatus="200"
		  requestHeaders=[{"op":"remove","name":"Cookie","value":""},{"op":"set","name":"X-Real-Ip","value":"{http.request.remote.host}"}]
		  responseHeaders=[{"op":"remove","name":"Server","value":""}]
		  2：app 看起來是 container 的名稱，在同一個網路才連得到。連不到的話改成 localhost
		  2：這裡改的標頭，其他路徑也會一起改
		  11：這裡沒有這個功能
		  19：這裡沒有這個功能
		  23：只能整個網域一起設，不能每個路徑分開
		b.localhost https api.example.com:443
		  /grpc h2c localhost:50051
		  hostHeader="target"
		  verifyTarget="off"
		  32：只能整個網域一起設，不能每個路徑分開
		  33：連不到 unix socket，要改用 port
		c.localhost http localhost:1 localhost:2
		  balance="random"`)
}

func TestFilesAndPHP(t *testing.T) {
	want(t, `docs.localhost {
	handle /files/* {
		file_server browse
	}
	handle {
		try_files {path} /index.html
		file_server {
			hide .git
		}
	}
	root * /srv/docs
	request_body {
		max_size 10MB
	}
	basic_auth {
		bob $2a$14$Zkx19XLiW6VYouLHR5NmfOFU0z2GTNmpkT/5qqR7hx4IjWJPDhjvG
	}
}
blog.localhost {
	root * /srv/blog
	php_fastcgi localhost:9000 {
		root /var/www/html
	}
	file_server
}`, `
		docs.localhost 資料夾 /srv/docs SPA
		  /files 資料夾 /srv/docs 列出檔案
		  maxBody="10MB"
		  username="bob"
		  passwordHash="$2a$14$Zkx19XLiW6VYouLHR5NmfOFU0z2GTNmpkT/5qqR7hx4IjWJPDhjvG"
		  8：這裡沒有這個功能
		blog.localhost PHP localhost:9000 /srv/blog（/var/www/html）`)
}

// 換不過來的照原樣放進自訂指令，用到的條件也要一起。
func TestTheRestIsKept(t *testing.T) {
	want(t, `shop.localhost {
	@bots header User-Agent *bot*
	@post {
		method POST
		header X-V 2
		query debug=*
		path /api/*
	}
	@odd remote_ip 10.0.0.0/8
	@unused path /x
	respond @bots 403
	respond @odd "no" 403
	header /assets/* Cache-Control max-age=60
	uri replace /a /b
	reverse_proxy @post localhost:4000
	reverse_proxy @odd localhost:9
	reverse_proxy localhost:3000
	rate_limit 5r/s
	handle /in/* {
		header X-A b
		reverse_proxy localhost:5000
	}
	handle_errors 404 {
		respond "nothing here"
	}
}`, `
		shop.localhost http localhost:3000
		  /in http localhost:5000
		  / [header User-Agent has bot] 回 403 "" text/plain; charset=utf-8
		  /api [header X-V is 2] [method is POST] [query debug exists] http localhost:4000
		  custom="@odd remote_ip 10.0.0.0/8\nrespond @odd \"no\" 403\nheader /assets/* Cache-Control max-age=60\nuri replace /a /b\nhandle_errors 404 {\n\trespond \"nothing here\"\n}"
		  16：這種條件換不過來
		  18：Caddy 說：unrecognized directive: rate_limit
		  20：只能整個網域一起設，不能每個路徑分開`)
}

// 片段引用自己、大括號很多層，都不能把記憶體用完。
func TestHugeFile(t *testing.T) {
	bomb := "(a) {\n" + strings.Repeat("\timport a\n", 20) + "\trespond ok\n}\nshop.localhost {\n\timport a\n}\n"
	want(t, bomb, "錯誤：檔案太大了，最多 3000 條指令")
	want(t, "a {\n"+strings.Repeat("handle {\n", 100_000), "錯誤：第 50 行看不懂")
}

func TestWrongFile(t *testing.T) {
	want(t, "shop.localhost {\n\trespond ok\n", "錯誤：第 1 行的 { 沒有結束")
	want(t, "respond ok\n}\n", "錯誤：第 2 行多了一個 }")
	for _, text := range []string{"{\n\tadmin off\n}\n", "hello\nthis is a note\n", ""} {
		want(t, text, "錯誤：看不懂這個檔案。可以匯入的是 DevDomain 匯出的設定檔、nginx 的設定檔和 Caddyfile")
	}
}

// {env.…} 和 {file.…} 執行時會換成 container 裡的內容，不能讓別人給的檔案送出去。
func TestReadsInside(t *testing.T) {
	want(t, `shop.localhost {
	@me header X-A {env.DEVDOMAIN_HOST_TOKEN}
	header X-B {file./data/devdomain/config.json}
	respond @me ok
	reverse_proxy example.org:80 {
		header_up X-C {env.DEVDOMAIN_HOST_TOKEN}
		header_up X-D ok
	}
}`, `
		shop.localhost http example.org:80
		  requestHeaders=[{"op":"set","name":"X-D","value":"ok"}]
		  2：裡面有變數，換不過來
		  3：裡面有變數，換不過來
		  4：Caddy 說：parsing caddyfile tokens for 'respond': unrecognized matcher name: @me
		  6：裡面有變數，換不過來`)
}

// 檔案可能是別人給的，DevDomain 的環境變數不能跑進去。
func TestNoEnvironment(t *testing.T) {
	t.Setenv("DEVDOMAIN_HOST_TOKEN", "secret")
	out, err := adapt(t.Context(), "http://a.localhost {\n\trespond {$DEVDOMAIN_HOST_TOKEN}x\n}\n")
	if err != nil || strings.Contains(out, "secret") {
		t.Errorf("得到 %s %v", out, err)
	}
}

// 檔案可能是別人寫的，怎麼寫都不能當掉。這裡只看切開的部分，不問 Caddy。
func FuzzRead(f *testing.F) {
	for _, text := range []string{
		"{\n\tdebug\n}\n(a) {\n\timport a {args[0]}\n}\na.com, b.com {\n\timport a x\n\thandle /x/* {\n\t\trespond <<EOF\n\t\t\thi\n\t\t\tEOF\n\t}\n}\n",
		"localhost\nrespond \"a\nb\" 200 \\\n  # x\nroot * /srv\n@m path /a\ntry_files {path} /index.html\nphp_fastcgi /x localhost:9\n",
	} {
		f.Add(text)
	}
	answer := `{"apps":{"http":{"servers":{"s":{"routes":[`
	for i := range 40 {
		answer += fmt.Sprintf(`{"match":[{"host":["d%d.invalid"]}],"handle":[{"handler":"subroute","routes":[{"match":[{"path":["/a/*"]}],"handle":[{"handler":"reverse_proxy","upstreams":[{"dial":"localhost:1"}]}]}]}]},`, i)
	}
	answer = strings.TrimSuffix(answer, ",") + `]}}}}}`
	f.Fuzz(func(t *testing.T, text string) {
		plan, err := Read(t.Context(), func(context.Context, string) (string, error) { return answer, nil }, text, moving.NewNamer("", func(string) bool { return false }))
		if err == nil {
			plan.Said(lang.Source)
		}
	})
}
