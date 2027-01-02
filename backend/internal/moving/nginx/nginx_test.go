package nginx

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"devdomain/internal/moving"
	"devdomain/internal/testkit/plantext"
	"devdomain/lang"
)

func want(t *testing.T, text, want string) {
	t.Helper()
	plan, err := Read(text, moving.NewNamer("nginx.conf", func(string) bool { return false }))
	plantext.Want(t, plan, err, want)
}
func TestSyntax(t *testing.T) {
	list, err := parse("# 註解 { ;\nuser www;\nserver { # 後面的\n  add_header X \"a; b { # } \\\"c\\\"\" always;\n  rewrite ^/a\\.b$ '/c d';\n  return 200 ${name}x;\n  location ~ \"^/x{2}$\" {}\n}\ncontent_by_lua_block { if x then y = {1} end }\n")
	if err != nil {
		t.Fatal(err)
	}
	s := list[1]
	got := []string{}
	for _, d := range s.block {
		got = append(got, fmt.Sprintf("%d %s %q", d.line, d.name, d.args))
	}
	if !slices.Equal(got, []string{`4 add_header ["X" "a; b { # } \"c\"" "always"]`, `5 rewrite ["^/a\\.b$" "/c d"]`, `6 return ["200" "${name}x"]`, `7 location ["~" "^/x{2}$"]`}) || len(list) != 3 || list[2].line != 9 {
		t.Errorf("得到 %q", got)
	}
	for text, why := range map[string]string{
		"server {\n listen 80;": "第 1 行的 { 沒有結束", "a b;\n}": "第 2 行多了一個 }", "server {\n listen 80\n}": "第 2 行最後少了 ;", "a \"b;\n": "第 1 行的引號沒有結束",
		"shop.localhost\nreverse_proxy 3000\n": "第 1 行最後少了 ;", "server { {": "無法辨識第 1 行",
	} {
		if _, err := parse(text); err == nil || err.Error() != why {
			t.Errorf("%q 要說 %s，得到 %v", text, why, err)
		}
	}
}

// proxy_pass 帶不帶路徑、結尾有沒有斜線，送出去的都不一樣。用真的 nginx 比對過，見設計文件。
func TestProxyPass(t *testing.T) {
	for _, x := range [][3]string{
		{"/api/", "http://localhost:4000", "/api http localhost:4000"},
		{"/api", "http://localhost:4000", "/api http localhost:4000"},
		{"/api/", "http://localhost:4000/", "/api 去掉 http localhost:4000"},
		{"/api/", "http://localhost:4000/v2/", "/api 換成 /v2 http localhost:4000"},
		{"/api", "http://localhost:4000/v2", "/api 換成 /v2 http localhost:4000"},
		{"/api", "http://localhost:4000/", "/api 去掉 http localhost:4000\n  5：nginx 會送出 //x，這裡送出 /x"},
		{"/api/", "http://localhost:4000/v2", "/api 換成 /v2 http localhost:4000\n  5：nginx 會送出 /v2x，這裡送出 /v2/x"},
		{"= /ping", "http://localhost:4000/health", "= /ping 換成 /health http localhost:4000"},
		{"~ ^/api/(.*)$", "http://localhost:4000/$1$is_args$args", "/api 去掉 http localhost:4000"},
		{"~ ^/api", "http://localhost:4000", "/api http localhost:4000"},
	} {
		text := "server {\n server_name shop.localhost;\n location / { proxy_pass http://127.0.0.1:3000; }\n location " + x[0] + " {\n  proxy_pass " + x[1] + ";\n }\n}"
		rule, left, _ := strings.Cut(x[2], "\n")
		want(t, text, strings.TrimRight("shop.localhost http localhost:3000\n  "+rule+"\n  https=\"both\"\n"+left, "\n"))
	}
	// rewrite 之後 proxy_pass 的路徑就不算了
	want(t, `server { listen 443 ssl; server_name shop.localhost;
		location / { proxy_pass http://localhost:3000/app/; }
		location /api/ { rewrite ^/api/(.*)$ /v2/$1 break; proxy_pass http://localhost:4000/; }
		location /old/ { rewrite ^/old/(\d+)$ /item?id=$1 break; proxy_pass http://localhost:4000; }
	}`, `
		shop.localhost http localhost:3000
		  /api 換成 /v2 http localhost:4000
		  /old http localhost:4000
		  custom="@rest not path /api /api/* /old /old/*\nrewrite @rest /app{uri}"
		  4：無法轉換以正規表示式指定的路徑`)
	want(t, `server { listen 443 ssl; server_name shop.localhost; location / { proxy_pass http://localhost:3000/app/; } }`, `
		shop.localhost http localhost:3000
		  custom="rewrite * /app{uri}"`)
}

