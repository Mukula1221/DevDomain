# DevDomain 第一版實作計畫

> 接手的人：一律用 `superpowers:executing-plans` 在主對話執行，不派子 agent。〔使用者定〕步驟用勾選框追蹤進度。

**目標：** 做出一個 image，用網頁或指令管理本機開發用的 https 網域。

**架構：** 一個 Go 執行檔負責全部的事：存設定、產生 Caddyfile、控制 Caddy、下載新版 Caddy、提供網頁和指令。有介面的版本由 Go 程式看守 Caddy。cmd 版由 Go 程式準備好設定之後，直接換成 Caddy 執行。

**技術：** Go 1.27（只用標準函式庫）、React 19、TypeScript、Vite、Caddy 2。

**設計文件：** `docs/superpowers/specs/2026-12-26-devdomain-design.md`

## Claude 自己補的決定

- 第一次提交放在 `feature/first-version` 分支，`main` 等使用者決定再建。〔Claude 定〕
- Go 不用任何第三方套件。〔Claude 定〕少一層更新和資安負擔。密碼雜湊直接用 `caddy hash-password`。
- 網頁只用 `react`、`react-dom`、`lucide-react`（圖示）。〔Claude 定〕
- 網頁每 3 秒問一次狀態，分頁切到背景就停。〔Claude 定〕比維持長連線單純，沒開網頁時也不耗資源。

## 全部任務都要遵守

- 對外的 port 只綁 `127.0.0.1`。預設 80、443、8900，可以用環境變數改。
- container 內外用同一個 port 號碼。
- container 用一般使用者執行，系統檔案唯讀，`cap_drop: ALL`。
- 使用者看得到的文字用繁體中文，寫短，不解釋程式內部。
- 同一個東西在網頁、指令、README 的叫法一致：網域、目標、路徑規則、啟動、暫停、重新啟動、重設設定、全部重設、變更紀錄、連線記錄、憑證、Caddy 版本。
- Caddy 不接受的設定不能存檔，原本的網域要繼續運作。
- repo 內容不寫公司名稱、內部網址、Windows 帳號。

## 最容易出事的情況

每一條都要有測試，括號是負責的任務。

1. 使用者把整串網址貼進網域或目標欄位，例如 `https://Shop.localhost/`。預期自動整理成 `shop.localhost`。（任務 1）
2. 網頁開著編輯視窗時，又用指令改了同一筆網域。預期儲存時提醒，不能默默蓋掉。（任務 6）
3. 下載新版 Caddy 到一半斷線，或檔案內容不對。預期繼續用原本的版本。（任務 5）
4. 自訂指令寫錯。預期顯示是哪一筆網域的第幾行有問題，原本的網域不受影響。（任務 4）
5. 開發 server 開在 `::1`，container 連不到。預期提示怎麼改，不是只說「連不到」。（任務 10、12）

## 檔案配置

```
cmd/devdomain/main.go        程式進入點，決定要當服務還是當指令
internal/config/             設定的資料結構、檢查規則、存檔和變更紀錄
internal/caddyfile/          把設定轉成 Caddyfile
internal/caddy/              控制 Caddy：套用設定、檢查設定、停止
internal/versions/           查新版、下載、核對、切換 Caddy 版本
internal/hostaddr/           找出連回本機的位址、檢查目標連不連得到
internal/engine/             把上面的東西串起來，網頁和指令都呼叫這裡
internal/supervisor/         有介面的版本用來看守 Caddy
internal/accesslog/          讀連線記錄
internal/api/                網頁用的 API
internal/cli/                指令
web/                         網頁介面
pages/                       開發 server 沒開、暫停中的提示頁
Dockerfile、compose.yaml     打包和啟動
devdomain.cmd、devdomain.sh  本機用的指令入口
test/e2e.mjs                 對真的 container 跑的整體測試
```

---

### 任務 1：設定的資料結構和檢查規則

**檔案：** `internal/config/config.go`、`validate.go`、`validate_test.go`

**提供：**
- `type Config struct { Schema int; Paused bool; Settings Settings; Sites []Site }`
- `type Site struct { ID, Name string; Domains []string; Paused bool; Rev int; Action; Rules []Rule; Options Options }`
- `type Action struct { Type string; Targets []string; Scheme, Folder string; SPA, Browse bool; RedirectTo string; RedirectCode int; KeepPath bool; Body string; Status int; ContentType string }`
- `func Default() Config`、`func NewSite() Site`
- `func Normalize(c *Config)`、`func Validate(c Config) Problems`
- `type Problem struct { Site, Field, Message string }`
- `func ParseTarget(raw, scheme string) (Target, error)`，`Target{ Host string; Port int; Scheme string; Local bool }`

