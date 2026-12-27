# 右下角的小圖示和 Linux 支援：0.4.0 實作計畫

> 接手的人：一律用 `superpowers:executing-plans` 在主對話執行，不派子 agent。〔使用者定〕步驟用勾選框追蹤進度。

**目標：** Windows 右下角有 DevDomain 的圖示，點下去可以打開管理畫面、打開和啟動專案、關掉 DevDomain。Linux 每一版都實際測過，可以寫成正式支援。

**架構：** 圖示由 `devdomain-host` 顯示。`internal/host/tray` 只管圖示、清單、通知怎麼出現在 Windows 上，不知道什麼是專案。`internal/host/tray.go` 從專案的狀態算出清單，並接上啟動、關掉這些動作。

**技術：** Go 1.27（只用標準函式庫，Windows 的系統功能用 `syscall` 呼叫）、React 19。

**設計文件：** `docs/superpowers/specs/2026-12-27-devdomain-tray-design.md`

## Claude 自己補的決定

小圖示的都寫在設計文件的 D38 到 D43。實作途中新做的也寫回那裡。Linux 的有兩條：

- 測 Linux 時，開一個有特權的 container，裡面裝自己的 Docker，測完整個刪掉。〔Claude 定・使用者看過 12/27〕這台電腦沒有別的 Linux。
- README 寫「Windows 和 Linux 驗證過，macOS 還沒有」。〔Claude 定・使用者看過 12/27〕手邊沒有 Mac。

## 全部任務都要遵守

- 不用第三方套件。
- 使用者看得到的文字用繁體中文，寫短。清單的叫法固定是：打開 DevDomain、在跑的專案、啟動專案、關掉 DevDomain、正在關掉、啟動中、停止中、別台主機、主資料夾。
- 自動測試不能在使用者的右下角放圖示。
- 第一、二階段的行為不變。
- repo 內容不寫公司名稱、內部網址、Windows 帳號。

## 最容易出事的情況

每一條都要有測試，括號是負責的任務。

1. 檔案總管重開，工作列重新建立。預期圖示自己補回來。（任務 4）
2. Docker 或 Podman 關了，圖示還在。預期說明要先開什麼，不是打開連不上的網頁。（任務 5）
3. 清單開著的時候又按一次圖示，或鍵盤的 `Enter` 送來兩次。預期不會疊出兩份清單。（任務 4）
4. 連續啟動好幾個專案，通知一個接一個。預期點通知打開的是那一則說的專案。（任務 4）
5. 分支的資料夾名稱有 `&`。預期照樣顯示，不會變成底線。（任務 4）
6. 關掉時 server 很慢才停。預期清單只剩「正在關掉」，不能再按其他的。（任務 5）
7. 用系統管理員身分執行 `devdomain up`。預期點圖示有反應，打開的瀏覽器是一般身分。（任務 7）

## 檔案配置

```
internal/host/tray/tray.go           清單的一行長什麼樣子，三個系統共用
internal/host/tray/tray_windows.go   圖示、通知、詢問視窗
internal/host/tray/menu_windows.go   清單的畫法：深淺色、前面的圖示、右邊的字
internal/host/tray/tray_other.go     macOS 和 Linux 不做事
internal/host/tray/icon.ico          從 web/public/icon.svg 轉出來的
internal/host/tray.go                清單的內容，和點下去做的事
test/linux.mjs、test/linux.Dockerfile  在獨立的 Linux 裡跑整體測試
其他改到的：host.go、background.go、control.go、launch.go、power.go、run.go、runner/hold*.go、
project/launch.go、registry/state.go、scripts/devdomain.ps1、devdomain.sh、test/e2e.mjs、
web/src/lib/projects.ts、types.ts、compose.yaml、README.md
```

---

### 任務 1：修兩個小問題

**檔案：** `internal/host/project/launch.go`、`internal/host/run.go`、`internal/host/runner/hold.go`、`hold_unix.go`、`hold_windows.go`、`devdomain.sh`

**提供：**
- `func ExitCode(s *os.ProcessState) int`（`runner`）：結束代碼。Linux 和 macOS 上被訊號停掉的，是 128 加上訊號的號碼，跟終端機一樣
- `func PassOn(cmd *exec.Cmd, s os.Signal)`（`runner`）：把別人送來的停止通知交給底下的指令

