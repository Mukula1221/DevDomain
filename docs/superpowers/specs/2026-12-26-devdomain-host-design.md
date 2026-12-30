# DevDomain 第二階段設計：自動接上開發 server

> 畫面的部分在 0.8.0 重新設計過，現在的樣子看 [0.8.0 的設計](2026-12-28-devdomain-0.8.0-design.md)。這份文件裡的規則和運作方式還是一樣，改掉的列在那一份的「改掉以前的哪些決定」。

第一版的 DevDomain 要自己填「哪個網域，轉到哪個 port」。第二階段改成自動：照平常的方式把開發 server 開起來，「網域」頁就會多出這個專案，`https://專案名稱.localhost` 幾秒內就打得開。之後也能直接在 DevDomain 啟動、停止、看 log。

例子：`shop` 專案的前端開在 `localhost:3000`、後端開在 `localhost:5000`。打開 `https://shop.localhost` 就是前端，打開 `https://api.shop.localhost` 就是後端，不用填任何設定。

核心的想法是**固定的網址不變，換的是背後的 server**。做新功能時開了另一個 worktree（同一個專案的另一份資料夾，用來同時做兩個分支），只要在畫面上切換，網址和專案的設定檔都不用改。

## Claude 自己補的決定

這一段集中列出不是使用者講的決定，還有沒實際驗證過的推測。要改哪一條，直接講編號。