func TestGRPC(t *testing.T) {
	for from, to := range map[string]string{"localhost:50051": "h2c", "grpc://localhost:50051": "h2c", "grpcs://localhost:50051": "https"} {
		want(t, `server { listen 443 ssl; server_name shop.localhost; location / { grpc_pass `+from+`; } }`, "\n\t\tshop.localhost "+to+" localhost:50051")
	}
}

func TestUpstream(t *testing.T) {
	want(t, `
		upstream app { zone app 64k; server 127.0.0.1:3000 weight=3 max_fails=2 fail_timeout=30s; server localhost:3001; server localhost:3002 down; server localhost:3003 backup; keepalive 16; }
		upstream one { server localhost:5000; server 10.0.0.9:5000 backup; }
		upstream few { least_conn; server unix:/tmp/a.sock; server api.internal; server api2.internal:8080; }
		upstream by { hash $http_x_user consistent; server localhost:1; server localhost:2; }
		upstream uri { hash $request_uri; server localhost:1; server localhost:2; }
		server { listen 443 ssl; server_name a.localhost; location / { proxy_pass http://app; proxy_next_upstream error timeout http_502 http_503 http_404; } }
		server { listen 443 ssl; server_name b.localhost; location / { proxy_pass http://one; } location /x/ { proxy_pass http://few; } }
		server { listen 443 ssl; server_name c.localhost; location / { proxy_pass http://by; } location /x/ { proxy_pass http://few/; } }
		server { listen 443 ssl; server_name d.localhost; location / { proxy_pass http://uri; } }
	`, `
		a.localhost http localhost:3000(3) localhost:3001 localhost:3002(1 先不用) localhost:3003(1 先不用)
		  balance="round_robin"
		  retryAfter="30s"
		  maxFails=2
		  failStatus="502 503"
		  2：備用目標已設為「停用」，其他目標異常時需手動啟用
		  7：不支援這個功能
		b.localhost http localhost:5000 10.0.0.9:5000
		  /x http api.internal:80 api2.internal:8080
		  4：無法連線到 unix socket，請改用 port
		  8：只能套用到整個網域，無法依路徑分別設定
		c.localhost http localhost:1 localhost:2
		  /x 去掉 http api.internal:80 api2.internal:8080
		  balance="header"
		  balanceKey="X-User"
		  4：無法連線到 unix socket，請改用 port
		  9：只能套用到整個網域，無法依路徑分別設定
		d.localhost http localhost:1 localhost:2
		  balance="round_robin"
		  6：不支援這個功能`)
}

// 常見的寫法：http 和 https 分開寫、標頭、上傳大小、密碼、錯誤頁。
func TestWholeSite(t *testing.T) {
	want(t, `
user nginx;
events { worker_connections 1024; }
http {
  include mime.types;
  default_type application/octet-stream;
  limit_req_zone $binary_remote_addr zone=one:10m rate=1r/s;
  map $http_upgrade $connection_upgrade { default upgrade; '' close; }
  client_max_body_size 20m;
  server { listen 80 default_server; server_name _; return 444; }
  server { listen 80; server_name shop.example.com www.shop.example.com; location / { return 301 https://$host$request_uri; } }
  server {
    listen 443 ssl http2; server_name shop.example.com;
    ssl_certificate /etc/ssl/a.pem;
    proxy_set_header Host $host; proxy_set_header X-Real-IP $remote_addr; proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    proxy_set_header Upgrade $http_upgrade; proxy_set_header Connection $connection_upgrade; proxy_set_header X-Id $http_x_request_id; proxy_set_header Cookie "";
    proxy_read_timeout 300;
    add_header X-Frame-Options DENY always; add_header X-Odd $ssl_cipher;
    auth_basic "Private"; auth_basic_user_file /etc/nginx/.htpasswd;
    error_page 500 502 503 504 /50x.html;
    location = /50x.html { root /usr/share/nginx/html; }
    location / { proxy_pass http://localhost:3000; limit_req zone=one; }
    location /upload/ { client_max_body_size 100m; proxy_read_timeout 1h; proxy_pass http://localhost:3000; }
    location ~* \.(png|css)$ { expires 30d; proxy_pass http://localhost:3000; }
    location /ws { proxy_pass http://chat:8080; proxy_set_header Host chat; }
  }
}`, `
		shop.localhost http localhost:3000
		  /ws http chat:8080
		  hostHeader="keep"
		  responseTimeout="300s"
		  maxBody="100MIB"
		  requestHeaders=[{"op":"set","name":"X-Real-IP","value":"{client_ip}"},{"op":"set","name":"X-Id","value":"{header.X-Request-Id}"},{"op":"remove","name":"Cookie","value":""}]
		  responseHeaders=[{"op":"add","name":"X-Frame-Options","value":"DENY"}]
		  username="admin"
		  18：包含變數，無法轉換
		  19：帳號已填入 admin，請重新填寫密碼
		  22：這裡修改的標頭也會套用到其他路徑
		  22：不支援這個功能
		  23：只能套用到整個網域，無法依路徑分別設定
		  24：無法轉換以正規表示式指定的路徑
		  25：chat 可能是 container 的名稱，必須在同一個網路才能連線。無法連線時請改為 localhost
		  25：只能套用到整個網域，無法依路徑分別設定
		其他
		  7：不支援這個功能
		  10：不支援這個功能`)
}

