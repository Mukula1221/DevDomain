# 給 AI 工具用的 MCP server：0.6.0 實作計畫

> 接手的人：一律用 `superpowers:executing-plans` 在主對話執行，不派子 agent。〔使用者定〕步驟用勾選框追蹤進度。

**目標：** Claude Code、Codex、VS Code 連 `http://localhost:8900/mcp`，就能查 DevDomain 的專案、看 log、啟動和停止 server。

**架構：** 管理程式（在 container 裡）多一個 `/mcp` 路徑。`internal/mcp` 只管協定，不知道 DevDomain 的事。`internal/api/assistant.go` 是七個功能，透過 `devdomain-host` 做事，跟管理畫面走同一條路。

**技術：** Go 1.27（只用標準函式庫）、React 19、Node 24（只用在測試）。

**設計文件：** `docs/superpowers/specs/2026-12-27-devdomain-mcp-design.md`

## 全部任務都要遵守

- 不用第三方的 Go 套件。
- 不碰使用者正在用的那一套，也不改使用者的 Claude Code 設定。測試用的 Claude Code 要指定另外的設定資料夾。
- 使用者看得到的文字用繁體中文，寫短。功能的叫法照管理畫面：啟動、停止、重新啟動、切換、server log、連線記錄、主資料夾。
- `devdomain server` 指令和右下角小圖示的行為不變。
- repo 內容不寫公司名稱、內部網址、Windows 帳號。測試用的 token 和個資都是假的，看得出來是編的。

## 最容易出事的情況

每一條都要有測試，括號是負責的任務。

1. 兩個對話同時啟動同一份。預期只開一個，兩邊都拿到網址。（任務 5）
2. AI 給的資料夾是 worktree 裡的子資料夾，或是寫成 `/c/work/shop`。預期認得出是哪一份。（任務 4）
3. log 很長，或是一行有好幾萬字。預期不超過上限，留下最新的，中文字不會切壞。（任務 5）
4. `devdomain-host` 沒有在跑。預期說得出要請使用者做什麼，不是一串看不懂的錯誤。（任務 5）
5. AI 在等啟動的時候，使用者從畫面按了「停止」。預期馬上回答停掉了，不會一直等。（任務 5）
6. AI 工具中途斷線。預期 container 不再繼續問狀態。（任務 1、5）
7. log 是一整行 JSON，裡面有 token。預期遮掉 token，其他欄位看得到。（任務 2）

## 檔案配置

```
internal/mcp/mcp.go              新舊兩種協定：查版本、列功能、呼叫功能
internal/mcp/answer.go           怎麼回答：JSON 或邊等邊送的 SSE
internal/mask/mask.go            遮掉機敏資料。agent.go 裡遮指令密碼的規則也搬過來
internal/host/view/view.go       看懂 devdomain-host 的狀態、找專案、等啟動的結果
internal/host/view/list.go       devdomain server --json 的格式，AI 看到的也是這一份
internal/api/assistant.go        七個功能
internal/api/assistant_rules.md  給 AI 的規則
其他改到的：internal/host/{agent,command,control,launch,power,tray}.go、registry/jobs.go、
project/project.go、runner/runner.go、internal/api/{api,host}.go、internal/app/app.go、
internal/engine/engine.go、web/src/pages/help.tsx、compose.yaml、.env.example、README.md、
SECURITY.md、CHANGELOG.md、scripts/devdomain.ps1、devdomain.sh、test/e2e.mjs
刪掉：skills/devdomain/
```

---

### 任務 1：MCP 協定

**檔案：** `internal/mcp/mcp.go`、`answer.go`、`mcp_test.go`

**提供：**
- `type Server struct { Name, Title, Version, Instructions string; Tools []Tool }`，`ServeHTTP`
- `type Tool struct { Name, Title, Description string; Input map[string]any; ReadOnly, Repeatable, Risky, AlwaysAsk, Slow bool; Run func(context.Context, Call) (string, error) }`
- `type Call struct { Client string; Args json.RawMessage; Tell func(text string) }`：`Client` 是 AI 工具的名稱，`Tell` 回報進度