| 編號 | 決定 | 理由 |
|---|---|---|
| D1 | 自動轉址預設關閉，每個專案各自打開。〔Claude 定・使用者看過 12/26〕 | 憑證還沒信任、登入服務還沒登記新網址時就打開，原本正常的 `http://localhost:3000` 會壞掉。 |
| D2 | 分支的 server 開起來時，不會自動變成「目前使用」。〔Claude 定・使用者看過 12/26〕 | 別人在測分支時，不會影響正在用的畫面。 |
| D3 | 分兩階段做，每階段做完先試用。〔Claude 定・使用者看過 12/26〕 | 自動接上可以單獨使用，不用等啟動功能做完。 |
| D4 | 網域名稱取自專案資料夾的名稱，可以改。〔Claude 定・使用者看過 12/26〕 | 不用設定就有看得懂的名稱。 |
| D5 | 分支的網址是 `shop-fix-cart.localhost`，後半段是 worktree 的資料夾名稱。〔Claude 定・使用者看過 12/26〕 | Next.js 的開發 server 只放行一層的 `.localhost`。分支名稱常有斜線和中文，不能放進網址。 |
| D6 | 同一個專案的其他 server，網址是 `api.shop.localhost`。〔Claude 定・使用者看過 12/26〕 | 瀏覽器會當成同一個網站，登入用的 cookie 才帶得過去。 |
| D7 | 目前使用的那一份沒有開某個 server 時，改用主資料夾的。〔Claude 定・使用者看過 12/26〕 | 分支只改前端時，不用把後端也多開一份。 |
| D8 | 專案的設定存在 DevDomain 資料夾裡的 `host`，不在「匯出設定」和「變更紀錄」裡。〔Claude 定・使用者看過 12/26〕 | 裡面記的是這台電腦的資料夾路徑，搬到別台電腦沒有用。 |
| D9 | 從 https 網域打開的頁面，會多載入一小段 DevDomain 的程式，把打到 `localhost:5000` 的請求改送到 `api.shop.localhost`。〔Claude 定・使用者看過 12/26〕 | 後端由 Visual Studio 直接開時，請求不會經過 DevDomain，沒辦法處理 CORS。 |
| D10 | CORS 只對這台電腦上的網址自動放行。〔Claude 定・使用者看過 12/26〕 | 全部放行的話，任何網站都能讀開發中的資料。 |
| D11 | 認不出專案的 server 收在畫面最下面，可以自己指定是哪個專案。server 停了就忘記。〔Claude 定・使用者看過 12/26〕 | 有些 server 查不到資料夾，見「已知限制」。 |
| D12 | 手動新增的網域跟專案同名時，手動的優先。〔Claude 定・使用者看過 12/26〕 | 使用者自己填的，比自動猜的準。 |
| D13 | 啟動指令先從專案檔案猜，可以改。〔Claude 定・使用者看過 12/26〕 | 大部分專案不用填。 |
| D14 | 停掉不是 DevDomain 啟動的 server 之前，會先問一次。〔Claude 定・使用者看過 12/26〕 | 停掉 Visual Studio 開的 server，偵錯會跟著結束。 |
| D15 | 管理畫面還是不用登入。〔Claude 定・使用者看過 12/26〕 | 只有這台電腦打得開。同一台電腦有別的使用者同時登入時才有風險，見「安全」。 |
| D16 | 跟 server 有關的指令都放在 `devdomain server` 底下。〔Claude 定・使用者看過 12/26〕 | 現有的 `start`、`pause` 是控制網域，混在一起會搞錯。 |
| D17 | 每個專案有跟現在一樣的開關。關掉之後不接手 port，網域顯示「暫停中」。〔Claude 定・使用者看過 12/26〕 | 自動接上如果影響到某個專案，可以只關掉那一個。 |
| D18 | 切換之後，已經打開的頁面要重新整理才會換過去。〔Claude 定・使用者看過 12/26〕 | 自動中斷頁面的連線，可能會讓開發 server 出錯。 |
| D19 | 選的分支停掉超過 30 秒，才換回主資料夾。秒數可以改。〔Claude 定・使用者看過 12/27〕 | 開發 server 常會重開，一停就切走會搞不清楚在看哪一份。 |
| D20 | 平常的 port 是猜的時候，之後看到常見的 port（3000、5173 這類）會改用常見的。使用者填過就不再改。〔Claude 定・使用者看過 12/27〕 | 第一次看到的可能是臨時開的 port。 |
| D21 | 目前使用的那一份不是開在平常的 port、使用者也沒選過時，不會自動佔住平常的 port。畫面給「接到平常的 3000」可以按。〔Claude 定・使用者看過 12/27〕 | 自動佔住的話，之後用 Visual Studio 開主資料夾的後端會失敗。 |
| D22 | 第一次看到的 server，不到 10 秒就停掉的不記住。秒數寫在 `projects.json`，可以改。〔Claude 定・使用者看過 12/27〕 | 跑測試時會短暫開很多 server，不然清單會被塞滿。 |
| D23 | 每個階段的版本號往上加，第一階段是 0.2.0，第二階段是 0.3.0。〔Claude 定・使用者看過 12/27〕 | `devdomain up` 看到新的版本號，才會自動重新建立 image。 |
| D24 | 「啟動」按一下就開主資料夾缺的 server。要開分支，或只開其中幾個，用「更多操作」的「選擇要啟動的」。〔Claude 定・使用者看過 12/27〕 | 最常做的事只按一下。後端已經用 Visual Studio 開著時，只會補開前端。 |
| D25 | 每個 server 可以設定「啟動專案時一起啟動」，預設打開。〔Claude 定・使用者看過 12/27〕 | 後端固定用 Visual Studio 開的專案，關掉一次就好。 |
| D26 | 從「網域」頁啟動分支，會切換過去，可以不勾。用指令啟動不會切換，要加 `--use`。〔Claude 定・使用者看過 12/27〕 | 在畫面上啟動通常是自己要看。指令常是別的工具在測分支時用的，不能影響正在用的畫面（D2）。 |
| D27 | 從 DevDomain 啟動的主資料夾，平常的 port 會自動接上。分支要切換過去才會。〔Claude 定〕 | 跟 D21 同一個理由，不然之後用 Visual Studio 開主資料夾的後端會失敗。 |
| D28 | 關掉 DevDomain 或更新版本時，從 DevDomain 啟動的 server 會一起停。〔Claude 定・使用者看過 12/27〕 | 這些 server 沒有視窗，留著會找不到地方關。 |
| D29 | 停掉從 DevDomain 啟動的 server 不用確認。〔Claude 定・使用者看過 12/29〕 | 再按一次「啟動」就回來了。 |
| D30 | 加上「重新啟動」。〔Claude 定〕 | 改了後端的程式要重開才會生效。 |
| D31 | log 放在「連線記錄」頁的第三個分類，不另外做一頁。〔Claude 定〕 | 搜尋、暫停更新的操作跟現有的一樣。 |
| D32 | 還沒安裝套件的分支不會硬開，直接說明要在哪個資料夾執行什麼。〔Claude 定〕 | 新的 worktree 沒有 `node_modules`，硬開只會看到一串錯誤。0.27.0 起可以選擇自動安裝，看[啟動的設計](2026-12-30-devdomain-start-design.md)。 |
| D33 | 在 Windows 上，啟動的 server 用跟檔案總管一樣的環境變數，不沿用執行 `devdomain up` 的終端機。〔Claude 定〕 | 從編輯器或 AI 工具的終端機執行時，會多帶幾十個變數進去，裡面可能有 token。新裝的工具也不用重跑 `up` 才找得到。〔查過〕 |
| D34 | 別台主機的憑證會檢查，可以關掉。〔Claude 定〕 | 跟手動新增的網域一樣。 |
| D35 | 「網域」頁開著的時候，專案的順序不變，重新打開才會把在跑的排前面。〔Claude 定〕 | 按下「啟動」列就跳到前面的話，滑鼠底下會變成別的專案，容易誤按。 |
| D36 | `launchSettings.json` 有好幾組時，平常的 port 用第一組的。〔Claude 定〕 | `dotnet run` 也是用第一組。 |
| D37 | 用 `devdomain run` 開的 server 馬上記住，不受 D22 限制。〔Claude 定〕 | 使用者自己打的指令，不是跑測試時臨時開的。 |
| D78 | 「從清單移除」專案之前先問一次，說明會刪掉什麼。〔Claude 定・使用者看過 12/27〕 | 改過的設定和 log 刪掉之後救不回來。 |
| D79 | 按了「啟動」換成「停止」之後，一秒內不能按。〔Claude 定・使用者看過 12/27〕反過來也一樣。〔Claude 定〕 | 兩個按鈕在同一個位置，連點兩下會啟動後馬上停掉。 |
| D82 | 平常的 port 和從 DevDomain 啟動的 server 不用等 3 秒，看到就問。〔Claude 定・使用者看過 12/27〕 | 存檔就自動重開的後端，每次都是新的程式。也要等的話，網域每次都會多斷幾秒。 |
| D83 | 等幾秒寫在 `projects.json` 的 `askAfter`，「設定」頁不顯示。〔Claude 定・使用者看過 12/27〕寫錯或超過 10 分鐘時換回 3 秒。〔Claude 定〕 | 很少人需要改。寫錯的值留著的話，「設定」頁會存不進去，又看不出原因。 |

