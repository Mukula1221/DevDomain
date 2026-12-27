# 從 DevDomain 啟動 server：第二階段實作計畫

> 接手的人：一律用 `superpowers:executing-plans` 在主對話執行，不派子 agent。〔使用者定〕步驟用勾選框追蹤進度。

**目標：** 在「網域」頁或用指令，就能啟動、停止專案的開發 server，看得到 log，也能把某個 server 改接到別台主機。

**架構：** `devdomain-host` 多一個 `runner`，負責啟動、停止和記 log。每個 server 外面包一層 `devdomain-host hold`，由它送出 Ctrl+C，`devdomain-host` 不見時也由它把 server 收掉。`registry` 知道哪些 server 是自己啟動的，才能決定要不要拿著平常的 port。

**技術：** Go 1.27（只用標準函式庫，Windows 的系統功能用 `syscall` 呼叫）、React 19、Caddy 2。

**設計文件：** `docs/superpowers/specs/2026-12-26-devdomain-host-design.md`

## Claude 自己補的決定

都寫在設計文件的 D23 到 D34。實作途中新做的也寫回那裡。

## 全部任務都要遵守

- 不用第三方套件。
- 使用者看得到的文字用繁體中文，寫短。畫面上的叫法：啟動、停止、重新啟動、看 log、啟動指令、別台主機、主資料夾、平常的 port。
- 啟動、停止、改設定都要帶 token。啟動只收專案、哪一份、哪個 server，不收指令。
- 給 server 的 port 是臨時的空 port，只開在 `127.0.0.1` 找，不能讓 Windows 跳出防火牆詢問。
- 停止時最多等的時間預設 `10s`，log 預設保留 `5` 次、每次 `5MB`，都放在「設定」頁。
- 不能停掉或影響不是 DevDomain 啟動的程式。
- 第一階段的行為不變：手動新增的網域、自己開的 server、切換分支。
- repo 內容不寫公司名稱、內部網址、Windows 帳號。

## 最容易出事的情況

每一條都要有測試，括號是負責的任務。

1. 後端用 Visual Studio 開著，在畫面按「啟動」。預期只補開前端，按「停止」也只停前端。（任務 3、5）
2. 新的分支還沒安裝套件。預期說明要在哪個資料夾執行什麼，不是一串看不懂的錯誤。（任務 1、5）
3. server 不理停止的通知，底下還有別的程式。預期時間到全部關掉，port 放掉，不留下背景程式。（任務 2、8）
4. `devdomain-host` 被強制結束。預期從它啟動的 server 自己收掉。（任務 2、8）
5. server 印出大量內容，或是中文、顏色碼。預期檔案不會超過上限，畫面沒有亂碼。（任務 2）
6. 專案的指令寫死 port，例如 `next dev -p 3001`。預期還是用給的 port，兩個分支可以同時開。（任務 1、8）

## 檔案配置

```
internal/host/project/copies.go    列出主資料夾和每個 worktree
internal/host/project/launch.go    猜啟動指令、帶入 port、看套件裝了沒
internal/host/runner/runner.go     啟動、停止、記住狀態
internal/host/runner/log.go        清理輸出、大小上限、保留幾次、讀取
internal/host/runner/hold.go       包在 server 外面的那一層，Windows 和 Unix 各一份細節
internal/host/runner/env_*.go      乾淨的環境變數
internal/host/registry/jobs.go     從 DevDomain 啟動的 server 對網址和 port 的影響
internal/host/gate/remote.go       轉到別台主機
internal/host/launch.go            把啟動、停止、log 接到 API
internal/host/run.go               devdomain run
web/src/pages/power.tsx            啟動、停止、失敗的說明、選擇要啟動的
web/src/pages/server-log.tsx       「連線記錄」頁的 server log
其他改到的：registry.go、route.go、state.go、agent.go、control.go、command.go、background.go、
scripts/devdomain.ps1、devdomain.sh、projects.tsx、project-editor.tsx、logs.tsx、settings.tsx、
pages/auto.html、compose.yaml、README.md、test/e2e.mjs
```

---

### 任務 1：列出每一份、猜指令、帶入 port

**檔案：** `internal/host/project/copies.go`、`launch.go`、`look.go`、`project_test.go`