- [x] 測試網域整理：`https://Shop.localhost/` → `shop.localhost`、`myapp` → `myapp.localhost`、`*.shop.localhost` 照收、`商店.localhost` 和 `a b` 要報錯。
- [x] 測試目標整理：`5173`、`:5173`、`localhost:5173`、`http://localhost:5173/`、`127.0.0.1:5173`、`[::1]:5173` 都整理成 `localhost:5173` 而且 `Local` 是 true。`https://localhost:7001` 的 Scheme 是 `https`。`localhost:5173/app`、`localhost:99999`、`localhost` 要報錯。
- [x] 測試重複的網域、保留網域 `devdomain.localhost`、路徑規則沒有 `/` 開頭、逾時寫 `5 sec`、標頭名稱有空白，都要報錯，並指出是哪一筆的哪個欄位。
- [x] 實作到測試通過，commit。

### 任務 2：存檔和變更紀錄

**檔案：** `internal/config/store.go`、`store_test.go`

**提供：**
- `func OpenStore(dir string) (*Store, error)`
- `Load() (Config, error)`、`Save(c Config, label string) error`、`Lock() (unlock func(), err error)`
- `History() ([]Entry, error)`、`At(id string) (Config, error)`

- [x] 測試：沒有檔案時回傳預設值。存檔再讀回來內容一樣。存到一半失敗時舊檔還在（先寫暫存檔再改名）。
- [x] 測試：保留筆數設 3 時，存 5 次只留最新 3 筆。檔案壞掉時報錯，不能當成空設定蓋掉。
- [x] 實作到測試通過，commit。

### 任務 3：產生 Caddyfile

**檔案：** `internal/caddyfile/render.go`、`quote.go`、`render_test.go`、`testdata/*.caddyfile`

**提供：**
- `type Env struct { HostAddr string; HTTPPort, HTTPSPort, UIPort int; UI bool; DataDir, PagesDir, SitesDir, AdminSocket string }`
- `func Render(c config.Config, env Env) Output`，`Output{ Text string; Blocks []Block }`，`Block{ Site string; Field string; Start, End int }` 記錄自訂指令在第幾行。

- [x] 測試每種類型和每個參數產生的內容，並且用真的 Caddy 執行 `caddy adapt` 確認接受。
- [x] 測試各種特殊字元（引號、反斜線、大括號、換行、反引號）經過 `caddy adapt` 之後，內容和輸入一樣。
- [x] 測試 HTTPS port 不是 443 時，http 轉 https 的網址有帶 port。
- [x] 測試全部暫停、單筆暫停時改成顯示暫停頁。
- [x] 實作到測試通過，commit。

### 任務 4：控制 Caddy

**檔案：** `internal/caddy/admin.go`、`command.go`、`explain.go`、對應的測試

**提供：**
- `type Admin struct`，`Load(ctx, caddyfile string) error`、`Running(ctx) bool`、`Stop(ctx) error`
- `func Validate(ctx, bin, caddyfile string) error`、`func HashPassword(ctx, bin, plain string) (string, error)`
- `func Explain(err error, out caddyfile.Output) error` 把 Caddy 的錯誤行號換成「哪一筆網域、自訂指令第幾行」

- [x] 測試：錯誤訊息 `Caddyfile:23: unrecognized directive: foo` 對到自訂指令第 2 行。
- [x] 測試：Caddy 沒在跑時 `Running` 是 false，不會卡住。
- [x] 實作到測試通過，commit。

### 任務 5：Caddy 版本

**檔案：** `internal/versions/versions.go`、`release.go`、對應的測試

**提供：**
- `func Open(dir, bundledBin, bundledVersion string, src Source) (*Manager, error)`
- `Active() (bin, version string)`、`Status() Status`
- `Check(ctx) (Status, error)`、`Install(ctx, version string, progress func(done, total int64)) error`
- `Switch(version string) error`、`Rollback() error`、`Skip(version string) error`
- `EnsureFirst(ctx, progress) error`：第一次啟動用最新穩定版，失敗就用 image 附的。