還沒實際驗證的推測：

- macOS 能不能跟 Windows 一樣接手別人開的 port。〔沒查〕手邊沒有 Mac。
- Linux 上用 Podman 能不能自動接上專案。〔沒查〕Linux 是用 Docker 驗證的。
- 從 https 網域登入真的登入服務。〔沒查〕要先在登入服務登記網址。

## 範圍

- 要有啟動測試伺服器的功能，分成有介面的版本和 cmd 版。〔使用者定 12/16〕
- server 開在 `http://localhost:3000` 時，https 也要通，還能自訂轉到 `https://子網域.localhost`。重點是自動轉址。〔使用者定 12/26〕
- 設定不能跟著分支走。分支一兩天就結束，不能一直改設定。〔使用者定 12/26〕
- 專案的設定檔可以寫其他服務的位置，CORS 自動處理，也要考慮會檢查來源網址的登入服務。〔使用者定 12/26〕
- 在 Windows 上多跑一個程式 `devdomain-host`。〔使用者定 12/26〕

**第一階段**：自動接上、切換、自動轉址、CORS、停掉 server。

**第二階段**：從 DevDomain 啟動、看 log、改用別台主機、`devdomain run`。

這次不做：

- 一次啟動好幾個專案，和幫新的 worktree 複製 `.env`、安裝套件。都在 0.27.0 做，看[啟動的設計](2026-12-30-devdomain-start-design.md)。
- 繞過登入服務的來源檢查。〔Claude 定〕登記一次網址就能解決。
- 自動認出跑在 container 裡的 server。〔Claude 定〕用手動新增的網域就可以。
- 電腦開機時自動啟動。〔Claude 定〕跟第一版一樣，執行一次 `devdomain up`。

## 你會看到什麼

### 「網域」頁

- 上面是「自己新增的網域」，下面是「自動接上的專案」。
- 一個專案一行，用選單切換要用哪一份。〔使用者定 12/26〕從三版預覽裡選的。
- 每一行顯示：網域、目前使用哪一份、前端和後端各開在哪個 port。滑鼠移到那一份的名稱上，會看到分支名稱。
- 只有一份在跑時不顯示選單，直接寫名稱。
- 不是開在平常的 port 時，旁邊有「接到平常的 3000」可以按（D21）。
- 沒有在跑的專案排在後面，用灰色顯示，旁邊有「啟動」。專案資料夾不見時改顯示「找不到資料夾」和「移除」。
- 從 DevDomain 啟動的 server，旁邊有「停止」和「看 log」。啟動中、停止中都看得出來。
- 啟動失敗，或跑到一半自己停掉時，在那一列下面顯示最後幾行 log。再啟動一次或按關閉才會消失。旁邊有「再試一次」。
- 每個專案有開關和「更多操作」選單。選單裡有複製網址、看連線記錄、選擇要啟動的、重新啟動、改用別台主機、停掉 server、從清單移除。移除之前會先問（D78），之後又開了 server 會重新出現。
- 認不出專案的 server 收在最下面，展開後可以指定專案。

### 編輯專案

- 網域名稱。
- 自動轉址的開關：「打開 `http://localhost:3000` 時，自動轉到 https 網域」。
- 每個 server 的網域名稱、平常的 port、啟動指令、要不要一起啟動、別台主機的網址。啟動指令留空就用自動判斷的，欄位裡會用淺色字顯示。

