# DevDomain：記錄（詳細、統計、事件、匯出）

「連線記錄」頁現在只看得到每筆連線的時間、狀態碼、方法、網址和花費。這一版改四件事：

- 每筆連線多記接到哪個目標、多久開始回應、瀏覽器、錯誤原因。點一列看得到全部。
- 多一個「統計」：每個網域的次數、錯誤和速度，畫成圖。
- 多一個「事件」：伺服器啟動、停掉、當掉，切換分支，改設定，是誰做的。
- 全部都能匯出成國際通用的格式，例如 Apache 的 Combined、CSV、HAR、OpenTelemetry。

頁面的名稱從「連線記錄」改成「記錄」，裡面有「連線」「統計」「事件」「Caddy 訊息」四個分類。編號用 D340 到 D379。整體計畫在[這裡](../plans/2026-12-29-devdomain-roadmap.md)。

## Claude 自己補的決定

| 編號 | 決定 | 理由 |
|---|---|---|
| D340 | 多記的欄位寫在網域那一層，不寫在 `route` 裡。〔Claude 定〕 | 〔查過〕用真的 Caddy 2.11.9 試過，登入失敗（401）和上傳太大（413）不會走到 `route`，欄位會是空的。寫在每個網域都會用到的 `dd_log`，暫停中的也記得到。 |
| D341 | 瀏覽器、來源頁、編號、TLS 在收到請求時就先寫下，其他的等回應之後才寫。〔Claude 定〕 | 〔查過〕傳到一半斷線時，Caddy 不會執行最後那一段，等到最後才寫的欄位全部不見。 |
| D342 | 花費記成 0 的，當成「傳到一半斷線」。畫面不寫花多久，統計的速度也不算。〔Claude 定〕 | 〔查過〕傳到一半斷線時 Caddy 固定記成 0。離開頁面時，伺服器還在推送的連線都會這樣，算進去的話速度會變得很快。 |
| D343 | 看到的是 DevDomain 的提示頁時，把是哪一種也記下來。詳細裡的錯誤原因用它說明，例如「伺服器沒有在跑」。〔Claude 定〕 | Caddy 的錯誤是英文的 `dial tcp … connection refused`，看不出要做什麼。 |
| D344 | 回應的標頭 `X-DevDomain-Served` 寫成 `localhost:53211`，有分支的是 `localhost:53211; branch=fix-cart`，別台主機寫主機和 port，`devdomain-host` 自己回答的寫 `devdomain`。伺服器自己送的同名標頭會被蓋掉。〔Claude 定〕 | 瀏覽器的開發者工具看得懂，程式也能照固定的格式讀。其他寫法都當作不知道。 |
| D345 | 從平常的 port（例如 `http://localhost:3000`）打開時也有這個標頭。〔Claude 定〕 | 平常的 port 也會換成接到別的分支，看得出是哪一個。 |
| D346 | 詳細用對話框，跟系統其他地方一樣。每一列的時間是按鈕，用 Tab 移過去、按 Enter 打開。打開之後按上下鍵換一筆。〔Claude 定〕 | 整列都做成按鈕的話，就不能選取網址來複製。 |
| D347 | 「記錄」頁的四個分類改用分頁，跟「設定」一樣，各有自己的網址，例如 `/logs/stats`。`/logs` 打開上次看的那一個。〔Claude 定〕 | 分類變成四個，又多了「匯出」，原本那一排放不下。 |
| D348 | 花費分成 28 個固定的區間來數，從 1 毫秒到 1 分鐘以上。p50、p95 從區間算出來，誤差最多一個區間。〔Claude 定〕 | 不用留著每一筆，也能把好幾段時間、好幾個網域加在一起再算。 |
| D349 | WebSocket（101）和伺服器推送（`text/event-stream`）算次數，不算速度。〔Claude 定〕 | 這種連線會一直開著，花費是開了多久，不是有多慢。 |
| D350 | 統計每 5 分鐘存一次，關掉時再存一次，讀到哪裡也存在同一個檔案。〔Claude 定〕 | 沒存到的那一段，重開之後會從記錄檔接著算，不會少算，也不會重複算。 |
| D351 | 路徑連同方法一起算，例如 `POST /api/orders/{id}`。純數字、UUID、16 個字以上的十六進位編號換成 `{id}`。每個網域在每段時間最多記 `statsPaths` 個，太多時留下最常打開、最慢、最常出錯的。〔Claude 定〕 | 前端的開發伺服器一次會要幾百個檔案，不限制會一直長大。 |
| D352 | 看一小時時一格是 1 分鐘，24 小時是 15 分鐘，7 天是 3 小時，30 天是 1 天。24 小時從整點開始算，7 天和 30 天從午夜開始算。〔Claude 定〕 | 一張圖大約 60 到 100 格，看得清楚也點得到。數字、圖和排行用同一段時間，加起來才會一樣。 |
| D353 | 「出錯」是 4xx、5xx 和中斷。〔Claude 定〕 | 跟「只看有問題的」同一個規則，兩邊的數字才對得起來。 |
| D354 | 次數的圖，正常的用淡色，有問題的才用醒目的顏色：4xx 黃色，5xx 紅色。速度的圖用使用者選的色系，一根長條深的到「一般」，淺的到「慢的時候」。〔Claude 定〕 | 一眼就看得到哪段時間有問題。琥珀色系的主色跟黃色太像，所以正常的不用主色。顏色都用檢查程式算過，看不出紅綠的人也分得開。開發時的連線一陣一陣的，畫成線會斷成一小段一小段，長條看得清楚。 |
| D355 | 「清除」只清目前看的那個分類。連線和 Caddy 訊息的舊檔案（換檔換下來的）會一起刪。統計和事件會先問一次。〔Claude 定〕 | 匯出會讀舊檔案，不一起刪的話，清除之後還匯得出來。統計和事件清掉就沒有了。 |
| D356 | 事件的檔案一個最大 1MB，舊的留 3 份，大約一萬多筆。〔Claude 定〕 | 一筆大約 200 個 byte，平常用好幾個月都不會滿。 |
| D357 | 在別的地方開的伺服器（例如 Visual Studio），跑得夠久、會留在清單上的才記。停掉 5 秒內又開起來的不記。〔Claude 定〕 | 存檔就自動重開的後端，每次存檔都會多兩筆。 |
| D358 | 「誰做的」除了網頁、指令、AI 工具、自己開的，多一種「右下角的圖示」。〔Claude 定〕 | 從那裡也能啟動專案。 |
| D359 | Caddy 一直起不來時，同樣的原因只記一次。〔Claude 定〕 | 每隔幾秒就會重試，會把其他事件擠掉。 |
| D360 | 匯出的檔案裡，遮掉的地方一律寫英文，例如 `<redacted:secret>`。〔Claude 定〕 | 檔案會交給別的工具或用別種語言的人。匯出設定本來就是這樣。 |
| D361 | CSV 最前面加上 UTF-8 的標記（BOM）。〔Claude 定〕 | 沒有的話，Excel 打開會把中文讀成亂碼。 |
| D362 | W3C 格式的欄位跟 IIS 預設的一模一樣，不多加，所以沒有網域。花費用毫秒。〔Claude 定〕 | 〔查過〕有些工具照預設的順序讀，用真的 GoAccess 1.12 試過，後面多了欄位，花費會變成 0。W3C 的草案寫的是秒，但是 IIS 寫毫秒，讀的工具都是照 IIS。 |
| D363 | Common、Combined、HAR、OTLP 的時間是請求開始的時間，其他格式是結束的時間，另外有花費可以換算。〔Claude 定〕 | 〔查過〕Apache 的 `%t` 是收到請求的時間，HAR 規定要寫開始的時間。 |
| D364 | HAR 裡填知道的標頭（Host、User-Agent、Referer、Content-Type），其他照規格寫「不知道」。〔Claude 定〕 | 規格允許不完整。瀏覽器的開發者工具讀進去之後看得到這幾項。 |
| D365 | OTLP 一行是一筆，每一行都是完整的 JSON。〔Claude 定〕 | 〔查過〕這是 OpenTelemetry 規定的檔案格式，Collector 讀得進去。 |
| D366 | syslog 不寫結構化的欄位，誰做的寫在訊息裡。〔Claude 定〕 | 〔查過〕RFC 5424 規定自訂的欄位要用跟 IANA 申請的公司編號，我們沒有。 |
| D367 | 指令多了 `events export`、`stats export` 和 `logs export --caddy`，跟網頁能匯出的一樣。〔Claude 定〕 | 只有連線能用指令匯出的話，寫腳本時會少一半。 |
| D368 | 用 `-o` 存檔時，內容一個 byte 都不改，先寫到暫存檔，成功才換成使用者指定的名稱。〔Claude 定〕 | 失敗時不會留下寫到一半的檔案，也不會蓋掉原本的。 |
| D369 | 遮掉機敏資料之前，先看有沒有可能要遮的字，沒有就跳過。〔Claude 定〕 | 〔查過〕量過，原本一筆要 0.1 到 0.3 毫秒，三萬筆要好幾秒。結果跟原本一樣，用亂數產生的文字比對過。 |
| D370 | Prometheus 的次數和時間從 DevDomain 這次啟動開始算，網域超過 200 個時，後面的合在一起寫成 `other`。〔Claude 定〕 | 前半是 Prometheus 的規則。後半是萬用網域可能有很多個名稱，不限制會一直長大。平常碰不到，所以沒有做成設定。 |
| D371 | AI 看連線記錄時，出錯的那一行後面多寫原因。〔Claude 定〕 | AI 才知道是伺服器沒開，還是程式出錯。 |
| D372 | 目標沒有回應的，一樣算在那個目標的次數和出錯裡。不知道要接到哪裡的不算，例如「伺服器沒有在跑」的提示頁。〔Claude 定〕 | 看每個目標的數字時，才看得出是哪一個一直連不到。 |
| D373 | 狀態碼是 0（還沒回應就斷線）的，在 Common、Combined、W3C 寫成 499。〔Claude 定〕 | 〔查過〕這幾種格式要三位數字。499 是 nginx 給這種情況的代碼，GoAccess 認得。 |
| D374 | 清除事件之後，留一筆「清除以前的事件」和是誰清的。〔Claude 定〕 | 才分得出是沒發生過，還是被清掉了。 |
| D375 | 選的那一份停掉一陣子、自動換回別份時，也記一筆「改用」，誰做的是空白。全部都停掉的不記。〔Claude 定〕 | 使用者沒有按，網址卻接到別的地方，要查得到。 |
| D376 | 指令沒寫清楚時：`logs export` 用 Combined，`events export` 和 `--caddy` 用 CSV，`stats` 看最近 24 小時。〔Claude 定〕 | Combined 最多工具讀得懂。事件和訊息沒有對應的 Apache 格式。 |
| D377 | 指令的網域也可以寫自動接上的，記錄裡出現過就算，後面的 `.localhost` 可以不寫。〔Claude 定〕 | 專案的網域沒有存過，只認存過的話大部分都查不到。 |
| D378 | 從這台電腦連進來的，記成 `127.0.0.1`，詳細寫「這台電腦」。〔Claude 定〕 | 〔查過〕container 裡看到的是自己的出口，例如 `10.89.4.1`，看不出是誰。container 重新建立之後出口可能會變，更早的記錄會照原樣顯示。 |
| D379 | 只記一次「認出專案」。專案剛出現的 10 秒內就改了設定的話，只會記「修改專案」。〔Claude 定〕 | 改了就會記住，不用再說一次認出來。 |