- [x] 測試版本比較：`2.9.1 < 2.10.0 < 2.11.9`，`2.12.0-beta.1` 不算穩定版。
- [x] 測試下載：檢查碼不對、下載中斷、壓縮檔裡沒有 `caddy`，都要留在原本的版本，不留半套檔案。
- [x] 測試查不到新版時不影響目前的狀態。
- [x] 測試切換後新版起不來時，自動換回上一版。
- [x] 實作到測試通過，commit。

### 任務 6：串起來

**檔案：** `internal/hostaddr/hostaddr.go`、`internal/engine/engine.go`、對應的測試

**提供：**
- `hostaddr.Detect(ctx, candidates []string, port int, token string) (string, bool)`
- `hostaddr.Check(ctx, target config.Target, hostAddr string) Reach`，結果是 `ok`、`refused`、`timeout`、`unresolved`
- `engine.Change(ctx, label string, edit func(*config.Config) error) error`
- `engine.SaveSite(ctx, site config.Site) (config.Site, error)`，`Rev` 對不上時回傳 `ErrStale`

- [x] 測試：Caddy 拒絕設定時不存檔，回傳看得懂的原因。
- [x] 測試：存檔失敗時把 Caddy 換回原本的設定。
- [x] 測試：同一筆網域被別人改過時，儲存回傳 `ErrStale`。
- [x] 實作到測試通過，commit。

### 任務 7：常駐服務

**檔案：** `internal/supervisor/supervisor.go`、`cmd/devdomain/main.go`、對應的測試

- [x] 測試：Caddy 意外結束時自動重開，連續失敗時間隔拉長。收到停止訊號時先讓 Caddy 正常結束。
- [x] 測試：更新後的新版在期限內沒起來，換回舊版再啟動。
- [x] cmd 版：準備好設定後用 `exec` 換成 Caddy。
- [x] 實作到測試通過，commit。

### 任務 8：指令

**檔案：** `internal/cli/*.go`、對應的測試

指令：`list`、`add`、`edit`、`rm`、`start`、`pause`、`restart`、`reset`、`status`、`logs`、`check`、`caddyfile`、`history`、`restore`、`export`、`import`、`settings`、`cert`、`update`、`version`、`help`。

- [x] 測試每個指令的輸出和結束代碼。找不到網域時列出有哪些網域。
- [x] 測試 `edit <網域> 參數=值` 可以改到每一個參數，寫錯參數名稱時列出可用的。
- [x] 實作到測試通過，commit。

### 任務 9：網頁用的 API

**檔案：** `internal/accesslog/accesslog.go`、`internal/api/api.go`、對應的測試

- [x] 測試：別的網站送來的請求被擋掉。`Host` 不是本機時被擋掉。
- [x] 測試：欄位錯誤回傳 422 和欄位名稱。`Rev` 對不上回傳 409。
- [x] 測試：連線記錄檔輪替後還能繼續讀。
- [x] 實作到測試通過，commit。

### 任務 10：網頁介面

**檔案：** `web/`

頁面：網域、連線記錄、憑證、Caddy 版本、變更紀錄、設定。

- [x] 測試表單資料的整理和錯誤對應。
- [x] 每個會等待的操作都看得出正在處理，失敗時保留使用者填的內容。
- [x] 鍵盤可以操作，淺色和深色都看得清楚，手機寬度不會跑版。
- [x] commit。

### 任務 11：打包

**檔案：** `Dockerfile`、`compose.yaml`、`devdomain.cmd`、`scripts/devdomain.ps1`、`devdomain.sh`、`pages/`

- [x] `devdomain up` 建立 image 並啟動，`devdomain up --cmd` 換成 cmd 版。
- [x] 量兩種版本實際吃多少記憶體。
- [x] commit。

### 任務 12：整體測試和說明文件

**檔案：** `test/e2e.mjs`、`README.md`

- [x] 對真的 container 測：https、http 轉 https、路徑規則、WebSocket、暫停頁、目標沒開的提示頁、重設、還原、cmd 版、重新啟動後設定還在、更新和換回上一版。
- [x] 在 container 裡的 Chrome 加入根憑證，確認打開網域沒有憑證警告。
- [x] 用瀏覽器把每個頁面實際操作一次。
- [x] README 寫安裝、信任憑證、操作、常見問題、移除方式。
- [x] commit。