### 其他頁面

- 「連線記錄」頁也會記錄自動的網域，網域選單會多出專案。第三個分類「server log」可以選哪一個 server、哪一次啟動。新的在最下面，跟終端機一樣。
- 「設定」頁多一區「自動接上」，可以改多久檢查一次、分支停掉多久後換回主資料夾、停止時等多久、log 保留幾次、每次最多多大。

### 指令

有介面的版本和 cmd 版都能用：

```
devdomain server                          列出專案、每一份的分支和 port
devdomain server use shop fix-cart        切換到 fix-cart，不寫分支就是主資料夾
devdomain server edit shop redirect=on    修改專案設定，不寫參數就列出目前的值
devdomain server stop shop fix-cart       停掉 server
devdomain server rm shop                  從清單移除沒有在跑的專案
devdomain server start shop fix-cart      啟動，等到打得開才結束。失敗會印出原因
devdomain server restart shop             重新啟動
devdomain server logs shop -f             看 log，加 -f 會持續顯示
devdomain run npm run dev                 在目前的終端機啟動，用空的 port，並接上專案
devdomain run --as shop npm start         不在專案資料夾裡時，指定是哪個專案
```

`start`、`stop`、`restart`、`logs` 加上 `--only api` 只處理其中一個 server。

## 規則

### 名詞

| 名詞 | 意思 |
|---|---|
| 專案 | 一個 git repo。DevDomain 會記住。 |
| server | 專案裡一個會開 port 的程式，例如前端或後端。DevDomain 會記住。 |
| 一份 | 專案的主資料夾，或其中一個 worktree。當場認出來，不會記住。 |
| 目前使用 | 固定的網址現在接到哪一份。 |
| 平常的 port | 專案設定檔裡寫的那個 port，例如前端的 3000。 |

### 怎麼認出 server

`devdomain-host` 預設每秒看一次這台電腦開了哪些 port。發現新的 port 時：

1. 查出是哪個程式開的，再查程式的工作資料夾。〔查過〕Windows 上用一般身分就查得到。
2. 查不到工作資料夾時，改從程式和上層程式的指令裡找路徑。
3. 從資料夾往上找 git repo，得到專案、worktree 和分支。
4. 從資料夾往上找最近的 `package.json` 或 `*.csproj`，當作是哪一個 server。
5. 跑測試時開起來的不往下做，除非已經在清單上，或是用 `devdomain run` 開的。怎麼分辨見 [0.7.0 的設計](2026-12-28-devdomain-0.7.0-design.md) D87 到 D89。
6. port 開超過 3 秒還在，才做下一步。〔使用者定 12/27〕有些程式只接一次連線，例如測試用的假主機，太早連會把那一次用掉。〔查過〕拿一套 .NET 測試量過，開的 36 個 port 有 35 個不到 0.7 秒就關，剩下那個一開始就有人連。平常的 port 和從 DevDomain 啟動的不用等（D82）。
7. 送一個版本號不存在的 HTTP 請求，確認對方是網站，再看是不是 https。server 在最外層就會拒絕，不會進到專案的程式。〔查過〕正常的請求會讓 Next.js 多編譯一次頁面。不是網站的 port（例如資料庫、偵錯用的 port）不列出來。一個程式開了好幾個 port 時，用 http 的那一個。

找不到 git repo，但是程式是 `node`、`dotnet`、`python` 這類開發工具時，列在「認不出專案的 server」。

### 名稱

- 專案名稱是主資料夾的名稱，換成小寫，不能用在網址的字改成 `-`。跟別的專案同名時，後面加上 `-2`。
- `package.json` 用到 Next.js、Vite 這類前端套件的是前端，其他都算後端。〔Claude 定〕只看檔案就分得出來，不用執行專案的程式。名單在 `internal/host/project/look.go`。
- 前端用專案的網域。專案裡沒有前端時，第一個看到的 server 用專案的網域。
- 其他 server 只有一個時叫 `api`。有好幾個時，取資料夾名稱裡彼此不同的那一段，例如 `Shop.Control.Api` 和 `Shop.Runtime.Api` 分別叫 `control` 和 `runtime`。

| 網址 | 接到 |
|---|---|
| `https://shop.localhost` | 目前使用那一份的前端 |
| `https://api.shop.localhost` | 目前使用那一份的後端 |
| `https://shop-fix-cart.localhost` | `fix-cart` 這個 worktree 的前端 |
| `https://api.shop-fix-cart.localhost` | `fix-cart` 這個 worktree 的後端 |
| `https://shop-main.localhost` | 主資料夾的前端，不管目前使用哪一份 |