- [x] 測試 `TestPrepare` 加兩列：`"C:\Program Files\dotnet\dotnet.exe" run` 有 `ASPNETCORE_URLS`、沒有 `PORT`；`"/opt/my tools/npx" vite` 有 `--port 51234`
- [x] 測試 `TestNotInstalled` 加一列：`"C:\Program Files\nodejs\node.exe" server.mjs` 要提醒
- [x] `program` 遇到開頭的引號時，取引號裡面的整段
- [x] 測試 `TestRunStopped`（Linux、macOS）：對執行中的 `devdomain run` 送 `SIGTERM`，server 結束，結束代碼是 143
- [x] `RunHere` 收到 `SIGTERM` 時交給底下的指令。`Ctrl+C` 不用，終端機本來就會送給全部的程式
- [x] `devdomain.sh` 的 `server` 和 `run` 改用 `exec`，停止通知才到得了 `devdomain-host`
- [x] commit

### 任務 2：整體測試在 Linux 上直接能跑

**檔案：** `test/e2e.mjs`、`test/linux.mjs`、`test/linux.Dockerfile`

- [x] `e2e.mjs`：Docker 直接裝在 Linux 上時，手動新增的網域連的 server 開在 `0.0.0.0`，不要求偵測到本機位址
- [x] `e2e.mjs`：示範專案的每一份都放一個空的 `node_modules`
- [x] `e2e.mjs` 的 `devdomain run` 那一步，在 Linux 和 macOS 上多確認一件事：停掉指令，server 跟著結束
- [x] `linux.mjs`：建立 container、複製 repo、執行 `./devdomain.sh up`、`trust`、`untrust`、`down`，再跑 `e2e.mjs`。每一步印出過或沒過，最後全部刪掉。加 `--keep` 會留著下次用
- [x] 執行 `node test/linux.mjs`，預期全部通過
- [x] commit

### 任務 3：清單的內容

**檔案：** `internal/host/registry/state.go`、`jobs_test.go`、`internal/host/tray/tray.go`、`internal/host/tray.go`、`internal/host/tray_test.go`、`web/src/lib/projects.ts`、`types.ts`、`lib.test.ts`

**提供：**
- `ProjectState.Missing []string`（`json:"missing"`）：按「啟動」會開起來的 server。規則從 `projects.ts` 搬過來，網頁和清單才會一致
- `type Item struct { Text, Detail string; Icon rune; Do func(); More []Item }`（`tray`）：沒有內容的是分隔線，沒有 `Do` 的只能看
- `func menuOf(s State, do actions) []tray.Item`，`type actions struct { home, quit func(); open func(url string); start func(registry.ProjectState) }`

- [x] 測試 `TestMissing`（`registry`）：把 `lib.test.ts` 的「找得出目前這一份還缺哪些 server」整組搬過來
- [x] `lib.test.ts` 改成看 `project.missing`，`projects.ts` 的 `missing` 只負責把路徑換成 server
- [x] 測試 `TestMenu`，用表格列出專案的狀態和清單的樣子：
  - 沒有專案：打開 DevDomain、分隔線、關掉 DevDomain
  - `shop` 在跑 `fix-cart`、`blog` 沒在跑：跟設計文件的圖一樣
  - 還在啟動：右邊是「啟動中」，點下去照樣打開網域
  - 只有後端在跑：打開 `https://api.shop.localhost`；「啟動專案」裡有 `shop`，右邊是「前端」
  - 前端改用別台主機：右邊是「別台主機」，打開 `https://shop.localhost`
  - 開關關掉的專案：兩邊都沒有
  - cmd 版（`UIPort` 是 0）：沒有「打開 DevDomain」
  - https 開在 8443：網址有 `:8443`
- [x] commit

### 任務 4：圖示本身

**檔案：** `internal/host/tray/`