func TestFiles(t *testing.T) {
	want(t, `server { listen 443 ssl; server_name docs.localhost; root /srv/docs; index index.html;
		error_page 404 /404.html; error_page 500 502 /50x.html;
		location / { try_files $uri $uri/ /index.html; }
		location /assets/ { expires 1y; }
		location /files/ { alias /data/files/; autoindex on; }
		location = /old { return 301 /new; }
		location = /health { return 200 "ok"; }
		location ~ /\.ht { deny all; }
		location = /favicon.ico { access_log off; }
	}`, `
		docs.localhost 資料夾 /srv/docs SPA
		  /assets 資料夾 /srv/docs
		  /files 去掉 資料夾 /data/files 列出檔案
		  = /old 轉到 /new 301 false
		  = /health 回 200 "ok" text/plain
		  = /favicon.ico 資料夾 /srv/docs
		  errorPages=[{"off":false,"status":"404","path":"/404.html","body":""}]
		  4：不支援這個功能
		  8：無法轉換以正規表示式指定的路徑`)
	// 先找檔案，找不到再接到伺服器
	want(t, `upstream rails { server localhost:3000; }
	server { listen 443 ssl; server_name shop.localhost; root /srv/shop/public; try_files $uri/index.html $uri @app; location @app { proxy_pass http://rails; proxy_set_header Host $http_host; } }`, `
		shop.localhost http localhost:3000
		  hostHeader="keep"
		  2：不支援找不到檔案時才送往伺服器，全部請求都會送往 localhost:3000`)
}

func TestPHP(t *testing.T) {
	want(t, `server { listen 443 ssl; server_name blog.localhost; root /var/www/html; index index.php index.html;
		location / { try_files $uri $uri/ /index.php?$query_string; }
		location ~ \.php$ { include fastcgi_params; fastcgi_param SCRIPT_FILENAME $document_root$fastcgi_script_name; fastcgi_pass php:9000; fastcgi_read_timeout 120; fastcgi_intercept_errors on; }
		location ~ /\.(?!well-known).* { deny all; }
	}`, `
		blog.localhost PHP php:9000 /var/www/html（/var/www/html）
		  responseTimeout="120s"
		  3：php 可能是 container 的名稱，必須在同一個網路才能連線。無法連線時請改為 localhost
		  4：無法轉換以正規表示式指定的路徑`)
	want(t, `server { listen 443 ssl; server_name blog.localhost; root C:/www/blog;
		location ~ ^/index\.php(/|$) { fastcgi_pass unix:/run/php/php8.3-fpm.sock; fastcgi_param SCRIPT_FILENAME /app/public$fastcgi_script_name; }
	}`, `
		blog.localhost PHP localhost:9000 C:\www\blog（/app/public）
		  2：無法連線到 unix socket，已填入 localhost:9000。請將 PHP-FPM 改為使用 port`)
}

// certbot 產生的樣子，和 www 轉到主要的那一個。
func TestRedirects(t *testing.T) {
	want(t, `
server { server_name example.com www.example.com; if ($host = www.example.com) { return 301 https://example.com$request_uri; } location / { proxy_pass http://localhost:3000; } listen 443 ssl; }
server { if ($host = example.com) { return 301 https://$host$request_uri; } listen 80; server_name example.com; return 404; }
server { listen 80; server_name old.example.com; return 302 https://example.com$request_uri; }
server { listen 80; server_name go.example.com; rewrite ^/(.*)$ https://other.org/$1 permanent; }
server { listen 80; server_name only.example.com; return 301 https://$server_name$request_uri; }`, `
		example.localhost http localhost:3000
		old.localhost 轉到 https://example.localhost 302 true
		  https="both"
		go.localhost 轉到 https://other.org 301 true
		  https="both"
		其他
		  6：http 轉址到 https 為預設行為，不需設定`)
}