分支沒有開後端時，`https://api.shop-fix-cart.localhost` 也會接到主資料夾的後端。

### 目前使用哪一份

1. 使用者選過，而且那一份還有 server 在跑，就用那一份。
2. 沒選過時，用主資料夾。主資料夾沒在跑，就用最早開起來的那一份。
3. 選的那一份全部停掉超過 30 秒，回到第 2 點。30 秒內重開會自動接回去。停掉的期間先用主資料夾。
4. 同一份資料夾把同一個 server 開了兩次時，用開在平常 port 的那一個。都不是的話，用最早開的。

選擇只記在記憶體裡，不寫進檔案。

### 平常的 port

第一次看到 server 時決定，之後可以改：

1. 專案檔案裡有寫就用寫的，例如 `launchSettings.json` 第一組的 `applicationUrl`、指令裡的 `-p 3001`。
2. 沒寫的話，用第一次在主資料夾看到的 port。之後在主資料夾看到常見的 port，會改用常見的（D20）。用 `devdomain run` 開的是臨時的 port，這時改用那種工具預設的，例如 Next.js 是 3000。

使用者選了某一份，而那一份不是開在平常的 port 時，`devdomain-host` 會去開平常的 port，把連線轉過去。專案的設定檔就能一直寫平常的 port。

沒有選過時，不會去開沒人用的平常 port。不然之後用 Visual Studio 開主資料夾的後端，會因為 port 被佔住而失敗。例外是從 DevDomain 啟動的主資料夾（D27）。

| 狀況 | 做法 |
|---|---|
| 平常的 port 沒人用 | `devdomain-host` 開 `127.0.0.1` 和 `::1`，轉給目前使用的那一份。 |
| 被 server 用掉，而且 server 開在所有位址（`0.0.0.0` 或 `::`） | 一樣開 `127.0.0.1` 和 `::1` 接手。要連原本的 server 時，改走 `127.0.0.2`。〔查過〕Windows 可以，Linux 不行。 |
| 被 server 用掉，而且 server 只開在 `127.0.0.1` | 接不了手。要切到別份時，畫面會說明是誰佔住，要先停掉。〔查過〕 |

server 一結束，`devdomain-host` 馬上放掉那個 port，不會擋到下一次啟動。沒有任何一份在跑時，不佔用 port。

### 自動轉址

`devdomain-host` 接手平常的 port 之後：

- **https**：看連線的第一個 byte 分辨。是 https 就原封不動交給 Caddy，所以 `https://localhost:3000` 也會通。〔查過〕
- **用瀏覽器打開網頁**，而且自動轉址有開：轉到 `https://shop.localhost`，後面的路徑和參數都保留。瀏覽器會用 `Sec-Fetch-Mode: navigate` 標明是打開網頁。〔查過〕
- **其他請求**：直接轉送，例如頁面呼叫 API 或熱更新。

轉址用 307，並且不讓瀏覽器記住，關掉開關後馬上恢復。

### 頁面打到其他 server 的請求

從 https 網域打開頁面時，`devdomain-host` 會在 `<head>` 最前面加上一支程式（D9）。會處理 `fetch`、`XMLHttpRequest`、`WebSocket`、`EventSource` 和 `sendBeacon`。這支程式知道每個 port 對應哪個網域，包含平常的 port 和實際的 port：

- 在 `https://shop.localhost` 的頁面，`http://localhost:5000` 改送到 `https://api.shop.localhost`。
- 在 `https://shop-fix-cart.localhost` 的頁面，`http://localhost:5000` 改送到 `https://api.shop-fix-cart.localhost`。兩個分支並排打開時，各自連到自己的後端。
- 其他專案也一樣，`http://localhost:5200` 改送到 `https://search.localhost`。

從平常的 `http://localhost:3000` 打開時，不加這支程式。

### CORS

請求的來源是這台電腦上的網址（`localhost`、`127.0.0.1`、`*.localhost`），而且跟目標不同時：

- 瀏覽器的事前詢問（`OPTIONS`）由 `devdomain-host` 直接同意。
- 正式的請求會把來源換成那個頁面平常的網址，例如 `https://shop.localhost` 換成 `http://localhost:3000`。後端只認得平常的網址也沒關係。〔查過〕
- 回應的 CORS 標頭換回真正的來源。

來源是外部網站時，原封不動轉給後端，由後端自己決定。

正式環境的 CORS 還是要由專案自己設定。

### 會檢查來源網址的登入服務

這類服務通常要先登記網址，而且要完全相同才放行。

- 用平常的 `http://localhost:3000` 登入：不用改任何設定。切換到別的分支也一樣，因為網址沒變。
- 用 `https://shop.localhost` 登入：在登入服務登記一次。網址不跟著分支變，所以只要一次。
- 用 `https://shop-fix-cart.localhost` 登入：沒登記就不能用。先把那一份切成目前使用，再從上面兩個網址登入。

