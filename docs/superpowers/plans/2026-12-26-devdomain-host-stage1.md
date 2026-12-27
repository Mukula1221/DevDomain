# 自動接上開發 server：第一階段實作計畫

> 接手的人：一律用 `superpowers:executing-plans` 在主對話執行，不派子 agent。〔使用者定〕步驟用勾選框追蹤進度。

**目標：** 照平常的方式把開發 server 開起來，「網域」頁就會多出這個專案，`https://專案名稱.localhost` 馬上打得開，還能切換分支。

**架構：** 新增一個在使用者電腦上跑的程式 `devdomain-host`，負責認出 server、決定網址接到哪一份、轉送連線。Caddy 只加一條固定的規則，把沒有手動設定的網域都交給 `devdomain-host`。container 裡的管理程式負責把網頁的操作轉達過去。

**技術：** Go 1.27（只用標準函式庫，Windows 的系統功能用 `syscall` 呼叫）、React 19、Caddy 2。

**設計文件：** `docs/superpowers/specs/2026-12-26-devdomain-host-design.md`

## Claude 自己補的決定

- 版本號改成 0.2.0。〔Claude 定〕image 名稱會跟著變，`devdomain up` 才會自動重新建立。
- 指令輸出表格的程式從 `internal/cli` 搬到 `internal/term`，兩邊共用。〔Claude 定〕
- `devdomain-host` 多一個只給測試用的環境變數 `DEVDOMAIN_HOST_ONLY`，只認某個資料夾底下的專案。〔Claude 定〕整體測試才不會碰到正在用的 server。
- 只有一份在跑、而且不是開在平常的 port 時，畫面給一個「改用平常的 port」。〔Claude 定〕只有一份就沒有選單可以選，需要別的地方可以按。

## 全部任務都要遵守

- `devdomain-host` 只開在 `127.0.0.1` 和 `::1`，預設 port 8901，可以用環境變數改。
- 不用第三方套件。
- 使用者看得到的文字用繁體中文，寫短。畫面上的叫法：專案、目前使用、主資料夾、平常的 port、自動轉址、認不出專案的 server。
- 切換、停止、改設定都要帶 token，標頭是 `X-DevDomain-Token`。
- 專案的設定只存在 `host/projects.json`，不寫進 container 的 volume。
- repo 內容不寫公司名稱、內部網址、Windows 帳號。
- 手動新增的網域，行為要跟 0.1.0 一模一樣。

## 最容易出事的情況

每一條都要有測試，括號是負責的任務。

1. 開發 server 停掉後馬上重開。預期 port 立刻放掉，重開不會失敗。（任務 4、8）
2. 只有分支在跑時，用 Visual Studio 開主資料夾的後端。預期不會因為 port 被 DevDomain 佔住而失敗。（任務 3）
3. 頁面內容是分段送出的，或 server 會壓縮。預期加上改送請求的程式之後，頁面照常顯示，不會變慢或變成亂碼。（任務 4）
4. 同一個資料夾開了兩次。預期固定用開在平常 port 的那一個，不會跳來跳去。（任務 3）
5. 頁面開著時停掉 `devdomain-host`。預期開發 server 不會收到斷線錯誤，畫面說明怎麼恢復。（任務 4、8）

## 檔案配置

```
cmd/devdomain-host/main.go      程式進入點：serve、start、stop、server、version
internal/host/scan/             查 port 是哪個程式開的，Windows、Linux、macOS 各一份
internal/host/project/          從資料夾找出專案、worktree、分支、名稱、平常的 port
internal/host/registry/         記住專案，決定網址接到哪一份、哪些 port 要接手
internal/host/gate/             轉送、接手 port、轉址、CORS、改送請求的程式
internal/host/agent.go          定時檢查，把上面幾個串起來
internal/host/control.go        給管理程式和指令用的 API
internal/host/command.go        devdomain server 的指令
internal/term/                  指令輸出的表格和顏色（從 internal/cli 搬過來）
internal/caddyfile/render.go    多一條固定的規則
internal/api/host.go            把網頁的操作轉達給 devdomain-host
pages/auto.html                 沒有在跑、找不到網域、devdomain-host 沒開的提示頁
web/src/pages/projects.tsx      「網域」頁的專案列
web/src/pages/project-editor.tsx 編輯專案
scripts/devdomain.ps1、devdomain.sh、Dockerfile、compose.yaml、README.md、test/e2e.mjs
```

---

### 任務 1：查 port 是哪個程式開的

**檔案：** `internal/host/scan/scan.go`、`scan_windows.go`、`scan_linux.go`、`scan_darwin.go`、`scan_test.go`