// 有 www 和沒有 www 的在這裡是同一個名稱，兩個都列出來就好。
func TestOnlyWWW(t *testing.T) {
	plan, err := Read(`server { server_name shop.test; return 301 $scheme://www.shop.test$request_uri; }
server { server_name WWW.Shop.test; location / { proxy_pass http://localhost:3000; } }
server { server_name old.test; return 301 https://WWW.Shop.test$request_uri; }`, moving.NewNamer("", func(string) bool { return false }))
	if err != nil || len(plan.Sites) != 2 {
		t.Fatalf("得到 %+v %v", plan.Sites, err)
	}
	if s := plan.Sites[0]; !slices.Equal(s.Names, []string{"www.shop.test", "shop.test"}) || !slices.Equal(s.Site.Domains, []string{"shop.localhost"}) {
		t.Errorf("得到 %q %q", s.Names, s.Site.Domains)
	}
	if to := plan.Sites[1].Site.RedirectTo; to != "https://shop.localhost" {
		t.Errorf("得到 %q", to)
	}
}

func TestNames(t *testing.T) {
	text := ""
	for _, names := range []string{"shop.example.com", "shop.other.org", "example.co.uk *.example.co.uk", ".site.dev", "localhost", "_", "10.0.0.1", "*", "~^x$ y.test", "shop.example.com", "devdomain.com"} {
		text += "server { server_name " + names + "; return 204; }\n"
	}
	plan, err := Read(text, moving.NewNamer(`C:\work\my-app.conf`, func(d string) bool { return d == "my-app-2.localhost" }))
	if err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, f := range plan.Sites {
		got = append(got, strings.ReplaceAll(strings.Join(f.Site.Domains, " "), ".localhost", ""))
	}
	if want := []string{"shop", "shop.other", "example *.example", "site *.site", "my-app", "my-app-3", "my-app-4", "my-app-5", "y", "shop.example", "devdomain.com"}; !slices.Equal(got, want) {
		t.Errorf("得到 %q，要 %q", got, want)
	}
}

func TestNothingInside(t *testing.T) {
	want(t, "events {}\nhttp { include mime.types; include /etc/nginx/conf.d/*.conf; }", "錯誤：檔案中沒有網站，設定位於：/etc/nginx/conf.d/*.conf。請匯入這些檔案")
	want(t, "events {}", "錯誤：檔案中沒有網站設定")
	for text, yes := range map[string]bool{"server { listen 80; }": true, "http {}": true, "shop.localhost {\n\treverse_proxy 3000\n}": false, "{\n\temail a@b.c\n}": false, `{"schema":1}`: false} {
		if Looks(text) != yes {
			t.Errorf("%q 要是 %v", text, yes)
		}
	}
}

// 不能讓亂寫的檔案跑很久。
func TestHugeFile(t *testing.T) {
	want(t, strings.Repeat("server {}\n", 100_000), "錯誤：檔案過大，上限為 3000 條指令")
	want(t, strings.Repeat("a {", 100_000), "錯誤：無法辨識第 1 行")
	began := time.Now()
	for _, text := range []string{
		strings.Repeat("server {}\n", 3000),
		"server {" + strings.Repeat("location ~ ^/a/(.*)$ {}\n", 2999) + "}",
		"server {" + strings.Repeat("location /a/ { root /x; } ", 1499) + "}",
		"server { server_name " + strings.Repeat("a.com b.com ", 100_000) + "; return 204; }",
	} {
		if _, err := Read(text, moving.NewNamer("", func(string) bool { return false })); err != nil {
			t.Error(err)
		}
	}
	if took := time.Since(began); took > 20*time.Second {
		t.Errorf("花了 %v", took)
	} else {
		t.Log(took)
	}
}

// 檔案可能是別人寫的，怎麼寫都不能當掉。
func FuzzRead(f *testing.F) {
	for _, text := range []string{
		"http { server { listen 80; server_name a.com; location ~ ^/x/(.*)$ { proxy_pass http://b/$1; } error_page 404 =200 /index.html; } upstream b { server unix:/a; server c:80 weight=0 backup; } }",
		"server { root C:/a; location / { try_files $uri @x; } location @x { try_files $uri @x; } location ~ \\.php$ { fastcgi_pass a; } if ($host = a) { return 301 $scheme://$host$request_uri; } }",
		"server { return; rewrite ^/a$ /b; location = / { alias /x; } location { } auth_basic; listen; set $a; add_header X; proxy_set_header; error_page 404; }",
	} {
		f.Add(text)
	}
	f.Fuzz(func(t *testing.T, text string) {
		Looks(text)
		plan, err := Read(text, moving.NewNamer("a.conf", func(string) bool { return false }))
		if err != nil {
			return
		}
		plan.Said(lang.Source)
		for _, s := range plan.Sites {
			if len(s.Site.Domains) == 0 {
				t.Errorf("一定要有網域：%q", text)
			}
		}
	})
}