### 從 DevDomain 啟動

- 可以選主資料夾或任何一個 worktree。清單直接讀 git 記 worktree 的檔案，跟 `git worktree list` 的結果一樣。
- 已經在跑的 server 不會重複開。
- 給 server 的 port 是臨時的空 port，平常的 port 由 `devdomain-host` 拿著轉過去（D27）。這樣自動轉址和切換都不會受限。
- server 沒有用給的 port 也沒關係。開在哪裡是實際查到的，照樣接得上。
- 啟動指令從專案檔案猜：

| 專案 | 指令 | port 怎麼給 |
|---|---|---|
| 有 `package.json` | 依最近的 lockfile 選 `npm`、`pnpm` 或 `yarn`，跑 `dev`，沒有就跑 `start`、`serve` | Next.js、Vite、Angular 這類認得的工具，在指令後面加 `--port`。其他用環境變數 `PORT` |
| ASP.NET Core | `dotnet run` | 環境變數 `ASPNETCORE_URLS`。其他環境變數照 `launchSettings.json` 裡平常的 port 那一組 |
| 其他 | 要自己填，用 `{port}` 代表 port | |

- 自己填的指令也會自動帶入 port。寫了 `{port}` 就只換那個地方。
- 啟動時不會自動打開瀏覽器。前端工具平常會自己開，但是開的是臨時的 port。
- 停止時送出跟按 Ctrl+C 一樣的通知，等 10 秒還沒結束才強制關掉，連同底下的程式一起關。〔查過〕`npm`、`node`、`dotnet run` 都收得到。
- 啟動不到 2 秒就停止時直接關掉，不送通知。〔Claude 定〕server 還沒有東西要收尾。Windows 送 Ctrl+C 給剛開起來的程式，可能會不見或卡住好幾秒。〔查過〕
- log 每個 server 保留最近 5 次，每次最多 5 MB，超過就丟掉前面的。
- 不是 DevDomain 啟動的 server 看不到 log，畫面會說明。

### 在自己的終端機啟動

`devdomain run <指令>` 會找一個空的 port 給 server，其他跟直接執行指令一樣：看得到輸出，按 Ctrl+C 會停。在專案資料夾裡執行時，自動接上那個專案的那一份。

`--as` 用在認不出專案的時候，例如同一個專案另外 clone 了一份。

### 改用別台主機

在「編輯」填網址，例如搜尋服務測試環境的網址，再打開「改用別台主機」：

- 平常的 port 和專案的網域都轉到那台主機。別的專案設定檔裡的 `localhost:5200` 不用改。
- CORS 的處理跟本機的 server 一樣。
- 打開時，本機不能再用同一個 port 開 server。
- 網址後面可以有路徑，例如 `https://test.example.com/search`。

## 整體結構

```
瀏覽器 ─ https://shop.localhost ─▶ Caddy（container）─▶ devdomain-host:8901 ─▶ server
瀏覽器 ─ http://localhost:3000 ──▶ devdomain-host:3000 ─────────────────────▶ server
瀏覽器 ─ http://localhost:8900 ──▶ 管理程式（container）─ 帶 token ─▶ devdomain-host:8901
指令   ─ devdomain server ───────▶ devdomain-host:8901
```

- `devdomain-host` 用 Go 寫，不用第三方套件，程式放在同一個 repo。〔Claude 定〕
- 建立 image 時順便編出這台電腦用的執行檔。`devdomain up` 的順序：
  1. 第一次先產生 token，存在 `host/token`，再啟動 container 並把 token 帶進去。
  2. 比對執行檔跟 container 裡的一不一樣。不一樣就停掉舊的，從 container 複製新的。
  3. 把 `devdomain-host` 放到背景跑，帶入 https 的 port 和 token。
- `devdomain down` 會停掉 `devdomain-host` 和 container。
- Docker 直接裝在 Linux 上時，container 連不到這台電腦的 `127.0.0.1`。`devdomain up` 會讓 `devdomain-host` 多開在 Docker 橋接網路的位址，container 才連得到。〔查過〕
- 沒有用 `devdomain up`，直接用 `docker compose up` 啟動時，沒有自動接上的功能，其他照第一版運作。
- 專案的設定、目前使用哪一份、正在跑的 server，都由 `devdomain-host` 管理。container 裡的管理程式只負責轉達，cmd 版沒有管理程式也能用。
- 自動的網域在 Caddy 裡只有一條固定的規則，專案增加或減少都不用重新載入設定。〔查過〕第一次連新網域約 30 到 50 ms。

### 啟動的 server 由誰看著