**提供：**
- `type Socket struct { PID int; Addr netip.AddrPort }`
- `type Process struct { PID, Parent int; Started int64; Name, Command, Folder string }`，`Folder` 讀不到時是空白
- `func Sockets() ([]Socket, error)`、`func Inspect(pid int) (Process, error)`
- `func WaitExit(ctx context.Context, p Process)`：等到程式結束或 ctx 結束
- `func Kill(pid int) error`：連同底下的程式一起停掉
- `func Elevated() bool`

- [x] 測試 `TestSocketsFindsOwnListener`：自己開 `127.0.0.1` 和 `[::1]`，`Sockets()` 找得到，PID 是自己
- [x] 測試 `TestInspectChild`：在暫存資料夾啟動一個子程式，`Folder`、`Command`、`Parent` 都對
- [x] 測試 `TestInspectMissing`：不存在的 PID 回傳錯誤
- [x] 測試 `TestWaitExit`：子程式結束後一秒內回來
- [x] 測試 `TestKillTree`：子程式又開了子程式，`Kill` 之後兩個都不在
- [x] macOS 用 `lsof` 和 `ps`，測試 `TestParseLsof` 用固定的輸出檢查解析
- [x] Linux 在 container 裡跑，Windows 編出 `scan.test.exe` 在本機跑，兩邊都通過
- [x] commit

### 任務 2：從資料夾認出專案

**檔案：** `internal/host/project/project.go`、`look.go`、`name.go`、`project_test.go`

**需要：** `scan.Process`

**提供：**
- `type Place struct { Main, Copy, Root, Branch, Server string }`：`Copy` 是 worktree 名稱，主資料夾是空白。`Server` 是相對路徑，最上層是 `.`
- `func Locate(folder string) (Place, bool)`
- `func LocateProcess(p scan.Process, parent func(pid int) (scan.Process, error)) (Place, bool)`：順序是工作資料夾、指令裡的路徑、上層程式（最多五層）
- `type Look struct { Front bool; Port int }`、`func Inspect(folder string) Look`：前端與否、檔案裡寫的 port
- `func HasFront(root string) bool`：專案裡有沒有前端，最多往下看三層
- `func Slug(name string) string`、`func Label(server string, others []string) string`

- [x] 測試 `TestLocate`，用表格列出：主資料夾；`shop.worktrees/fix-cart` 得到 `Copy: "fix-cart"`；資料夾叫 `shop-fix-cart` 也得到 `fix-cart`；HEAD 是 SHA 時 `Branch` 是前 7 碼；`bin/Debug/net10.0` 會往上找到有 `.csproj` 的資料夾；沒有 git 回傳 false
- [x] 測試 `TestLocateProcess`：工作資料夾空白時，從 `cmd /c "cd /d C:\work\shop\web && npm run dev"` 這種上層指令找到
- [x] 測試 `TestInspect`：`next dev -p 3001` 得到 3001；`launchSettings.json` 用 http 的那個 port；`express` 不算前端；`vite`、`next`、`react-scripts`、`webpack-dev-server`、`@angular/core` 算前端
- [x] 測試 `TestSlug`：`My.Docs` 換成 `my-docs`，全是中文時得到 `project`
- [x] 測試 `TestLabel`：沒有其他 server 時是 `api`；`Shop.Control.Api` 和 `Shop.Runtime.Api` 得到 `control`、`runtime`
- [x] commit

### 任務 3：決定網址接到哪一份

**檔案：** `internal/host/registry/registry.go`、`route.go`、`state.go`、`registry_test.go`。`internal/fsutil` 把 `Lock` 移到只在 Unix 編譯的檔案

**需要：** 任務 1、2 的型別

**提供：**
- `type Server struct { Path, Label string; Front bool; Port int }`
- `type Project struct { ID, Folder, Name string; Redirect, Off bool; Servers []Server }`
- `type Running struct { Process scan.Process; Place project.Place; Look project.Look; Addrs []netip.Addr; Port int; TLS bool }`
- `type Unknown struct { PID, Port int; Command string }`
- `func Open(file string) (*Registry, error)`
- `Set(running []Running, unknown []Unknown) error`、`SetBlocked(map[int]bool)`、`Use(id, copy string) error`、`Save(p Project) error`、`Forget(id string) error`、`Assign(pid int, id, server string) error`、`SaveSettings(Settings) error`、`State() State`
- `func (r *Registry) Route(host string) Route`，`Route{ Kind Kind; Name string; Target Target }`，`Kind` 是 `Found`、`Stopped`、`Off`、`Missing`
- `type Target struct { Addrs []string; TLS bool }`：依序試的位址。開在所有位址的 server 用 `127.0.0.2`
- `func (r *Registry) Ports() []Port`，`Port{ Number int; Target Target; Redirect string }`
- `func (r *Registry) Origin(origin string) string`：頁面平常的網址
- `func (r *Registry) Rewrites(host string) map[string]string`：`localhost:5000` 對到 `api.shop.localhost`