還沒實際驗證的推測：

- Elasticsearch、Log Parser、OpenTelemetry Collector 和瀏覽器的開發者工具讀不讀得進去。〔沒查〕欄位照官方文件寫，沒有真的匯入過。用別的工具讀過的寫在「怎麼測」。

## 使用者定的

- 除了連線，還要能記錄其他東西。〔使用者定 12/29〕
- 記錄能匯出，格式參照國際通用的，最好支援好幾種。〔使用者定 12/29〕

## 主對話交代的

這幾項寫在任務說明裡，使用者看過整體計畫，沒有逐條看過。

- 頁面改名叫「記錄」，分類是「連線」「統計」「事件」「Caddy 訊息」。網域和專案裡的分頁還是叫「連線」。舊網址 `/logs` 不變。〔Claude 定〕
- 標頭不寫進記錄檔，怕 cookie 和 token 留在檔案裡。只多記瀏覽器和來源頁這兩個。〔Claude 定〕
- cmd 版沒有統計的畫面和 `/metrics`，事件只有指令做的和電腦這邊的。〔查過〕cmd 版準備好之後，整個程式會換成 Caddy，沒有程式留下來讀記錄。`devdomain stats` 執行的時候才算，用存過的統計加上還留著的記錄檔。
- 匯出預設遮掉機敏資料。〔Claude 定〕
- 統計照目標分開算，放在 `GET /api/stats` 的 `targets`，給之後的「目標」分頁用。〔Claude 定〕
- 目標是 `unix//run/devdomain/to/<網域編號>.<port>.sock` 的，當成 `localhost:<port>`。〔Claude 定〕之後的負載平衡會替每個目標開一個 socket。