**提供：**
- `func Copies(main string) []Place`：主資料夾排第一，再來是每個 worktree，照名稱排。`Server` 是空白。資料夾已經不在的不列
- `func Command(folder, root string) string`：猜啟動指令，猜不到是空白
- `type Launch struct { Command string; Env []string }`
- `func Prepare(folder, command string, port, usual int) Launch`：把 port 帶進指令或環境變數。`usual` 用來選 `launchSettings.json` 裡的哪一組
- `func NotInstalled(folder, root, command string) string`：套件還沒裝時，回傳要給使用者看的說明，不然是空白

- [x] 測試 `TestCopies`：主資料夾加兩個 worktree，名稱和分支都對；資料夾刪掉的不列；只有 bare repo 時，叫 `main` 的 worktree 當成主資料夾
- [x] 測試 `TestCommand`，用表格列出：只有 `package.json` 是 `npm run dev`；最上層有 `pnpm-lock.yaml` 是 `pnpm run dev`；`yarn.lock` 是 `yarn run dev`；只有 `start` 是 `npm start`；有 `.csproj` 是 `dotnet run`；`go.mod` 是空白
- [x] 測試 `TestPrepare`，用表格列出（port 都是 51234）：
  - `npm run dev`，內容是 `next dev -p 3001`：`npm run dev -- --port 51234`
  - `pnpm run dev`，內容是 `vite`：`pnpm run dev --port 51234`
  - `npm run dev -- --turbo`，內容是 `next dev`：`npm run dev -- --turbo --port 51234`
  - `npm start`，內容是 `set A=1&& node scripts/start.js`：指令不變，環境變數有 `PORT=51234`
  - `npm run dev`，內容是 `vitest`：指令不變
  - `npx vite`：`npx vite --port 51234`
  - `python app.py --port {port}`：`python app.py --port 51234`
  - `dotnet run`：`dotnet run --no-launch-profile`，環境變數有 `ASPNETCORE_URLS=http://localhost:51234` 和那一組的設定，沒有 `PORT`
  - 每一種都有 `BROWSER=none`
- [x] 測試 `TestNotInstalled`：有 `dependencies`、往上到專案最上層都沒有 `node_modules` 時，說明裡有資料夾和 `npm install`；最上層有就算有裝；`dotnet run` 不檢查
- [x] commit

### 任務 2：啟動、停止、記 log

**檔案：** `internal/host/runner/`、`internal/host/scan/tree.go`、`cmd/devdomain-host/main.go`

**提供：**
- `func Hold(args []string) int`：`hold <最多等多久> <指令>`。標準輸入關掉就停止 server，回傳 server 的結束代碼
- `type Spec struct { Project, Copy, Server, Folder, Command, Log string; Env []string; Port int }`，`Log` 是 log 要放的資料夾
- `type Job struct { Spec; ID string; PID, Code int; Stopping, Failed, Ready bool; Lines []string }`
- `type Limits struct { Wait time.Duration; Runs int; Size int64 }`
- `func New(changed func()) *Runner`
- `Start(Spec, Limits) (Job, error)`、`Fail(Spec, message string)`、`Stop(ids ...string)`（等到都停了才回來）、`Ready(id string)`、`Clear(id string)`、`Jobs() []Job`、`Close()`
- `func Runs(folder string) []Run`、`func Read(folder, run string, after int64, limit int) (text string, next int64, err error)`
- `func scan.Under(pid int, roots map[int]bool) (root int, ok bool)`：往上找，看是不是某個程式底下開的

- [x] 測試 `TestStartAndStop`：啟動後 log 有內容；停止時 server 收得到通知，有時間收尾；`Stop` 回來時底下的程式都不在；不算失敗
- [x] 測試 `TestStubborn`：不理通知的 server，等待時間設 `300ms`，時間到連同底下的程式都不在
- [x] 測試 `TestStdinStaysOpen`：server 讀標準輸入時不會馬上讀到結尾
- [x] 測試 `TestFailure`：結束代碼 3 的指令，`Failed`、`Code: 3`，`Lines` 是最後幾行；跑起來過的 `Ready` 是 true
- [x] 測試 `TestHoldFollowsHost`：直接結束 runner 那一邊的程式，server 跟著收掉
- [x] 測試 `TestCleaner`：顏色碼、視窗標題的控制碼拿掉，一段控制碼被切成兩次送也一樣；`\r\n` 和單獨的 `\r` 都換成 `\n`；中文不變
- [x] 測試 `TestLogLimit`：超過上限時留下後面的，檔案不超過上限，用之前的位置接著讀不會亂
- [x] 測試 `TestKeepRuns`：保留 2 次時，啟動第三次會刪掉最舊的；還在跑的不刪
- [x] 測試 `TestUnder`：孫子程式找得到，不相干的找不到
- [x] Windows：主控台換成 UTF-8；環境變數用 `CreateEnvironmentBlock`，測試 `TestCleanEnvironment` 確認自己加的變數不會傳下去、`PATH` 有值
- [x] Linux 在 container 裡跑，Windows 在本機跑，兩邊都通過
- [x] commit