- [x] 測試 `TestDomains`：設計文件「名稱」那張表的五個網址都接對
- [x] 測試 `TestCurrent`：沒選過用主資料夾；選了分支就用分支；分支停掉回到主資料夾；分支沒開後端時用主資料夾的後端
- [x] 測試 `TestSameFolderTwice`：同一個 server 開在 3000 和 3816，固定用 3000；只剩 3816 時用 3816
- [x] 測試 `TestPorts`：開在所有位址而且是平常的 port 時要接手；只開在 `127.0.0.1` 時不用；選了分支要接手；**只有分支在跑但沒選過時不接手**；關掉的專案不接手
- [x] 測試 `TestFrontGetsMainDomain`：先看到後端、專案裡有前端時，後端直接叫 `api`
- [x] 測試 `TestRemember`：重新打開檔案，名稱、port、自動轉址都還在，目前使用不在
- [x] 測試 `TestSaveRejects`：名稱重複、名稱不能用、port 超出範圍，錯誤訊息指出欄位
- [x] 測試 `TestRewrites`：分支的頁面對到分支的後端，其他專案對到各自的網域
- [x] commit

### 任務 4：轉送和接手 port

**檔案：** `internal/host/gate/gate.go`、`ports.go`、`cors.go`、`inject.go`、`connect.js`、`gate_test.go`

**需要：** `registry.Registry` 的 `Route`、`Ports`、`Origin`、`Rewrites`

**提供：**
- `func New(r *registry.Registry, httpsPort int) *Gate`
- `func (g *Gate) ServeHTTP(w http.ResponseWriter, r *http.Request)`：從 Caddy 來的請求
- `func (g *Gate) Sync() map[int]bool`：照 `Ports()` 接手或放掉 port，回傳接不了手的
- `func (g *Gate) Close()`：放掉 port，把往開發 server 的連線正常關掉
- 沒有 server 時回應標頭 `X-DevDomain-Page: stopped | missing | off` 和 `X-DevDomain-Name`

- [x] 測試 `TestProxy`：路徑、Host、WebSocket、持續推送都正常；server 沒開時回 502 和 `stopped`
- [x] 測試 `TestTakeOver`：真的 server 開在 `0.0.0.0`，接手之後從 `127.0.0.1` 連進來會經過 gate（只在 Windows 跑）
- [x] 測試 `TestSplitTLS`：同一個 port，https 原封不動送到 Caddy 的 port，http 自己處理
- [x] 測試 `TestRedirect`：`Sec-Fetch-Mode: navigate` 轉 307 到 https 網域，路徑和參數都在，`Cache-Control: no-store`；`fetch` 不轉；開關關掉不轉
- [x] 測試 `TestCORS`：只認 `http://localhost:3000` 的後端，從 `https://shop.localhost` 呼叫成功；事前詢問不會送到後端；外部來源原封不動
- [x] 測試 `TestInject`：加在 `<head>` 後面；分段送出的頁面，第一段不會等到最後才出來；圖片和 JSON 不動；從平常的 port 打開不加
- [x] 測試 `TestCloseIsPolite`：開著 WebSocket 時 `Close()`，server 看到的是正常結束，不是連線錯誤
- [x] 測試 `TestRelease`：server 結束後 `Sync()`，同一個 port 馬上可以再開
- [x] commit

### 任務 5：把 `devdomain-host` 跑起來

**檔案：** `internal/host/agent.go`、`control.go`、`command.go`、`spawn_windows.go`、`spawn_unix.go`、`host_test.go`、`cmd/devdomain-host/main.go`。`internal/cli/text.go` 搬到 `internal/term/term.go`

**提供：**
- `func Serve(ctx context.Context, o Options) error`，`Options{ Dir, Version, Only string; Port, HTTPSPort int; Listen []string }`，從環境變數讀：`DEVDOMAIN_HOST_DIR`、`DEVDOMAIN_HOST_PORT`、`DEVDOMAIN_HOST_LISTEN`、`DEVDOMAIN_HOST_ONLY`、`DEVDOMAIN_HTTPS_PORT`
- API 都在 `/.devdomain/host/` 底下：`GET state`、`POST use`、`PUT project`、`DELETE project/{id}`、`POST stop`、`POST assign`、`PUT settings`、`POST quit`。錯誤格式跟第一版的 API 一樣（`code`、`message`、`problems`）
- `func Run(args []string, o Options, out, errOut io.Writer) int`：`server`、`server use`、`server edit`、`server stop`
- `start` 把自己放到背景，等到能用才結束。已經在跑就不重複啟動。`stop` 用 API 請背景的程式結束