- [x] 測試 `TestModern`：`server/discover`、`tools/list`、`tools/call` 的回答照規格的例子。有 `resultType`、`serverInfo`，前兩個還有 `ttlMs` 是 300000、`cacheScope` 是 `private`
- [x] 測試 `TestLegacy`：`initialize` 要 `2025-11-25` 和 `2025-06-18` 都照樣回，要沒看過的版本回 `2025-11-25`。`notifications/initialized` 回 202。`ping`、`tools/list`、`tools/call` 可以用
- [x] 測試 `TestRefuses`，用表格列：GET 和 DELETE 是 405；標頭少了或對不上是 400 和 `-32020`；版本不支援是 400 和 `-32022`，附上三個版本；少了 `clientCapabilities` 是 400 和 `-32602`；沒有的方法在新協定是 404、舊協定是 200，都是 `-32601`；沒有的功能是 `-32602`；看不懂的 JSON 是 `-32700`；一次送好幾個是 `-32600`；太大是 413
- [x] 測試 `TestSlowTool`：回 `text/event-stream`；有 `progressToken` 就送 `notifications/progress`，數字一直增加；沒有就送註解；最後一則是結果。對方斷線時 `ctx` 要結束
- [x] 測試 `TestToolHints`：`AlwaysAsk` 變成 `anthropic/requiresUserInteraction`，其他三個變成 `readOnlyHint`、`idempotentHint`、`destructiveHint`
- [x] 測試 `TestClientName`：新協定看 `clientInfo`，舊協定看 `User-Agent`，都沒有是「AI 工具」。控制字元和太長的要整理過
- [x] 實作
- [x] 用臨時的小程式開一個假功能，兩個版本的 Claude Code 各連一次（`CLAUDE_CONFIG_DIR` 指到暫存資料夾，執行 `claude mcp add` 和 `claude mcp list`）。預期都寫 Connected。連不上就停下來改做法
- [x] commit

### 任務 2：遮掉機敏資料

**檔案：** `internal/mask/mask.go`、`mask_test.go`、`internal/host/agent.go`

**提供：**
- `func Text(s string) string`：log 和網址用
- `func Command(s string) string`：從 `agent.go` 的 `secrets` 搬過來，行為不變

- [x] 測試 `TestText` 列出要遮的：`Authorization: Basic …`、`Cookie: a=…; b=…`、`Bearer …`、JWT、私鑰、`sk-`、`ghp_`、`glpat-`、`AKIA`、`Password=…;` 連線字串、`postgres://帳號:密碼@主機`、JSON 裡的 `"accessToken":"…"`、`?code=…&state=1`、email、`0912-345-678`、`+886 912 345 678`、檢查碼正確的身分證字號、檢查碼正確的信用卡號
- [x] 同一個測試列出不能遮的：`Unexpected token: }`、`token expired`、`apiKey: undefined`、`max_tokens: 4096`、`vite@7.0.1`、`icon@2x.png`、`git@github.com:a/b`、13 位數的時間、`https://shop.localhost/cart?page=2`、`tokenType: Bearer`、Next.js 和 ASP.NET Core 平常會印的幾行
- [x] 一整行 JSON 只遮掉該遮的欄位，還是看得懂的 JSON
- [x] 實作，`shown` 改用 `mask.Command`，原本的測試照過
- [x] commit

### 任務 3：搬出共用的程式

**檔案：** `internal/host/view/view.go`、`list.go`、`list_test.go`、`internal/host/{command,control,launch,power,tray}.go`

**提供：**（都從 `internal/host` 搬出來，行為不變）
- `type State`，方法 `URL(domain)`、`Address(p, copy, server)`、`Find(name) (registry.ProjectState, error)`
- `Folder(p, name)`、`Running(p, name)`、`Only(p, name)`、`ServerOf(p, path)`、`StateOf(p, copy, path)`、`Headline(p, failure)`、`Join(list, text)`
- `Follow(look, project, copy, servers, each)`：等到每個 server 都有結果
- `type Started struct { State; Started, Also, Skipped []string }`：啟動的回答
- `func List(s State) []Project`：`server --json` 的格式

- [x] 搬過去，`internal/host` 的測試全部照過，不改測試
- [x] 測試 `TestListJSON` 多看四樣：`startable`（可以啟動的每一份）、`failures`（原因和最後幾行）、`paused`、server 的 `ours`（從 DevDomain 啟動的）
- [x] 實作，README 的說明一起改
- [x] commit

### 任務 4：認資料夾、記下是誰啟動的

**檔案：** `internal/host/registry/jobs.go`、`jobs_test.go`、`internal/host/project/project.go`、`project_test.go`、`internal/host/{control,launch}.go`、`launch_test.go`、`internal/host/runner/runner.go`、`runner_test.go`

**提供：**
- `POST /.devdomain/host/locate`，內容 `{folder}`，回答 `{project, copy}`。認不出來回 409 和原因
- `start`、`restart`、`stop` 多收 `by`

