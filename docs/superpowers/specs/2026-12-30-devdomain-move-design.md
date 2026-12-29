# DevDomain：從 nginx 和 Caddy 搬過來

使用者的專案裡已經有一份 `nginx.conf` 或 `Caddyfile`，不想一個一個網域重新填。在「設定」的「備份」按「匯入設定」，選那個檔案，會先列出看到哪些網域、每個接到哪裡、哪幾行沒有加進來。按下「加進 2 個網域」才會真的加，現有的網域不會動。

指令是 `devdomain import --from nginx <檔案>` 和 `--from caddy`。編號用 D570 到 D584。

## Claude 自己補的決定

| 編號 | 決定 | 理由 |
|---|---|---|
| D570 | 用同一個「匯入設定」按鈕，看內容分辨是哪一種檔案。〔Claude 定〕 | 使用者只知道自己有一個設定檔，不用先選是哪一種。 |
| D571 | nginx 的語法自己讀。Caddyfile 只看換行和大括號，每條指令是什麼意思問真的 Caddy（`caddy adapt`）。〔Claude 定〕 | nginx 不在 image 裡。Caddy 本來就在，問它才不會跟之後的版本對不起來。 |
| D572 | 每條 Caddyfile 的指令放在自己的網域裡，一次問完。有一條 Caddy 不認得時，才一條一條問。〔Claude 定〕 | 有一條不認得，整份就沒有答案。外掛的指令很常見，例如 `rate_limit`。 |
| D573 | 換不過來的 Caddyfile 指令，照原樣放進「Caddyfile 指令」。接到伺服器的不放，說明原因。〔Claude 定〕 | 照原樣放的話，裡面的 `localhost` 會變成 container 自己。 |
| D574 | 真的網域換成 `.localhost` 的名稱，從短的開始試：`shop.example.com` 是 `shop.localhost`，`www.example.com` 是 `example.localhost`。撞名才用長的。可以改，也可以改回原本的。〔Claude 定〕 | `.localhost` 不用改 hosts 檔就打得開。 |
| D575 | 已經有的網域預設不勾，要換一個名稱才能加。〔Claude 定〕 | 不能蓋掉使用者已經設好的。 |
| D576 | 接到資料夾的，和需要密碼的，加進來先暫停。nginx 的帳號先填 `admin`。〔Claude 定〕 | 跟匯入 DevDomain 的設定檔一樣。原本要登入的網站，不能變成誰都打得開。nginx 的帳號和密碼寫在另一個檔案，看不到。 |
| D577 | 標頭、逾時、怎麼分這些，DevDomain 一個網域只有一份。照接到伺服器的第一個，其他不一樣的列出來。上傳大小用最大的那一個。〔Claude 定〕 | nginx 可以每個路徑分開寫。上傳大小取小的話，會有地方傳不上去。 |
| D578 | nginx 沒有寫 `proxy_set_header Host` 時，不照它的預設送目標的位址，用我們的「自動」。〔Claude 定〕 | 〔查過〕nginx 會把伺服器轉址的 `Location` 改回來（[proxy_redirect](https://nginx.org/en/docs/http/ngx_http_proxy_module.html#proxy_redirect)），DevDomain 不會。送目標的位址，伺服器轉址時會跳到 `localhost:3000`。 |
| D579 | 只開在 http 的，http 和 https 都打得開。只是把 http 轉到 https 的那一段不另外新增。〔Claude 定〕 | DevDomain 本來就會轉。 |
| D580 | `error_page` 只有 nginx 真的會換的才加：資料夾的 4 開頭，和打開 `proxy_intercept_errors` 的。〔Claude 定〕 | 〔查過〕預設是關的，伺服器自己回的錯誤會照原樣給。安裝 nginx 附的那份有 `50x.html`，照著加的話，每個網域都會多一條沒有用的規則。 |
| D581 | `backup` 只有一個主要目標時，換成「照順序，第一個壞了才換下一個」。有好幾個主要目標時，標成「先不用」。〔Claude 定〕 | 我們的「照順序」只能從第一個開始排，沒辦法先在幾個之間分、都壞了才換。 |
| D582 | `include` 和 `import` 的檔案不讀，只列出來。`mime.types`、`fastcgi_params` 這些大家都一樣的不列。〔Claude 定〕 | 檔案在使用者的電腦上，container 看不到。 |
| D583 | 看不到使用者電腦的環境變數，`{$PORT:3000}` 用冒號後面的預設值。`{env.…}` 和 `{file.…}` 不加進來。〔Claude 定〕 | 後面這兩種執行時會換成 container 裡的內容，包含 `devdomain-host` 的 token。檔案可能是別人給的。 |
| D584 | 用不到的指令只列名稱，例如 `worker_processes`、`ssl_certificate`，不當成沒有加進來。〔Claude 定〕 | 一般的 nginx.conf 有十幾條，全部列出來會看不到真正要注意的。 |

## 使用者定的

- 可以參考 nginx 這類伺服器軟體發想。〔使用者定 12/29〕

## 畫面

```
匯入 nginx 的設定                                                   ✕
☑ shop.example.com
  網域        [shop.localhost                    ]
  接到哪裡    localhost:3000
              /api → localhost:5000、localhost:5001 · 去掉 /api
  也設好了    傳給目標的 Host、上傳大小上限
  要注意的    第 32 行：這裡沒有這個功能
              limit_req zone=api burst=20
☐ blog.example.com
  網域        [blog.localhost                    ]
              已經有 blog.localhost 了，要換一個名稱
沒有加進來    第 6 行：沒有讀這個檔案，要的話另外匯入
在這裡用不到  worker_processes ssl_certificate
                                                [取消] [加進 1 個網域]
```

指令先列出一樣的內容，再問要不要加進來。加 `--yes` 就直接加。檔案的內容是用管線送進 container 的，那邊沒辦法問，所以由電腦上的腳本問。

## nginx 怎麼對應

照官方文件：[location、root、try_files](https://nginx.org/en/docs/http/ngx_http_core_module.html)、[proxy_pass](https://nginx.org/en/docs/http/ngx_http_proxy_module.html)、[upstream](https://nginx.org/en/docs/http/ngx_http_upstream_module.html)、[return、rewrite](https://nginx.org/en/docs/http/ngx_http_rewrite_module.html)。

| nginx | DevDomain |
|---|---|
| `location /` | 整個網域 |
| `location /api/`、`= /api`、`^~` | 路徑規則，`=` 是只有這個路徑 |
| `location ~ ^/api/` | 只是在說開頭的才換得過來 |
| `proxy_pass http://a` | 路徑照原樣 |
| `location /api/` 加 `proxy_pass http://a/` | 去掉 `/api` |
| `location /api/` 加 `proxy_pass http://a/v2/` | `/api` 換成 `/v2` |
| `rewrite ^/api/(.*)$ /v2/$1 break` | 一樣是換成 `/v2` |
| `location /` 加 `proxy_pass http://a/app/` | Caddyfile 指令 `rewrite` |
| `upstream` 的 `weight`、`down`、`max_fails`、`fail_timeout` | 比重、先不用、幾次才算壞、多久之後再試 |
| 沒有寫、`least_conn`、`ip_hash`、`random`、`hash $http_…` | 輪流、最少連線、同一個來源、隨機、照標頭固定 |
| `proxy_next_upstream http_502` | 哪些狀態碼也算壞掉 |
| `root`、`alias`、`autoindex` | 資料夾，`alias` 會去掉路徑規則的開頭 |
| `try_files … /index.html` | 找不到檔案時給 `index.html` |
| `fastcgi_pass` | PHP。`SCRIPT_FILENAME` 寫的位置是「PHP 看到的資料夾」 |
| `return`、`rewrite … permanent` | 固定回應、轉址 |
| `proxy_set_header`、`add_header`、`proxy_hide_header` | 標頭。`X-Forwarded-For` 這些和 WebSocket 用的 Caddy 本來就會送，不用加 |

## 怎麼做

- `internal/moving/`（兩種檔案共用的）：看出來的結果長怎樣、網域要叫什麼。
- `internal/moving/nginx/`（讀 nginx 的設定檔）：`syntax.go` 切開語法，`action.go` 看每個 location 要做什麼，`site.go` 換成一個網域。
- `internal/caddy/importing/`（讀 Caddyfile）：`source.go` 切開，`adapted.go` 讀 Caddy 回答的 JSON，`importing.go` 換成網域。
- `internal/engine/moving.go`（分辨是哪一種，並看加不加得進來）：已經有的、要先暫停的、不能用的。
- `web/src/pages/foreign.tsx`（列出來讓使用者勾的視窗）。加進來時用原本匯入的 `POST /api/import?add`。
- `scripts/devdomain.ps1` 和 `devdomain.sh`（電腦上的指令）：先列出來，問過再送第二次。

沒有新的參數。檔案最大 4 MB，跟管理畫面其他的請求一樣。

## 怎麼測

- 用真的 nginx 1.29.8 和 DevDomain 跑同一份設定檔，送 35 個請求，比伺服器收到的網址、標頭、內容和瀏覽器收到的。包含 `proxy_pass` 有沒有結尾斜線、`rewrite`、正規表示式、`upstream`、轉址、中文和空白的網址。接到哪裡和送出的路徑不一樣的有 3 個，都寫在下面的已知限制。比重 3 比 1 送 40 次，分到 30 和 10。
- 用真的 Caddy 直接跑一份 Caddyfile，跟匯入之後的比 23 個請求。
- 真的執行 PowerShell 7、Windows 內建的 PowerShell 5.1 和 `devdomain.sh`：回答 n、回答 y、`--yes`、檔名有中文和空白。
- 畫面測試和截圖：1360 寬、390 寬、深色、德文、阿拉伯文。
- 資料夾和 PHP 只有用程式比對換出來的設定，沒有跟真的 nginx 比送出來的檔案。〔沒查〕

## 已知限制

- nginx 的 `location /api` 也算 `/apixyz`，DevDomain 是一段一段比，只算 `/api` 和 `/api/` 底下的。Caddy 的 `/api*` 也一樣。〔查過〕
- `location /api` 加 `proxy_pass http://a/` 時，nginx 會送出 `//users`，DevDomain 送出 `/users`。匯入時會說。〔查過〕
- 打開 `/api` 時，nginx 會先轉到 `/api/`，DevDomain 直接送過去。〔查過〕
- 伺服器轉址到自己的位址時，nginx 會改成使用者看到的網址，DevDomain 照原樣給。伺服器有照 `Host` 組網址的話不會遇到。〔查過〕
- `add_header` 在 nginx 只有成功的回應才加，DevDomain 全部都加。〔查過〕
- 先找檔案、找不到再接到伺服器的寫法（`try_files $uri @app`）換不過來，全部接到伺服器。〔Claude 定〕DevDomain 的網域只能選一種。
- `ip_hash` 在 nginx 看 IPv4 位址的前三段，在 Caddy 看整個位址。〔查過〕nginx 的部分看官方文件。本機開發時來源都一樣，不影響。
- `if`、`limit_req`、`proxy_cache`、`map` 換不過來，會列出來。〔Claude 定〕限制次數和快取 DevDomain 也有，但是算法不一樣，要自己在「進階」設。