```
devdomain-host ─ devdomain-host hold ─ npm run dev ─ node
                 （每個 server 一個）
```

- 每個 server 外面包一層 `devdomain-host hold`。Windows 上只有跟 server 在同一個主控台的程式，才送得出 Ctrl+C，所以需要這一層。〔查過〕
- `devdomain-host` 不管是正常關閉、當掉還是被強制結束，`hold` 都會發現，並且把 server 收掉。不會留下找不到的背景程式。

### Caddy 要加的設定

〔查過〕下面的組合跟手動新增的網域可以並存：

- 沒有對到手動網域的 https 請求，全部轉給 `devdomain-host`。http 的請求轉到 https。
- `devdomain-host` 要顯示提示頁時，回一個標頭，由 Caddy 換成 image 裡的提示頁。提示頁的樣子才會一致。
- 憑證在第一次連線時才簽。只簽 `localhost`、`*.localhost`、`*.*.localhost`，由 container 內部的一個小網站把關，不對外開。
- 不能把網域寫成 `*.localhost`。Caddy 會以為手動新增的 `shop.localhost` 已經有憑證，結果連不上。
- 「全部暫停」時，自動的網域也顯示「暫停中」。

### 程式放在哪裡

```
cmd/devdomain-host/        程式進入點
internal/host/scan/        查 port 是哪個程式開的，每個作業系統一份
internal/host/project/     從資料夾找出專案、worktree、分支，決定名稱和平常的 port
internal/host/registry/    記住專案設定，決定目前使用哪一份
internal/host/gate/        接手 port、分辨 http 和 https、轉址、CORS、轉送
internal/host/runner/      啟動、停止、log
internal/host/command/     devdomain server 和 devdomain run
internal/host/control/     怎麼跟 devdomain-host 說話，管理程式和指令共用
internal/host/             定時檢查、給管理程式和指令用的 API
```

container 這邊要改的：

- `internal/caddyfile`：加上固定的規則。
- `internal/api`：把專案的操作轉達給 `devdomain-host`。
- `web/src`：管理畫面。
- `scripts/devdomain.ps1`、`devdomain.sh`：啟動、停止、更新 `devdomain-host`。
- `Dockerfile`、`compose.yaml`、`.env.example`、`README.md`。

### 資料放在哪裡

全部在 DevDomain 資料夾的 `host` 裡，不進 git：

| 檔案 | 內容 |
|---|---|
| `devdomain-host.exe` | 執行檔，macOS 和 Linux 沒有 `.exe` |
| `projects.json` | 專案的設定 |
| `token` | 管理程式和指令要帶的密碼，自動產生 |
| `running.json` | `devdomain-host` 現在開在哪個 port，停掉就會刪掉 |
| `devdomain-host.log` | `devdomain-host` 自己的記錄，查問題用 |
| `logs/` | 從 DevDomain 啟動的 server 印出來的內容，每個專案一個資料夾。從清單移除專案時一起刪掉 |

## 出錯的時候

| 狀況 | 使用者看到什麼 |
|---|---|
| `devdomain-host` 沒有在跑 | 「網域」頁上方提醒執行 `devdomain up`。手動新增的網域照常運作。 |
| 打開專案的網域，但是沒有 server 在跑 | 提示頁，開好之後會自己重新整理。 |
| 打開不存在的 `.localhost` 網域 | 提示頁，列出目前有哪些網域。 |
| 切換時，平常的 port 被佔住 | 那一列顯示是誰佔住，還有「停掉」的按鈕。 |
| `devdomain-host` 和 container 版本不同 | `devdomain up` 會自動換成同一版。 |
| 啟動後 server 馬上結束 | 顯示失敗，並附上最後幾行 log。 |
| 還在啟動時打開網域 | 提示頁寫「正在啟動」，好了會自己重新整理。 |
| 不知道怎麼啟動 | 說明是哪個 server，請使用者在「編輯」填啟動指令。 |
| 別台主機連不到 | 提示頁寫出是哪一台、原因是什麼。 |

## 安全

- `devdomain-host` 只開在 `127.0.0.1` 和 `::1`，別台電腦連不進來，Windows 也不會跳防火牆詢問。Linux 上還會開在 Docker 的橋接網路，這台電腦的其他 container 也連得到開發中的網站，但是沒有 token 就不能操作。
- 切換、停止、啟動、改設定都要帶 token。瀏覽器只跟管理程式說話，拿不到 token。
- 管理畫面沿用第一版的檢查，別的網站送來的請求會被擋掉。
- 只能啟動專案設定裡存好的指令。
- 啟動的程式跟使用者自己開的權限一樣。用系統管理員身分執行 `devdomain up` 時，終端機和「網域」頁都會提醒。
- 同一台電腦有別的使用者同時登入時，對方也打得開管理畫面，等於能用你的身分啟動程式。多人共用的電腦不適合使用。