## 畫面

「記錄」頁，打開是上次看的分類：

```
記錄

連線   統計   事件   Caddy 訊息
────
[🔍 搜尋]  [全部網域 ▾]  ☐ 只看有問題的            [匯出] [清除] [Ⅱ 停在這裡]

時間      狀態  方法  網址                                目標               花費
14:03:05  200   GET   shop.localhost/api/orders/42       localhost:53211   182 ms
                                                          fix-cart
14:03:02  502   GET   blog.localhost/                     localhost:4000      3 ms
```

- 「目標」在視窗窄於 1100px 時不顯示，手機也不顯示。
- 搜尋也找得到目標、分支和瀏覽器。

點一列打開詳細：

```
GET /api/orders/42                                                    ✕
https://api.shop.localhost/api/orders/42?page=1

狀態        500 伺服器出錯
接到哪裡    localhost:53211　fix-cart
花費        182 ms
            ▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓░░   開始回應 170 ms　傳完 12 ms
大小        回應 12.3 KB　請求 512 B
通訊協定    HTTP/2　TLS 1.3
從哪裡連來  這台電腦
瀏覽器      Chrome 143　Windows
來源頁      https://shop.localhost/orders
時間        2026/12/29 14:03:05

                                   [複製成 curl]  [複製網址]
```