- [x] 測試 `TestDetect`：在暫存的 git 專案裡啟動一個真的 HTTP server，兩秒內出現在 `state`；結束後一秒內消失
- [x] 測試 `TestNotHTTP`：只開 TCP、不會回 HTTP 的 port 不列出來
- [x] 測試 `TestControlNeedsToken`：沒帶 token、token 不對都是 403
- [x] 測試 `TestCommand`：`server` 列出專案；`server use shop fix-cart` 切換；找不到時列出可以選的
- [x] Windows 上實際執行 `start`、`server`、`stop`
- [x] commit

### 任務 6：接上 Caddy、管理程式和啟動指令

**檔案：** `internal/caddyfile/render.go`、`internal/engine/engine.go`、`internal/app/app.go`、`internal/api/host.go`、`internal/api/api.go`、`pages/auto.html`、`Dockerfile`、`compose.yaml`、`.env.example`、`.gitignore`、`scripts/devdomain.ps1`、`devdomain.sh`

**提供：**
- `caddyfile.Env` 多 `HostPort int`，0 代表沒有自動接上的功能，這時產生的 Caddyfile 跟 0.1.0 完全一樣
- 環境變數 `DEVDOMAIN_HOST_PORT`（預設 8901）、`DEVDOMAIN_HOST_TOKEN`
- `GET /api/state` 多 `host`：`{ enabled, online, state }`。`/api/host/...` 轉達給 `devdomain-host`
- build 參數 `HOST_OS`、`HOST_ARCH`，執行檔放在 `/opt/devdomain/host/devdomain-host`

- [x] 測試 `TestAutoRule`（真的 Caddy）：`shop.localhost` 手動的優先；`api.shop.localhost` 轉給 `devdomain-host`；`evil.test` 連不上；`http://` 轉到 `https://`；全部暫停時顯示暫停中；`devdomain-host` 沒開時顯示提示頁
- [x] 測試 `TestWithoutHost`：`HostPort` 是 0 時，跟 `testdata/shop.caddyfile` 一樣
- [x] 測試 `TestHostProxy`：網頁的請求會帶上 token；`devdomain-host` 沒開時 `online` 是 false，`/api/state` 不會變慢
- [x] `up` 產生 `host/token`、比對並複製執行檔、啟動；`down` 停掉；`server` 直接交給 `devdomain-host`；用系統管理員身分執行時提醒
- [x] commit

### 任務 7：「網域」頁

**檔案：** `web/src/pages/projects.tsx`、`project-editor.tsx`、`sites.tsx`、`logs.tsx`、`settings.tsx`、`web/src/app.tsx`、`banners.tsx`、`web/src/lib/types.ts`、`api.ts`、`projects.ts`、`lib.test.ts`、`web/src/styles/pages.css`

**提供：**
- `lib/projects.ts`：`portsText(copy, project): string`、`projectOfHost(projects, host): Project | undefined`、`offUsual(project): number[]`（目前使用的那一份沒有開在平常 port 的，列出平常的 port）

- [x] 測試 `portsText`：`前端 3000、後端 5000`；只有一個 server 時只寫 port；開了兩次時寫 `前端 3000、3816`
- [x] 測試 `projectOfHost`、`offUsual`
- [x] 照 B 版做：一個專案一行，多份時用選單切換，一份時直接寫名稱。沒有在跑的排後面
- [x] 編輯專案、更多操作、認不出專案的 server、設定頁的「自動接上」、連線記錄的網域選單、`devdomain-host` 沒開的提醒
- [x] `npm --prefix web test` 和 `npm --prefix web run check` 通過
- [x] commit

### 任務 8：整體測試和說明

**檔案：** `test/e2e.mjs`、`README.md`、`docs/images/sites.png`、設計文件

- [x] `test/e2e.mjs` 加上設計文件「怎麼測」的第 1 到 5 項，用獨立的資料夾和 port，`DEVDOMAIN_HOST_ONLY` 指到暫存資料夾
- [x] 真的 Next.js 和 Vite 專案各試一次：熱更新正常、頁面沒有錯誤訊息
- [x] 用瀏覽器操作一遍：切換、編輯、停止、指定專案，淺色、深色、手機寬度
- [x] README 補上自動接上、`devdomain server`、限制和更新方式。設計文件補上實作時新做的決定
- [x] 全部測試再跑一次，清掉測試產生的東西
- [x] commit
