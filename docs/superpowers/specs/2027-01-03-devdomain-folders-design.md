# DevDomain：前端和後端分成兩個資料夾

打開 repo 就看得出哪邊是前端、哪邊是後端。後端（Go）放 `backend/`，前端（React）放 `frontend/`。算在 0.29.0。

只搬程式的位置。畫面、指令、設定檔和 image 的用法都不變。

## 做完之後會看到什麼

- 最外層只有 `backend/` 和 `frontend/` 放程式，其他是說明、腳本、測試和啟動用的檔案。〔使用者定 01/03〕原話是「分成前後端」。
- 版本是 0.29.0。〔使用者定 01/03〕
- `devdomain up`、安裝、更新和管理畫面都跟 0.28.4 一樣。〔Claude 定〕使用者講的是資料夾，沒有要改功能。

## Claude 自己補的決定

| 編號 | 決定 | 理由 |
|---|---|---|
| D970 | 翻譯檔照使用的人分開。管理畫面的放 `frontend/lang/`，錯誤訊息、通知和指令的放 `backend/lang/`。〔Claude 定〕 | 管理畫面的翻譯只有 React 在讀，其他的只有 Go 在讀。 |
| D971 | 有哪些語言的清單 `languages.json` 只留一份，放在 `backend/lang/`，前端編譯時也讀那一份。〔Claude 定〕 | 前後端都要用。〔查過〕Go 只能把 `go.mod` 底下的檔案包進執行檔，所以放後端。放兩份的話，加語言時容易漏改。這是前端唯一讀到後端資料夾的地方。 |
| D972 | 網域打不開時的提示頁 `pages/` 放 `backend/pages/`。〔Claude 定〕 | 提示頁是 Caddy 送出去的，沒有用到 React。 |
| D973 | 編好的網頁照舊包進執行檔，改放 `backend/internal/webui/`。〔Claude 定〕 | 使用者只要跑一個程式。Traefik、Argo CD、Coder 也是這樣。 |
| D974 | `Dockerfile`、`compose.yaml`、`devdomain.cmd`、`devdomain.sh`、`scripts/`、`test/`、`tools/`、`docs/`、`sites/` 留在最外層。〔Claude 定〕 | 使用者直接執行，或是前後端都用得到。 |
| D975 | `go.mod` 跟著搬進 `backend/`，裡面的名稱 `devdomain` 不變。〔Claude 定〕 | Go 從 `go.mod` 的位置開始算路徑，一千多行引用就不用改。 |
| D976 | 打包工具把檔案清單先寫成檔案，再交給 git。〔Claude 定〕 | 〔查過〕原本整份清單寫在一行指令裡。路徑變長之後超過 Windows 的上限，在 Windows 上打包會失敗。 |
| D977 | 檢查工具有一類檔案一個都沒掃到時，算沒通過。〔Claude 定〕 | 檢查工具用資料夾名稱決定要看哪些檔。以後再搬資料夾卻忘了改，會什麼都沒看就顯示通過。 |
| D978 | 以前的設計文件和版本紀錄裡寫的舊路徑不改。〔Claude 定〕 | 那些是當時的紀錄。 |

## 結構

```
DevDomain/
├─ backend/                 後端（Go）
│  ├─ go.mod
│  ├─ cmd/                  程式進入點
│  ├─ internal/             後端的程式
│  │  └─ webui/             把編好的網頁包進執行檔
│  ├─ lang/                 後端訊息的翻譯、語言清單
│  └─ pages/                「已暫停」「沒有回應」這類提示頁
├─ frontend/                前端（React）
│  ├─ src/
│  ├─ public/
│  └─ lang/                 管理畫面的翻譯
├─ docs/  scripts/  sites/  test/  tools/
└─ Dockerfile  compose.yaml  devdomain.cmd  devdomain.sh …
```

| 原本 | 搬到 |
|---|---|
| `go.mod`、`cmd/`、`internal/`、`pages/` | `backend/` 底下，名稱不變 |
| `lang/web/` | `frontend/lang/` |
| `lang/` 其他的 | `backend/lang/` |
| `web/embed.go`、`web/dist/` | `backend/internal/webui/` |
| `web/` 其他的 | `frontend/` |

建立 image 的順序不變：先編網頁，把結果放進 `backend/internal/webui/dist/`，再編 Go。

```
frontend/ ──npm run build──▶ frontend/dist/
                                  │ Dockerfile 複製
                                  ▼
                  backend/internal/webui/dist/ ──go build──▶ devdomain（一個執行檔）
```

## 比較過的做法

| 做法 | 差在哪 |
|---|---|
| **分成 `backend/` 和 `frontend/`**〔使用者定 01/03〕 | 從路徑就看得出改的是哪一邊。[Headlamp](https://github.com/kubernetes-sigs/headlamp) 和 [Mattermost](https://github.com/mattermost/mattermost) 是這樣分。 |
| 只把 `web/` 改名成 `frontend/` | 改得少，但是後端還是散在最外層。[SigNoz](https://github.com/SigNoz/signoz)、[Traefik](https://github.com/traefik/traefik)、[Coder](https://github.com/coder/coder) 是這一種，也是最多人用的。 |
| 維持原狀 | 不用改，但是看起來像 Go 包著 React。 |

`backend/` 裡面照 [Go 官方建議的結構](https://go.dev/doc/modules/layout)：執行檔的進入點放 `cmd/`，其他放 `internal/`。

## 對已經安裝的人

- 更新時，舊位置的檔案會刪掉。〔查過〕用 0.28.4 的更新程式實際換過一次，換完跟新版的檔案一模一樣，也退得回去。這台 Windows 換檔案花 17 秒，退回花 4 秒。
- 更新後會留下空的 `cmd/`、`internal/`、`lang/`、`pages/`、`web/`。不清掉。〔使用者定 01/03〕空資料夾不影響使用。〔查過〕更新程式只刪檔案，不刪資料夾，而且跑的是使用者電腦上的舊版。要清的話，只能在 `devdomain up` 的腳本裡另外加一段，以後每次啟動都會檢查。
- 用安裝指令蓋過舊版的人，舊位置的檔案會整批留著。〔查過〕`scripts/install.ps1` 只會把新的檔案複製過去，以前就是這樣。建立 image 時只讀 `backend/` 和 `frontend/`，留著的舊檔案不會混進去。

## 怎麼確認沒有弄壞

- 搬之前和搬之後編出來的網頁，除了翻譯檔的路徑，其他要一模一樣。
- 檢查工具掃到的句數，搬之前和搬之後要一樣。
- 前端、後端、Windows 和 Linux 的測試都要過。
- 用 0.28.4 的更新程式，實際換成搬過的檔案，再退回去。

## 不做

- 不改畫面、功能和設定。
- 不拆成兩個 repo。〔使用者定 01/02〕