**提供：**
- `func New(tip string, items func() []Item) *Tray`：先準備好，`Show` 才會出現
- `func (t *Tray) Show() error`
- `func (t *Tray) Notify(title, text string, click func())`
- `func (t *Tray) Ask(title, text string) bool`
- `func (t *Tray) Close()`
- `func Open(url string) error`：用預設瀏覽器打開，瀏覽器一定是一般身分
- 沒有放上去時，上面的方法都能呼叫，只是不做事。macOS 和 Linux 上永遠是這樣

- [x] 先寫一個丟掉的小程式，在真的 Windows 上確認：圖示、深色清單、前面的圖示、右邊的字、通知上的程式名稱。結果寫回設計文件的「還沒實際驗證的推測」
- [x] 測試（只在 Windows 跑，圖示和清單換成假的，不會真的出現）：
  - `TestClick`：左鍵、右鍵、`Enter` 都會跳出清單，選了會呼叫對應的 `Do`
  - `TestOneMenu`：清單開著時再點，不會開第二份
  - `TestTaskbarRestart`：收到 `TaskbarCreated`，圖示會再放一次
  - `TestNotices`：連續三則通知一次只出現一則，點第二則呼叫第二則的動作
  - `TestMenuText`：`R&D` 顯示成 `R&D`，右邊的字用 tab 隔開，沒有 `Do` 的是灰色
  - `TestClose`：關掉之後圖示拿掉，視窗也不在了
- [x] 用 `web/public/icon.svg` 轉出 `icon.ico`，大小有 16、20、24、32、40、48、64
- [x] commit

### 任務 5：接上 devdomain-host 和 devdomain up

**檔案：** `internal/host/tray.go`、`host.go`、`control.go`、`background.go`、`launch.go`、`power.go`、`scripts/devdomain.ps1`

**提供：**
- `Options.UIPort`、`State.UIPort`（`json:"uiPort"`）：管理畫面的 port，cmd 版是 0。環境變數是 `DEVDOMAIN_UI_PORT`
- 清單上的動作跟指令一樣透過 `Client` 送到 API，「啟動」的規則才只有一份
- `func follow(look func() (State, error), id, key string, left []string, each func(p registry.ProjectState, path, state string)) (registry.ProjectState, []registry.Failure, error)`：等到都好了或失敗，`devdomain server start` 和清單共用

- [x] 測試 `TestTrayStart`：從清單啟動，好了之後通知「shop 好了」，點下去打開 `https://shop.localhost`；失敗時通知「shop 沒有啟動成功」
- [x] 測試 `TestTrayOpen`：https 的 port 沒人開時不打開瀏覽器，通知「DevDomain 的 container 沒有在跑」
- [x] 測試 `TestTrayQuit`：先問一次，寫出會停掉幾個 server；按取消什麼都不做；同意之後執行 `devdomain.cmd down`，清單只剩「正在關掉」；指令失敗時通知原因，清單恢復
- [x] 測試 `TestStartInBackground` 加一種：管理畫面的 port 改了，會換新的
- [x] `Serve` 開始時放圖示，server 都停好之後才拿掉。設了 `DEVDOMAIN_HOST_ONLY`（整體測試用）時不放
- [x] `devdomain.ps1`：啟動 `devdomain-host` 時帶 `DEVDOMAIN_UI_PORT`，cmd 版帶 0
- [x] commit

### 任務 6：版本和文件

- [x] `compose.yaml` 改成 0.4.0
- [x] README：開始用、小圖示的說明、看不到圖示時怎麼辦、Linux 已驗證、怎麼在 Windows 上測 Linux
- [x] 設計文件：兩份的「還沒實際驗證的推測」換成實際結果
- [x] commit

### 任務 7：全部測一遍，實際操作

- [x] 單元測試：Linux 全部套件，Windows 的 scan、project、registry、runner、gate、tray、host，網頁的 vitest 和 tsc
- [x] 整體測試：Windows 一次、Linux 一次
- [x] 在真的 Windows 11 上：淺色、深色、125% 的螢幕、鍵盤操作、系統管理員身分、更新版本後圖示的位置
- [x] 用真的滑鼠點一次（使用者 12/27 點過，清單有跳出來）
- [ ] 真的重開檔案總管（要由使用者確認）
- [x] 更新使用者正在用的 DevDomain，確認資料都還在
- [x] 清掉測試用的 container、volume、image 和暫存檔