### 任務 3：對網址和 port 的影響

**檔案：** `internal/host/registry/jobs.go`、`registry.go`、`route.go`、`state.go`、`registry_test.go`

**需要：** 任務 1 的 `Copies`、`Command`

**提供：**
- `Server` 多 `Command, Remote string; Away, AnyCert, Skip bool`，`Settings` 多 `StopWait string; LogRuns int; LogSize string`
- `Running` 多 `Job string`（空白代表不是從這裡啟動的）、`Given bool`（port 是 DevDomain 給的）
- `type Job struct { ID, Project, Copy, Server string; Stopping, Failed, Ready bool; Code int; Lines []string }`、`SetJobs([]Job)`
- `type Start struct { Project, Copy, Server, Folder, Root, Command string; Usual int }`、`func (r *Registry) Plan(id, copy string, servers []string) ([]Start, error)`：不寫 server 就是這一份缺的全部
- `Target` 多 `Remote *url.URL; AnyCert bool`，`Kind` 多 `Starting`
- `State`：`ProjectState` 多 `Folders`、`Failures`、`Guesses`，`CopyServer` 多 `State`（`running`、`starting`、`stopping`）和 `Ours`

- [x] 測試 `TestPlan`：主資料夾已經有後端在跑，只列前端；`Skip` 的不列，指定才列；別台主機的不列；沒有指令的說明是哪個 server；沒有那個資料夾時說明；已經全部在跑時說明；關掉的專案不能啟動
- [x] 測試 `TestStarting`：主資料夾在跑時，啟動並選了分支，網址先維持主資料夾，分支的 server 開好才換過去；啟動超過 30 秒，選擇還在；沒有任何一份在跑時，網址是 `Starting`
- [x] 測試 `TestGivenPorts`：從 DevDomain 啟動的主資料夾，平常的 port 要接手，畫面顯示平常的 port；分支沒選過不接手；選了要接手
- [x] 測試 `TestAway`：平常的 port 和 `api.shop.localhost` 都轉到別台主機；分支自己有開後端時，分支的網址用自己的；關掉就恢復
- [x] 測試 `TestSaveRejects` 補上：網址沒有 `http://`、打開了但沒填網址、轉給自己的 port、`.localhost` 的網域
- [x] 測試 `TestSettings`：新的三個設定超出範圍時指出欄位；舊的設定檔沒有這些欄位時用預設值
- [x] commit

### 任務 4：轉到別台主機

**檔案：** `internal/host/gate/remote.go`、`gate.go`、`gate_test.go`、`pages/auto.html`、`internal/caddyfile/auto_test.go`

- [x] 測試 `TestRemote`：對方收到的 Host 是自己的、沒有 `X-Forwarded-*`、路徑前面的 `/search` 有加上；WebSocket 會通；轉址回自己時換回本機的網址；從 `https://shop.localhost` 呼叫時 CORS 會過
- [x] 測試 `TestRemoteCertificate`：憑證不被信任時回 502 並說明原因，關掉檢查就會通
- [x] 測試 `TestStartingPage`：`Starting` 回 503 和 `X-DevDomain-Page: starting`
- [x] 提示頁多「正在啟動」和「連不到別台主機」
- [x] commit

### 任務 5：接到 API

**檔案：** `internal/host/launch.go`、`agent.go`、`control.go`、`background.go`、`host.go`、`host_test.go`、`internal/api/host.go`

**提供：**
- `POST start { project, copy, servers, use }`、`POST restart { project, copy, servers }`
- `POST stop` 多 `servers` 和 `ours`（只停從 DevDomain 啟動的）
- `DELETE failure/{id}`
- `GET log?project=&server=&copy=&run=&after=`，回 `{ runs: [{ id, copy, title, started, active }], run, text, next }`
- `POST attach { pid, folder, project }`，給 `devdomain run` 用
- 管理程式轉達時帶上網址後面的參數