- 沒有記到的那一項不顯示。舊的記錄只有時間、狀態、花費和大小。
- 有錯誤時，「狀態」下面多一列「錯誤原因」。

「統計」：

```
(最近一小時) (24 小時) (7 天) (30 天)   [全部網域 ▾]              [匯出] [清除]

次數          出錯           一般多快          慢的時候
1,284         3.2%           24 ms             310 ms
              41 次          一半比這個快      每 20 次有 1 次比這個慢

次數                                  ■ 2xx ■ 3xx ■ 4xx ■ 5xx ■ 中斷
 60 ┤        ▂
 30 ┤   ▂▅█▃▆█▅▂
  0 ┴──────────────────────────
     13:10    13:30    13:50

速度                                                 ■ 一般 ■ 慢的時候
400 ms ┤       ▒
200 ms ┤   ▒▒▒▒█▒▒
  0 ms ┴──────────────────────────

› 用表格看

每個網域                      次數    出錯    一般    慢的時候    送出
shop.localhost                 812       3    20 ms     180 ms   4.1 MB

路徑                 (最常打開) (最慢) (最常出錯)
/api/orders/{id}               214       2    35 ms     420 ms
POST /api/cart                  96       0    18 ms      90 ms
```

- 滑過去或用左右鍵移動，會顯示那一格的每個數字。
- 點「每個網域」的一列，就只看那個網域。只有一個網域時不列。
- 選單有每個網域。專案有好幾個網域時，多一個「專案 shop」，看全部的。

「事件」：

```
[🔍 搜尋]  [全部專案和網域 ▾]  ☐ 只看有問題的      [匯出] [清除] [Ⅱ 停在這裡]

時間              發生什麼事                                  誰做的
12/29 14:03:05  ⚠ shop 的 web 自己停掉了（結束代碼 1）       
12/29 14:01:12  ✓ shop 的 web（fix-cart）好了，花了 3.2 秒
12/29 14:01:09  ▶ 啟動 shop 的 web（fix-cart）               claude-code
12/29 13:58:40  ✎ 修改 blog.localhost                        網頁
12/29 13:55:02  ⑂ shop 改用 fix-cart                         指令
```

- 點那句話會打開那個專案或網域。已經刪掉的不能點。
- 手機的寬度放不下三欄，「誰做的」改放在那句話下面。

網域和專案的「連線」分頁，最上面多一行，點了到統計：

```
最近一小時 128 次，3 次出錯，慢的時候 240 ms ›
```

「匯出」：

```
匯出連線                                              ✕
格式      [CSV（Excel） ▾]
          用試算表打開，一列一筆。
網域      [全部網域 ▾]
時間      [全部 ▾]
狀態碼    [全部 ▾]
搜尋      [                ]
遮掉密碼、token 和個資  ☑
                                        [取消] [匯出]
```

- 上面的篩選直接帶進去，格式記住上次選的。

## 匯出的格式