## 已知限制

- server 用系統管理員身分開、`devdomain-host` 用一般身分跑時，查不到工作資料夾。指令裡沒有路徑的話，會列在「認不出專案的 server」。〔查過〕Windows 不讓一般程式讀管理員程式的資料。
- 把編譯結果複製到專案外面再開的 server，認不出專案。〔查過〕
- 只接一次連線的程式，開超過 3 秒還在等第一個連線，或是剛好開在專案平常的 port，還是會先被連走。例如 Google 的 Python 登入套件，人在瀏覽器登入通常超過 3 秒。〔查過〕看過套件的原始碼，沒有實際登入過。可以把 `askAfter` 調大。
- 後端只開在 `127.0.0.1` 時，要先停掉才能切到別份的後端。〔查過〕
- 在 Linux 上，不能接手別人開在所有位址的 port。`https://shop.localhost` 照常可用，但是 `https://localhost:3000` 和自動轉址，只有 DevDomain 啟動的 server 才有。〔查過〕
- 強制結束 `devdomain-host` 時，開發 server 會收到斷線錯誤。沒有處理這種錯誤的 server 會跟著結束。〔查過〕正常關閉會先把連線收乾淨。
- 用 port 找程式來關的時候，會同時找到真正的 server 和 `devdomain-host`。
- Node 程式認不得 `shop.localhost`，專案的設定檔要寫 `localhost:5000`。〔查過〕
- 頁面如果用安全標頭（CSP）限制只能載入特定來源的程式，D9 的程式會被擋掉，要改用平常的網址打開。
- 在 Web Worker 裡發出的請求不會改送，要改用平常的網址打開。
- 「自訂 Caddyfile」裡已經有接收全部網域的 `https://` 或 `http://` 時，會跟自動接上衝突，Caddy 起不來。〔查過〕
- 從 DevDomain 啟動之後，同一份不能再用 Visual Studio 開，要先停掉。平常的 port 已經被拿著了。
- 指令裡把 port 寫死成環境變數時（例如 `set PORT=3000&& ...`），會照指令寫的開。這時不能同時開兩份。
- 啟動時需要在終端機回答問題的指令，要用 `devdomain run`。
- 停止時只管跟 server 在同一個主控台的程式。`dotnet` 編譯時留下的共用背景程式不會關，別的編譯可能正在用。〔查過〕
- 在 macOS 和 Linux 上，安裝新的開發工具之後要重新執行 `devdomain up`，從 DevDomain 啟動的 server 才找得到。
- 別台主機的登入 cookie 指定了自己的網域時，瀏覽器不會收。要登入的服務不適合用「改用別台主機」。〔沒查〕

## 怎麼測

- **單元測試**：名稱、git 資料夾、目前使用哪一份、平常的 port、轉址、CORS、改送請求、猜啟動指令、帶入 port、log 的清理和大小上限。跟第一版一樣在 container 裡跑。
- **Windows 專用的部分**：在 container 裡編出測試執行檔，拿到 Windows 上跑。
- **整體測試**：在 `test/e2e.mjs` 加上這些流程，用獨立的資料夾和 port，不動到正在用的那一套：
  1. 建立有 worktree 的 git 專案，開兩份 server，網域自動出現。
  2. 切換、停掉、回到主資料夾，網址都不變。
  3. `http://localhost:port` 自動轉址，同一個 port 也能用 https。
  4. 後端只認平常的網址時，從 https 網域呼叫會成功。
  5. 停掉 container 和 `devdomain-host` 時，開發 server 不會收到錯誤。
  6. 從網頁和指令啟動、看 log、停止，底下的程式都有關掉。
  7. 啟動失敗時看得到原因。強制結束 `devdomain-host` 時，從它啟動的 server 會跟著收掉。
  8. 改用別台主機、`devdomain run`。
- **畫面**：實際用瀏覽器操作一遍，包含深色、淺色和手機寬度。
- **Linux**：`node test/linux.mjs` 會開一台獨立的 Linux，在裡面裝 Docker，用 `devdomain.sh` 啟動，再跑一次整體測試。

## 參考的工具

- [Portless](https://github.com/vercel-labs/portless)：分支名稱變成網址的一部分。
- [multi-dev-proxy](https://github.com/drgould/multi-dev-proxy)：port 固定，切換後面的 server，登入服務只要登記一次。
- [Aspire 的隔離模式](https://devblogs.microsoft.com/aspire/aspire-isolated-mode-parallel-development/)：同一個專案開好幾份時，每一份用不同的 port。啟動、停止和 log 的操作參考 Aspire 和 Docker Desktop 的清單。