- [x] 測試 `TestLaunch`：啟動真的 server，網址會通、平常的 port 也會通；`State` 依序是 `starting`、`running`；停止後都不在
- [x] 測試 `TestLaunchMissing`：後端自己開著，啟動只開前端，`ours` 的停止不會動到後端
- [x] 測試 `TestLaunchFails`：失敗時 `Failures` 有最後幾行，`DELETE failure` 之後不在
- [x] 測試 `TestLaunchNeedsPackages`：沒有裝套件時，`Failures` 說明要執行什麼
- [x] 測試 `TestQuitStopsServers`：`Stop(o)` 回來之後，從 DevDomain 啟動的 server 都不在，自己開的還在
- [x] 測試 `TestAttach`：接上之後 `Given` 是 true，主資料夾平常的 port 會通
- [x] 測試 `TestHostRelayQuery`：`GET /api/host/log?after=1` 的參數有送到
- [x] 一個程式開了好幾個 port，或同一次啟動有好幾個 server 時，優先用給的 port
- [x] commit

### 任務 6：指令

**檔案：** `internal/host/command.go`、`run.go`、`host_test.go`、`scripts/devdomain.ps1`、`devdomain.sh`、`cmd/devdomain-host/main.go`

- [x] 測試 `TestStartCommand`：`server start shop` 等到打得開才結束，印出網址；失敗時印出最後幾行，結束代碼是 1；`--only api` 只開後端；`--use` 會切換
- [x] 測試 `TestLogsCommand`：印出 log；`-n 1` 只印一行；兩個 server 時每行前面有名稱；沒有 log 時說明
- [x] 測試 `TestStopCommand`：全部都是從 DevDomain 啟動的就不問；有別人開的才問
- [x] 測試 `TestRunCommand`：在專案資料夾裡執行，網址會通；結束代碼跟指令一樣；`--as` 找不到專案時列出有哪些
- [x] `server edit` 加上 `command`、`start`、`remote`、`useremote`、`verify`，每個參數後面有一句說明
- [x] `run` 交給 `devdomain-host`，保留使用者目前的資料夾。更新時先把舊的執行檔改名，`devdomain run` 還開著也換得掉
- [x] 從 PowerShell 7 和 cmd 都實際執行一次，包含指令裡有 `--` 和空白的
- [x] commit

### 任務 7：畫面

**檔案：** `web/src/pages/power.tsx`、`server-log.tsx`、`projects.tsx`、`project-editor.tsx`、`logs.tsx`、`settings.tsx`、`sites.tsx`、`web/src/state.tsx`、`web/src/lib/types.ts`、`api.ts`、`projects.ts`、`lib.test.ts`、`web/src/styles/pages.css`

**提供：**
- `lib/projects.ts`：`missing(project): ProjectServer[]`（目前這一份缺的，不含不一起啟動的和用別台主機的）、`ours(project): ProjectCopy['servers']`、`portsText` 會寫「啟動中」「停止中」「用 test.example.com」

- [x] 測試 `missing`、`ours`、`portsText`
- [x] 「啟動」「停止」放在那一份的名稱旁邊。補開其中一個時，按鈕寫清楚是哪個，例如「啟動前端」
- [x] 「選擇要啟動的」：選哪一份、哪些 server、要不要切換過去。每個 server 顯示會執行的指令
- [x] 失敗時在那一列下面顯示最後幾行，有「看 log」和關閉
- [x] 「連線記錄」頁多「server log」：選 server、選哪一次，新的在最下面，捲到最下面時自動跟著捲
- [x] 編輯專案、設定頁、用系統管理員身分在跑時的提醒
- [x] 有 server 正在啟動或停止時，畫面更新得快一點
- [x] `npm --prefix web test` 和 `npm --prefix web run check` 通過
- [x] commit

### 任務 8：整體測試和說明

**檔案：** `test/e2e.mjs`、`README.md`、`docs/images/sites.png`、`compose.yaml`、設計文件

- [x] `test/e2e.mjs` 加上設計文件「怎麼測」的第 6 到 8 項
- [x] 真的 Next.js、Vite、ASP.NET Core 專案各試一次：從畫面啟動、看 log、停止，熱更新正常，兩個分支同時開
- [x] 用瀏覽器操作一遍，淺色、深色、手機寬度
- [x] README 補上啟動、log、`devdomain run`、別台主機。版本改成 0.3.0
- [x] 全部測試再跑一次，清掉測試產生的東西
- [x] commit