| 代碼 | 名稱 | 給誰用 | 參考 |
|---|---|---|---|
| `combined` | NCSA Combined | Apache、nginx 的格式，GoAccess 這類分析工具讀得懂 | [Apache mod_log_config](https://httpd.apache.org/docs/2.4/mod/mod_log_config.html) |
| `common` | NCSA Common | 比較舊的工具，少了瀏覽器和來源頁 | 同上 |
| `vcombined` | 最前面多網域的 Combined | 好幾個網域一起分析 | [GoAccess](https://goaccess.io/man) 的 VCOMBINED |
| `w3c` | W3C Extended | IIS 的格式。沒有網域那一欄 | [W3C 草案](https://www.w3.org/TR/WD-logfile.html)、[IIS 的欄位](https://learn.microsoft.com/en-us/windows/win32/http/w3c-logging) |
| `csv` | CSV | Excel | [RFC 4180](https://www.rfc-editor.org/rfc/rfc4180)、[OWASP 的 CSV Injection](https://community.owasp.org/attacks/CSV_Injection) |
| `jsonl` | JSON Lines | 給程式讀，我們自己的全部欄位 | [jsonlines.org](https://jsonlines.org/) |
| `har` | HAR 1.2 | 瀏覽器的開發者工具可以匯入 | [HAR 規格](https://webperfwg.org/specs/HAR/Overview.html) |
| `ecs` | Elastic Common Schema 9.6，一行一個 JSON | Elasticsearch、Kibana | [ECS](https://www.elastic.co/docs/reference/ecs) |
| `otlp` | OpenTelemetry 的 OTLP/JSON | OpenTelemetry Collector | [檔案格式](https://opentelemetry.io/docs/specs/otel/protocol/file-exporter/)、[HTTP 的屬性名稱](https://opentelemetry.io/docs/specs/semconv/http/http-spans/)（1.46） |
| `syslog` | RFC 5424 | 只有事件和 Caddy 訊息 | [RFC 5424](https://www.rfc-editor.org/rfc/rfc5424) |

- 事件和 Caddy 訊息可以匯出 `csv`、`jsonl`、`syslog`。統計只有 `csv`。
- CSV 裡用 `=`、`+`、`-`、`@`、Tab 開頭的內容，前面加一個 `'`，Excel 才不會當成公式執行。

## 怎麼做

記下來：

- `internal/caddy/caddyfile/render.go`（產生 Caddyfile）的 `dd_log`、`internal/caddy/caddyfile/notice.go`（提示頁）的 `dd_errors`：多寫欄位。`renderBlock` 和 `renderAuto` 不用改。
- `internal/host/gate`（電腦上負責轉送的部分）：在回應加上 `X-DevDomain-Served`。
- `internal/accesslog`（讀記錄檔）：`Request` 多欄位，把 `192.168.127.254:5174` 換回 `localhost:5174`，看不懂的位址當作不知道。另外多一種讀法，會接著上次的位置，跨過換檔繼續讀，包含壓縮過的舊檔。

統計：

- `internal/stats`（新的）：讀新的連線、加總、存檔、回答查詢、給 Prometheus 的數字。
- `internal/app`（把服務跑起來）的 `ServeUI`：開始和結束統計。
- 每分鐘的加總留一天，每小時的留 `statsDays` 天。路徑分別留一小時、一天、`statsDays` 天。

事件：

- `internal/events`（新的）：事件的格式、寫檔和換檔、是誰做的。
- `internal/engine`（網頁和指令共用的操作）：改設定成功之後記一筆。
- `internal/caddy/supervisor`（看守 Caddy）：啟動、當掉、換版本。
- `internal/host/events.go`（電腦這邊的）：伺服器、分支、專案。存在 `host` 資料夾。
- `internal/host/control`（怎麼跟電腦上的程式說話）：多一個標頭 `X-DevDomain-By` 說是誰做的。
- 管理程式讀兩邊的事件，照時間排好。

匯出：

- `internal/export`（新的）：一種格式一個檔，邊讀邊寫。
- `scripts/devdomain.ps1`、`devdomain.sh`（指令的入口）：`-o`。

共用的：

- `internal/api/records.go`（新的）：下面這些網址。`api.go` 只多幾行。
- `internal/cli`（container 裡的指令）：`logs export`、`events`、`stats`。
- `internal/assistant`（給 AI 工具的功能）：`read_events`，`read_requests` 多 `slower_than`。
- `web/src/pages/logs.tsx`（「記錄」頁）、`pages/stats.tsx`、`pages/events.tsx`、`site/request-detail.tsx`（詳細）、`site/export.tsx`（匯出）、`ui/chart.tsx`（圖）。

| 網址 | 做什麼 |
|---|---|
| `GET /api/stats?range=1h｜24h｜7d｜30d&host=…` | 時間格、總計、每個網域、每個目標、路徑的排行。`host` 可以寫好幾個，`*.shop.localhost` 是全部的子網域 |
| `GET /api/stats/export?range=…&host=…` | 匯出 CSV |
| `DELETE /api/stats` | 清除統計 |
| `GET /api/events?after=…&limit=…` | 兩邊的事件，照時間排好 |
| `GET /api/events/export?format=…` | 匯出事件 |
| `DELETE /api/events` | 清除事件 |
| `GET /api/logs/export?format=…&host=…&since=…&until=…&status=…&search=…&raw=1` | 匯出連線。`raw=1` 是不遮 |
| `GET /api/messages/export?format=…` | 匯出 Caddy 訊息 |
| `GET /metrics` | Prometheus 讀的 |

設定的參數，在「設定」的「進階 → 記錄檔」，指令是 `devdomain settings`：

| 名稱 | 預設 | 可以填 | 是什麼 |
|---|---|---|---|
| `statsDays` | `30` | 1 到 365 | 統計保留幾天 |
| `statsPaths` | `100` | 10 到 500 | 每個網域在每段時間最多記幾個路徑 |
| `eventMaxSize` | `1MB` | 10KB 到 100MB | 事件的檔案最大 |
| `eventKeep` | `3` | 1 到 1000000，`0` 是不刪除 | 事件的舊檔案保留幾份 |

電腦這邊的事件另外存，參數在 `host/projects.json` 的 `settings`：`eventSize`（`1MB`）、`eventKeep`（`3`）。畫面上不列，跟 `askAfter` 一樣。

## 怎麼測

- 格式：拿規格裡的例子和 GoAccess 的格式字串比對，不是只比自己的輸出。
- 用真的工具讀真的匯出檔，53 筆連線，包含中文路徑、引號、反斜線、Tab、看起來像 Excel 公式的內容、500、404 和中途斷線：
  - GoAccess 1.12：Common、Combined、前面加網域的 Combined、W3C 都讀到 53 筆，沒有失敗。
  - Grafana Loki 3.7 的 OpenTelemetry 入口：OTLP 收下 53 筆，查得到，狀態碼和目標都對。
  - Python 的 csv：53 列，網址跟 JSON Lines 一樣，沒有會被當成公式的內容。統計、事件和 Caddy 訊息的 CSV 也讀得進去。
  - syslog-ng 4.13：事件和 Caddy 訊息 56 行都讀到。
  - promtool 3.13：`/metrics` 沒有問題。
- 用真的 Caddy：多記的欄位、登入失敗、傳到一半斷線、使用者自己寫的 `handle_errors` 不受影響、換檔之後的檔名。
- 統計：換檔、清空、重開都不會少算和重複算，檔案壞掉會重新開始，路徑不會一直長大。
- 事件：換語言、兩個程式同時寫、換檔、自動重開的後端不會洗版。
- 整體測試（`test/e2e.mjs`）：真的啟動、當掉、切換、匯出、重開 container。`test/windows.mjs` 測 `-o`。
- 畫面：1360 寬、手機 390 寬、深色、六種色系、英文和阿拉伯文，用鍵盤操作一次。

## 已知限制

- 統計從更新之後的第一次啟動開始，一開始會先算目前還留著的記錄檔。〔Claude 定〕更早的已經換檔刪掉了。
- 從 `http://localhost:3000` 這種平常的 port 打開的沒有記錄，也沒有統計。〔查過〕那種連線不經過 Caddy。
- 看不出傳到一半斷線是瀏覽器離開，還是伺服器中途停掉。〔查過〕Caddy 兩種記得一樣。
- 路徑很多時，少用的路徑次數會偏少。〔Claude 定〕超過 `statsPaths` 時會先忘記少用的。總計和每個網域的數字不受影響。
- `/metrics` 只收這台電腦的請求。〔查過〕管理畫面會擋掉 Host 不是 localhost 的請求，在別的 container 裡的 Prometheus 讀不到。
- 電腦和 container 的時鐘差很多時，事件的順序會不對。〔沒查〕兩邊各自記自己的時間。
- 多記欄位之後，一筆從大約 330 個 byte 變成 650 個 byte，同樣大小的記錄檔留得住的筆數少一半。〔查過〕想留久一點，把「一個檔案最大」調大。