- [x] 測試 `TestFind`（`registry`）：主資料夾、worktree、worktree 裡很深的子資料夾都認得。不在清單上的專案、不在 git 裡的資料夾、不是完整路徑的，各有自己的說明
- [x] 測試 `TestLocate`（`project`）多一列：Windows 上 `/c/…` 的寫法也認得
- [x] 測試 `TestBy`（`host`）：帶 `by` 啟動，log 第一行有「（claude-code 啟動的）」。帶 `by` 停止，最後一行是「claude-code 停掉了」。沒帶的跟原本一樣
- [x] 實作
- [x] commit

### 任務 5：七個功能

**檔案：** `internal/api/assistant.go`、`assistant_rules.md`、`assistant_test.go`、`internal/api/api.go`、`internal/api/host.go`、`internal/engine/engine.go`、`internal/app/app.go`、`app_test.go`

**提供：**
- `/mcp`，跟管理畫面用同一段來源檢查
- `engine.Options` 多 `MCPWait time.Duration`、`MCPMaxText int`，讀 `DEVDOMAIN_MCP_WAIT`（預設 `90s`）和 `DEVDOMAIN_MCP_MAX_TEXT`（預設 `20000`）

測試接假的 `devdomain-host`，照順序給不同的狀態：

- [x] `TestAssistantList`：全部、只看一個資料夾、暫停中、啟動失敗的 log 有遮
- [x] `TestAssistantStart`：等到好了才回答，兩種網址都有；一起啟動的專案有寫出來；已經在跑的不會再送啟動；正在啟動的接著等；中途被停掉馬上回答；失敗時有原因和最後幾行；超過時間回答「還在啟動」
- [x] `TestAssistantStop`：只停從 DevDomain 啟動的；同一份有別的地方開的要說明是哪一個；全部都是別的地方開的回答做不到，而且沒有送出停止
- [x] `TestAssistantSwitch`、`TestAssistantRestart`
- [x] `TestAssistantLog`：行數、`search`、遮罩、上限、中文不會切壞、沒有 log 的說明
- [x] `TestAssistantRequests`：照專案、照網域、只看錯誤、遮掉網址裡的 token。`devdomain-host` 沒開時照樣看得到
- [x] `TestAssistantRefuses`：沒寫專案、找不到專案、沒有的參數、`devdomain-host` 沒開、別的網站送來的請求
- [x] `TestAssistantRules`：規則不超過 800 字，七個功能的名稱都存在
- [x] `TestOptionsFromEnv`（`app`）：兩個參數的預設值、改過的值、寫錯時的說明
- [x] 實作
- [x] commit

### 任務 6：「說明」頁和文件

**檔案：** `web/src/pages/help.tsx`、`web/src/lib/connect.ts`、`connect.test.ts`、樣式、`README.md`、`SECURITY.md`、`CHANGELOG.md`、`.env.example`、`compose.yaml`、`scripts/devdomain.ps1`、`devdomain.sh`、`CONTRIBUTING.md`、`skills/devdomain/`

- [x] 測試 `connect.test.ts`：三種工具的指令和 VS Code 的連結，換過 port 時網址跟著變
- [x] 「怎麼用」下面加「接到 AI 工具」，複製按鈕用現有的 `Copyable`
- [x] 刪掉 `skills/devdomain`，提到的地方一起改〔Claude 定・使用者看過 12/27〕
- [x] `uninstall` 最後提醒要到 AI 工具移除 `devdomain`，兩份腳本都要改
- [x] 版本號改成 0.6.0，`node tools/check.mjs` 要過
- [x] 用瀏覽器看「說明」頁：深色、淺色、手機寬度
- [x] commit

### 任務 7：整體測試

**檔案：** `test/e2e.mjs`

- [x] 加一段「AI 工具」：用資料夾啟動 worktree、打開拿到的網址、看 log 而且假的 token 有遮、看連線記錄、別的地方開的停不掉、停掉自己啟動的、切換。新舊協定各跑一次
- [x] Windows 和 Linux 各跑一次全部的整體測試
- [x] MCP Inspector 在 container 裡跑，新舊協定各列一次功能、呼叫一次
- [x] 真的 Claude Code：兩個版本都連得上。切換時會先問，使用者 12/27 試過。啟動和看 log 還沒有用真的 Claude 試，列在設計文件的「還沒實際驗證」
- [x] 全部單元測試、race detector、govulncheck
- [x] 重新看一次整個分支的改動，修掉找到的問題
- [x] commit
