# DevDomain

繁體中文 | [English](docs/README.en.md) | [日本語](docs/README.ja.md)

在自己的電腦上，用 `https://shop.localhost` 這種網址打開開發中的網站。

照平常的方式把伺服器開起來，DevDomain 會認出是哪個專案，`https://專案名稱.localhost` 幾秒內就打得開。認得之後，也可以直接在網頁上啟動、停止、看 log。用 git worktree 同時做好幾個分支時，每個分支都有自己的網址，平常的網址要接到哪一個，在畫面上按一下就好。路徑規則、標頭和密碼也是在網頁上設定。

https 和憑證由 container 裡的 [Caddy](https://caddyserver.com/)（一套會自動處理 https 的網頁伺服器）處理，不會裝到你的電腦上。

![左邊列出群組、專案和網域，右邊是選到的專案：每個分支在不在跑、哪些網址會打開它](docs/images/projects.webp)

## 能做什麼

| 想做的事 | 看哪裡 |
|---|---|
| 每個專案、每個分支都有固定的 https 網址，不用記 port | [自動偵測專案](#自動偵測專案) |
| 在網頁上啟動、停止伺服器，看 log | [從 DevDomain 啟動伺服器](#從-devdomain-啟動伺服器) |
| 常常一起開的專案，按一次照順序全部開好 | [一次啟動好幾個專案](#一次啟動好幾個專案) |
| 新的分支自動複製 `.env`、安裝套件 | [準備新的分支](#準備新的分支) |
| 啟動、停止 container，看 log 和用量，也能從 compose 檔建立 | [啟動和停止 container](#啟動和停止-container) |
| 看請求送了什麼、伺服器回了什麼，修改之後重新送出 | [看請求的完整內容](#看請求的完整內容) |
| 後端還沒好時先用假回應，或看網路很慢、斷線時的樣子 | [假回應、模擬網路和其他](#假回應模擬網路和其他) |
| 查哪個網址出錯、哪裡變慢，匯出成 Excel | [記錄](#記錄) |
| 收開發中的程式寄出的信，不會真的寄出去 | [信件](#信件) |
| 在手機上看開發中的網站 | [手機預覽](#手機預覽) |
| 把別台主機的資料庫接到這台電腦的 port | [Port 轉送](#port-轉送) |
| 比較改程式前後快了多少 | [壓力測試](#壓力測試) |
| 讓 AI 工具查專案、看 log、啟動伺服器 | [給 AI 工具用](#給-ai-工具用) |

## 需要什麼

Docker 或 Podman，其中一個就好，而且要能用 `compose`。Docker Desktop 和 Podman Desktop 都可以。

**執行 DevDomain 之前，Docker 或 Podman 要先開著。** 打開 Docker Desktop 就會啟動。Podman 在 Windows 和 macOS 上，打開 Podman Desktop 不一定會啟動，要另外執行：

```powershell
podman machine start
```

### 可以用在哪些環境

| 環境 | 說明 |
|---|---|
| Windows | 專案在 Windows 的磁碟機時用這個。[WSL 裡的 container](#wsl-裡的-container) 也看得到 |
| WSL | 專案在 WSL 裡時，在 WSL 的終端機安裝。瀏覽器照樣用 Windows 的 |
| Linux | Docker 和 Podman 都可以。Ubuntu、Debian、Fedora、Arch、openSUSE、Alpine 的憑證會自動加好 |
| macOS | 有自動測試，還沒有在真的 Mac 上完整用過 |

專案放在哪裡，DevDomain 就裝在哪裡。Windows 和 WSL 不要同時開，兩邊會搶同一個 port。

## 開始用

1. 打開終端機，執行一行指令。會下載大約 60 MB，裝好會自己打開管理畫面。

   **Windows**（PowerShell）：

   ```powershell
   irm https://github.com/Mukula1221/DevDomain/releases/latest/download/install.ps1 | iex
   ```

   Windows 會問要不要安裝憑證，按「是」，不需要系統管理員權限。

   **macOS、Linux 和 WSL**：

   ```sh
   curl -fsSL https://github.com/Mukula1221/DevDomain/releases/latest/download/install.sh | sh
   ```

2. 照平常的方式把專案的伺服器開起來，Visual Studio、`npm run dev` 都可以。專案會自己出現在管理畫面左邊，按「開啟」就能用 https 看。

Windows 裝在 `%LOCALAPPDATA%\Programs\DevDomain`，macOS 和 Linux 裝在 `~/.local/share/devdomain`。要換地方的話，先設定環境變數 `DEVDOMAIN_FOLDER`。在 WSL 裡安裝時，Windows 也會問要不要安裝憑證，一樣按「是」。

**不想用一行指令**，可以自己下載：到 [Releases](../../releases) 下載 `DevDomain-版本號.zip`，解壓縮到一個不會搬走的資料夾。Windows 雙擊 `install.cmd`，其他系統執行 `./devdomain.sh install`。雙擊時 Windows 可能會警告這個檔案來自網路，按「其他資訊」再按「仍要執行」，或直接按「執行」。

之後要打開管理畫面：

- Windows：點右下角時鐘旁邊的圖示，或從開始功能表打開「DevDomain」。
- macOS 和 Linux：打開 <https://devdomain.localhost>。

**有問題的話**，先看管理畫面的「說明」頁，會檢查環境並說明怎麼修。畫面打不開時，在這個資料夾打開終端機執行：

```powershell
.\devdomain doctor
```

這份文件的指令都用 Windows 的寫法，macOS 和 Linux 把 `.\devdomain` 換成 `./devdomain.sh`。

### 只用 container

不想在電腦上裝東西的話，一行 `docker run` 就能跑，Podman 也一樣：

```sh
docker run -d --name devdomain --restart unless-stopped -p 127.0.0.1:80:80 -p 127.0.0.1:443:443 -p 127.0.0.1:443:443/udp -p 127.0.0.1:8900:8900 -v devdomain_data:/data ghcr.io/mukula1221/devdomain
```

打開 <http://localhost:8900>，自己新增網域、https、路徑規則、記錄都能用。container 看不到電腦上的程式和檔案，所以專案不會自己出現，也不能啟動伺服器、打開電腦上的資料夾。

Port 轉送和信件也能用，但是要另外開放 port，例如收信加上 `-p 127.0.0.1:1025:1025`。畫面上會寫要加哪一段。

之後想要這些功能，執行「說明」頁給的那一行指令，就會裝上同一版，設定和憑證都留著。

更新要自己換：`docker pull` 新的 image，移除 container，再用同樣的指令開一次。

## 右下角的小圖示

在 Windows 上，`.\devdomain up` 之後圖示會出現在時鐘旁邊。左鍵打開管理畫面，右鍵跳出清單：

| 項目 | 點下去 |
|---|---|
| 開啟 DevDomain | 開啟管理畫面 |
| 執行中的專案 | 開啟專案的網域。右邊寫目前使用哪一份 |
| 啟動群組、停止群組 | 照順序啟動一個[群組](#一次啟動好幾個專案)，或把它停掉。有群組時才有 |
| 啟動專案 | 把還沒開的伺服器開起來，好了會跳通知 |
| 更新到 0.29.0 | 有新版時才有，會先問一次 |
| 關閉 DevDomain | 跟 `.\devdomain down` 一樣，會先問一次 |

Windows 11 會先把新的圖示收在 `^` 裡，拖出來就會一直顯示。不想看到圖示的話，在 Windows 的「設定 → 個人化 → 工作列」關掉。

從 DevDomain 啟動的伺服器自己停掉時，右下角也會跳通知，點了會打開那個專案。

macOS 和 Linux 沒有圖示，管理畫面的網址 <https://devdomain.localhost> 一樣不用記 port。

## 管理畫面

![「總覽」列出群組、專案和網域，每一列都能直接開啟、啟動、停止或暫停](docs/images/overview.webp)

打開第一個看到的是「總覽」，分成下面幾區，已經開著的排前面。沒有東西的那一區不會顯示：

| 哪一區 | 有什麼 |
|---|---|
| 需要處理 | 專案啟動失敗、異常停止，或 port 被佔用。旁邊可以重試、看 log |
| 群組 | [常常一起開的專案](#一次啟動好幾個專案)，按一次「啟動」照順序全部開好。啟動之後寫出每個伺服器是執行中、啟動失敗還是等待中，失敗的點了到 log |
| 專案 | 寫出主資料夾的位置。在跑的再寫開在哪個 port，或有幾個分支在跑，可以打開、停止。「停止」是整個專案一起停，有不是從 DevDomain 啟動的會先問 |
| 沒有專案的網域 | 只知道要接到哪裡的，可以打開、暫停。目標連不到時會寫是哪一個沒有回應，網址還是接著，對方開好就會通 |
| container | [自動有網域的 container](#container-也自動有網域)，可以打開、停止。按「檢視全部」會到「Containers」頁 |

沒在跑的專案右邊是「啟動」，暫停中的網域右邊是「恢復」。也可以勾選幾個，按「啟動已勾選的」一次全部開起來。勾過的會記住，每天要開的那一組只要勾一次。要排先後順序的話，用[群組](#一次啟動好幾個專案)。

專案寫「尚未填寫啟動指令」的話，點那幾個字去填，之後就能從 DevDomain 啟動。

左邊的清單先是群組，再來是專案和沒有專案的網域，圓點是現在的狀態，綠色是在跑。展開專案看得到有哪些網域，展開過的會記住。

左邊這一欄可以收合，按 DevDomain 旁邊的圖示，只留下圖示，右邊的內容會變寬。收合時按「專案和群組」或「搜尋」，清單會從旁邊浮出來。下次打開還是一樣，手機寬度沒有收合。

點專案，右邊是整個專案：

| 分頁 | 看得到 |
|---|---|
| 狀態 | 每個分支在不在跑、哪些網址會打開它、啟動失敗的原因、會一起啟動的群組。下面列出這個專案的網域，點了會到它的設定 |
| log | 伺服器印出來的內容。從 DevDomain 啟動的才有 |
| 連線 | 誰打開過哪個網址、接到哪個目標、狀態碼、花多久。點一列看詳細，也可以[記錄完整內容](#看請求的完整內容) |
| 壓力測試 | 伺服器撐得住多少人同時用，改完程式快了還是慢了。看[壓力測試](#壓力測試) |
| 設定 | 名稱、有哪些網域、每個伺服器的 port 和啟動指令、一起啟動的群組、新的分支要複製哪些檔案 |

標題前面寫著現在看的是專案、網域還是 container。

**專案、群組、網域和 container 都可以寫一段說明**，最多 100 個字。前三種在「設定」填，container 在「更多操作」按「編輯說明」。標題下面看得到全部，清單上放不下的用「…」表示，滑過去看全部。給 AI 用的專案清單也有。

**填表單時停下來就會檢查**，不用按「儲存」才知道哪裡要改。密碼、port 有沒有被佔用和 Caddy 的語法，儲存時才檢查。

點網域，看到的是那個網域的[設定](#網域的設定)和連線。啟動、停止和 log 都在專案裡面。不是每天會按的，例如暫停網域、打開資料夾、刪除，在標題旁邊的「更多操作」。

- **找專案或網域**：按 `/` 或 `Ctrl+K` 直接打字，用上下鍵選，按 Enter 打開。
- **不用點進去就能啟動**：滑到左邊的專案，右邊會出現「啟動」或「停止」。
- **停掉全部伺服器、暫停全部網域**：在「總覽」右上角，左下角的狀態裡也有。暫停網域時伺服器照跑，只是網址打不開。要重新啟動 Caddy 的話，也是按左下角的狀態。
- **查哪裡出錯、哪裡變慢、是誰改的**：按左下角的「記錄」，也能[匯出](#記錄)給別的工具。
- **外觀和語言**：按左下角的調色盤，可以選淺色、深色或跟著系統，六種色系，還有[語言](#語言)。選了會記住，換個瀏覽器打開也一樣。

![深色的畫面，中間是「外觀和語言」：深淺色、六種色系和語言](docs/images/dark.webp)

## 語言

管理畫面、右下角的圖示和通知、提示頁、錯誤訊息有 18 種語言：繁體中文、閩南語、English、日本語、한국어、Deutsch、Español、Français、Bahasa Indonesia、Italiano、Polski、Português (Brasil)、Türkçe、Tiếng Việt、Русский、العربية、हिन्दी、ไทย。

- **預設跟著瀏覽器**，沒有支援的語言用英文。要換的話，按左下角的調色盤。閩南語要自己選，瀏覽器沒有閩南語介面。
- **指令、安裝程式和給 AI 工具的說明只有中文和英文**，跟著系統的語言。在畫面上選過語言的話，照選的。要另外指定，用環境變數 `DEVDOMAIN_LANG`，例如 `en`。

除了中文，其他語言還沒有請母語的人看過。看到不通順的地方，歡迎[開 issue 告訴我](../../issues/new/choose)。

## 管理專案

- **新增網域、新增伺服器**：在專案的「設定」按，會先填好是哪個專案。
- **刪除專案**：在「更多操作」按「刪除」。接到專案的網域、啟動指令和 log 會一起刪掉，還在跑的會先停掉。刪之前會列出來。電腦上的資料夾不會動到，之後再開伺服器就會重新出現。
- **刪除網域**：在網域的「更多操作」按「刪除」，一樣會先問。只有這個網域在用的伺服器會一起移除。沒有接到專案的網域，刪掉之後可以按通知上的「復原」。
- **只移除一個伺服器**：在專案的「設定」，按那個伺服器右上角的垃圾桶。

用指令的話是 `.\devdomain server rm shop`，加上 `--only api` 只移除其中一個。要先停掉才能移除，存過的網域要另外用 `.\devdomain rm` 刪。

## 自動偵測專案

專案要在 git 裡。網域名稱取自專案資料夾，在專案的「設定」可以改。這個功能在 Windows 和 Linux 上實際驗證過，macOS 還沒有。

| 網址 | 會打開 |
|---|---|
| `https://shop.localhost` | `shop` 的網頁 |
| `https://api.shop.localhost` | `shop` 的另一個伺服器。前面那一段取自資料夾名稱 |
| `https://shop-fix-cart.localhost` | `fix-cart` 這個 worktree 的網頁 |

專案裡有好幾個伺服器時，網頁那一個用 `shop.localhost`，沒有網頁就給第一個看到的。在專案的「設定」可以換。

**好幾個分支一起開。** 「狀態」列出主資料夾和每個分支，下面寫哪些網址會打開它。例如 `https://shop-fix-cart.localhost` 固定打開 `fix-cart`。`https://shop.localhost` 和 `http://localhost:3000` 只能接到其中一個，按「改用這個分支」就會接過去，專案的設定檔不用改。已經打開的頁面要重新整理。

**平常的 port。** 就是專案設定檔裡寫的那個 port，例如 3000。第一次會自動判斷，猜錯的話在「設定」改。

**剛開好的伺服器要等 3 秒左右才會出現。** DevDomain 要連過去才知道是不是網站，太早連會干擾只接一次連線的程式，例如測試。開在平常的 port，或從 DevDomain 啟動的不用等。

**看過的專案會一直留在清單上。** 跑超過 10 秒就會記住，停掉、重開機、更新 DevDomain 都還在。不要的話，在「更多操作」按「刪除」，之後又開了伺服器會重新出現。專案資料夾刪掉或移走時，會顯示「找不到資料夾」，旁邊可以直接刪除。只有某個伺服器的資料夾刪掉，而且從來沒有設定過、也沒有網域指到的，過一兩分鐘會自動從清單拿掉。

**跑測試時開的伺服器不會列出來**，例如放在 `test`、`tests` 資料夾裡的，或用到 xUnit、NUnit、MSTest 的專案，還有名稱是 `XXX.Tests` 的程式。真的要列出來的話，用 `devdomain run` 開一次。

**「說明」頁寫「有伺服器開放給整個網路」**，代表伺服器開在所有位址，同一個網路的人也連得到。啟動時加上 `--host 127.0.0.1`（Next.js 是 `-H 127.0.0.1`），就只有這台電腦能連，網域照樣能用。

**自動轉到 https。** 在專案的「設定」打開之後，用瀏覽器打開 `http://localhost:3000` 會自動轉到 `https://shop.localhost`。專案要登入的話，先在登入服務登記 https 的網址。

**CORS。** 從 https 網域呼叫專案的其他伺服器時會自動處理。正式環境還是要由專案自己設定。

**認不出專案的伺服器** 會列在左邊最下面，可以直接取一個網域、[新增專案](#自己新增專案)，或指定是哪個專案。有網域之後就會移到上面。認不出來的常見原因：

- 伺服器是用系統管理員身分開的。
- 編譯結果複製到專案外面才執行。
- 專案不在 git 裡。

## 自己新增專案

不想等專案自動出現，或伺服器認不出來時，可以自己加：

- **還沒有網域的**：按搜尋上面的 `+`，選資料夾，再按「新增並啟動」。
- **已經有網域、只填了 port 的**：在網域的「設定」填「伺服器的資料夾」，再按「儲存」，就會換到專案裡面。原本的伺服器還開著時網域不會中斷，自己停掉之後，按「啟動」就換成從這裡開的。

啟動指令通常猜得到，猜不到再自己填。選到整個專案的資料夾時，會列出裡面可以啟動的。資料夾要在 git 裡，而且要在這台電腦的磁碟機上。

一個專案有好幾個伺服器時，一個一個加就好，會放進同一個專案。各自有網域的話，每個網域只管自己那一個。

用指令的話是 `.\devdomain server add C:\work\shop\web`，後面可以加 `command="npm run dev"`、`name=my-shop`、`port=3000`。

## 網域的設定

![網域的「設定」：網域名稱、要接到哪裡、每個目標的狀態和比重](docs/images/domain.webp)

每個網域的「設定」都是同一頁，自動出現的、接到專案的、只填了 port 的都一樣：

- **網域**：可以取好幾個，第一個是主要的。
- **目的地**：選「專案」的話，接的是專案，不是固定的 port。切換分支時會跟著換，CORS 也會處理。
- **資料夾**：只填了 port 的網域才有。選好就會加進專案，之後能從 DevDomain 啟動。
- **路徑規則**：例如把 `/api` 接到 `shop` 的 `api`，切換分支時兩邊會一起換。
- **進階**：標頭、CORS、[登入](#密碼和登入)、[憑證](#憑證)、逾時、自己寫的 Caddyfile 指令。

[假回應、模擬網路這些](#假回應模擬網路和其他)在旁邊的「模擬」。

用指令改自動出現的網域時，要先執行 `.\devdomain save shop` 存起來。後面可以加別的網域名稱，例如 `.\devdomain save shop my-shop`。

## 看請求的完整內容

![一筆失敗的請求：狀態碼、花多久、回應的內容，可以重新送出、編輯後重送或存成假回應](docs/images/capture.webp)

在專案或網域的「連線」按「記錄完整內容」，之後的請求點進去看得到標頭、內容和 WebSocket 的訊息。還沒結束的也看得到。

- **重新送出**：照原樣送，或用「編輯後重送」改方法、路徑、標頭和內容。結果會跟原本的比。只會送到你自己的網域。
- **存成假回應**：之後一樣的請求直接回這個內容，不會問伺服器。
- **複製成 curl、PowerShell、fetch**：貼上就能執行。整批的按「匯出」選 HAR，瀏覽器的開發人員工具和很多測試工具都讀得懂。
- **cookie 和 token 先遮起來**，按「顯示」才看得到。匯出時預設會遮掉，不是文字的內容也不會放進去。
- **存成檔案，錄再久都在**：DevDomain 當掉、更新或電腦重開，錄到的都不會少，還沒到時間的會接著錄。預設 1 小時後自動停止，可以改成「不限時間」，一直錄到你再按一次。每個內容留前面 512 KB。
- **保存時間自己選**：預設 7 天，可以改成幾分鐘、幾小時或幾天，也可以選「不刪除」。一個檔案滿 1 GB 就換下一個，全部加起來最多 10 GB，滿了刪掉最舊的。選「不刪除」時，滿了會停止記錄並寫出原因，網站不受影響。
- **內容裡有密碼和 cookie**，會留在磁碟上。不要了按「清除」，會真的從檔案刪掉。

這些數字在左下角「設定」的「進階 → 記錄完整內容」改。

打開之前的請求，和直接打開 `http://localhost:3000` 的，看不到內容。

## 假回應、模擬網路和其他

![網域的「模擬」：假回應、取代文字和自訂錯誤頁各有一份清單，可以分別勾選要不要啟用](docs/images/simulate.webp)

在網域的「模擬」，預設都沒有打開。開著的會寫在標題下面，才不會忘記關：

| 項目 | 什麼時候用 |
|---|---|
| 假回應 | 後端還沒好，或想看後端出錯時畫面長怎樣。寫好路徑和要回什麼，`*` 代表任何內容 |
| 模擬網路 | 看網路很慢、不穩或突然斷線時的樣子。有現成的 3G、慢速 4G、快速 4G |
| 限制次數 | 看畫面收到 429 會怎樣 |
| 快取 | 後端很慢時，把 GET 的回應存起來。帶 cookie 的預設不存，按 `Ctrl+F5` 會重新問 |
| 複製請求 | 新舊兩版一起跑，每個請求多送一份到另一版，結果在「連線」看 |
| 取代文字 | 把回應裡的正式網址換成本機的 |
| 自訂錯誤頁 | `404`、`5xx` 這些錯誤時，換成網站裡的一頁，例如 `/404.html`，或直接寫在這裡的內容。只換給瀏覽器看的網頁 |

用指令也能改，例如 `.\devdomain edit shop network=on networkDelay=500ms`。

## 從 DevDomain 啟動伺服器

專案開過一次，或[自己新增](#自己新增專案)之後，畫面上就有「啟動」。按下去會開還沒開的伺服器，已經用 Visual Studio 開著的不會重複開。啟動途中，那個分支下面會顯示 log 的最新一行，開好會通知。

- **啟動分支**：在「狀態」按那個分支的「啟動」。別的分支還在跑時，平常的網址不會動，要換的話按「改用這個分支」。專案有好幾個伺服器時，按旁邊的箭頭可以只開其中一個。兩個分支可以同時開，DevDomain 會給每個伺服器一個空的 port。
- **看 log**：在「log」分頁。自己開的伺服器，log 在它自己的視窗裡。
- **啟動指令**：自動判斷，`package.json` 用 `npm run dev`，ASP.NET Core 用 `dotnet run`。其他的在「設定」填，用 `{port}` 代表 port，例如 `python app.py --port {port}`。
- **SDK 和 Node 的版本**：照專案寫的自動挑，只影響這一次啟動，不會改專案的檔案。用了哪個版本寫在伺服器 log 的開頭。

  | 專案 | 看哪個檔案 | 從哪裡挑 |
  |---|---|---|
  | .NET | `global.json` | 這台電腦上每一套 dotnet，包含裝在使用者資料夾裡的 |
  | Node | `.nvmrc`、`.node-version`、`package.json` 的 `volta` | nvm、fnm、volta 裝好的 |
  | Python | `.venv`、`venv` | 專案自己的虛擬環境 |

- **環境變數**：在「設定」的「進階」填，一行一個，例如 `JAVA_HOME=C:\jdk-21`。Java、PHP、Ruby 可以這樣指定版本。要加資料夾到 PATH 的話，寫 `PATH=C:\jdk-21\bin;%PATH%`，自己填了 PATH 就不會再自動挑版本。會用文字檔存在這台電腦，不要放密碼。
- **其中一個固定用 Visual Studio 開**：在專案的「設定」把那個伺服器的「啟動專案時一起啟動」關掉。
- **常常要一起開的專案**：放進同一個[群組](#一次啟動好幾個專案)。要一次停掉全部的話，按左下角的狀態，再按「停止全部伺服器」。
- **打開網址就自動啟動**：在「設定」的「開發時」勾「開啟網址時自動啟動」。伺服器沒在跑的時候打開 `https://shop.localhost`，會自己開起來，好了就顯示。啟動失敗時，網頁會寫最後幾行 log，不會一直重試。
- **沒有人用就停掉**：在「閒置後自動停止」填多久，例如 30 分鐘，省記憶體。還有網頁開著就不會停。停掉時，log 的最後一行會寫原因。
- **瀏覽器的錯誤也看得到**：勾「將瀏覽器錯誤寫入 log」之後，網頁裡的錯誤會跟伺服器印的東西放在一起，前面寫 `[瀏覽器]`。AI 工具看 log 時也看得到。
- **分得出是哪個分支**：勾「在角落顯示分支名稱」，網頁的右下角會寫現在是哪個分支，點一下就藏起來。
- 關掉 DevDomain 時，從這裡啟動的伺服器會一起停。

這四項要從 `https://shop.localhost` 這種網域打開才有作用，直接打開 `http://localhost:3000` 沒有。

也可以在自己的終端機啟動。`devdomain run` 會給伺服器一個空的 port，並接上專案，其他跟直接執行一樣：

```powershell
devdomain run npm run dev
```

安裝之後，任何資料夾都能用 `devdomain` 指令。

指令裡有引號或特殊符號時，整行用引號包起來。在 Windows 上，裡面的雙引號前面要加 `\`：

```powershell
devdomain run 'node -e \"console.log(1)\"'
```

在 cmd 裡，外面那一層也用雙引號。

### 一次啟動好幾個專案

![一個群組分成四步：先開資料庫的 container，再開 auth，接著是 shop 的 api 和 web](docs/images/group.webp)

常常一起開的專案可以放進同一個群組，按一次「啟動」就照順序全部開好。按左上角的 + 選「群組」，勾選專案和 container，再把每一項拖到要在第幾步，或按「上移」「下移」。例如 `auth` 在第 1 步，`shop` 的 `api` 在第 2 步，`shop` 的 `web` 在第 3 步。

- **順序由你排**，DevDomain 不會猜哪個是前端、哪個是後端。同一步的一起開，前一步都就緒了才開下一步。
- **不會互相等。** 只會等前面幾步的，所以怎麼排都不會卡住。
- **前面的啟動失敗時**，後面的會停下來等，並寫出在等誰。修好按「重試」，後面的會自己接著開。不想等的話，按「直接啟動」。
- **同一個專案可以放進好幾個群組**，在每個群組的順序可以不一樣。停止群組時，別的群組還在用的不會停。
- **資料庫也可以放進來**，例如把整個 compose 放在第 1 步，伺服器會等它就緒。看[啟動和停止 container](#啟動和停止-container)。
- **從專案啟動時也開整個群組**：在專案的「設定」選「一起啟動的群組」，還沒加入的會放在那個群組的最後一步。用網址自動啟動和 AI 工具啟動時也一樣。

群組存好之後會出現在左邊的清單，旁邊可以直接啟動和停止。點名稱看得到每一步現在怎樣，失敗的可以重試和看 log，順序在「設定」分頁改。有一個啟動失敗時，群組的圓點是紅色。

等了 2 分鐘還沒就緒，就先開下一步，並在 log 寫一行。時間在左下角「設定」的「啟動 → 群組和新的分支」改，選「一直等待」就不會先開。不是網站的伺服器永遠不算就緒，後面的要自己按「直接啟動」。

以前在專案的「設定」勾選過要一起啟動哪些專案的，更新之後會自動換成群組，全部放在第 1 步。

### 準備新的分支

新的 worktree 沒有 `.env`，也沒有 `node_modules`，所以開不起來。在專案「設定」的「開發時」可以選：

- **複製到新分支的檔案**：一行一個，例如 `.env`，寫法跟 `.gitignore` 一樣，也可以按「挑選檔案」。啟動新的分支時，會先從主資料夾複製過去。只複製 git 忽略的檔案，分支裡已經有的不會蓋掉。
- **缺少時自動安裝**：沒有 `node_modules` 時，先安裝套件再啟動。每個分支各裝一份。專案要有 lockfile，例如 `package-lock.json`，沒有的話照舊顯示要執行什麼指令。沒有勾選時，也可以在啟動失敗的訊息按「安裝並啟動」，只裝這一次。

專案裡有 `.worktreeinclude` 的話會一起照做，不用另外設定。Claude Code 建立 worktree 時也認得這個檔案。

要複製的檔案超過 100 MB 時不會複製，也不會啟動。上限在左下角「設定」的「啟動 → 群組和新的分支」改。

### 恢復上次的伺服器

在左下角「設定」的「啟動」勾選：

- **恢復上次執行中的伺服器**：打開 DevDomain 時，把上次在跑的伺服器開回來，網址也接到原本的分支。自己按過「停止」的不會恢復。
- **登入 Windows 時開啟 DevDomain**：電腦重開機之後不用自己打開。會等 Docker 或 Podman 開好才啟動，不會幫你打開 Docker 或 Podman。macOS 和 Linux 沒有這一項。

## 給 AI 工具用

DevDomain 有 MCP server，讓 Claude Code、Codex、VS Code 這類 AI 工具直接查專案、看 log、啟動和停止伺服器。AI 不用自己挑 port，也不會動到你正在看的畫面。

到「說明」頁的「AI 工具」，複製一行指令執行一次就接好。Claude Code 的是：

```powershell
claude mcp add --transport http --scope user devdomain http://127.0.0.1:8900/mcp
```

接好之後開一個新的對話，請 AI「列出 DevDomain 的專案」。之後在專案裡說「幫我啟動伺服器」就好。

- **管理畫面有設密碼的話**，要先到「設定」的「密碼」產生 token，那裡有每一種工具的完整指令。
- **AI 改不了網域和設定**，也不能指定要執行什麼指令，也不能開始分享。
- **AI 看得到程式寄出的信**，例如請它註冊一個帳號，確認有寄出驗證信。要先在「信件」按「開始收信」。AI 不能刪信。
- **只停得了從 DevDomain 啟動的伺服器。** 你從 Visual Studio 開的不會動到。
- **可以看請求的完整內容**，但是要你先勾選「記錄完整內容」，AI 不能自己打開。
- **要一起開的也會開**：專案選了一起啟動的群組，AI 啟動時會連群組裡的專案和 container 一起開。AI 不能單獨啟動或停止 container。
- **切換要先問你。** 要換掉網址接到哪一份時，Claude Code 每次都會問。別的工具照它自己的規則。
- **請 AI 開的伺服器會留著**，等你說停才停。
- **只能啟動清單上的專案。** 新專案第一次，AI 會照 DevDomain 給的指令，用 `devdomain run` 開。開過一次就會記住。
- **也能查發生過什麼事**，例如伺服器什麼時候自己停掉、是誰切換的，或只看比較慢的連線。
- **機敏資料先遮掉。** log、信件和網址裡的密碼、token、email、手機、身分證字號會換成 `<已遮蔽:密鑰>` 這種文字。姓名、地址這種沒有固定格式的遮不掉。
- **允許 AI 啟動，等於允許執行那個專案的啟動指令。** AI 能改 `package.json`，改完再啟動，就會執行改過的內容。

不用了就執行 `claude mcp remove --scope user devdomain`。

腳本可以讀 `devdomain server --json`，裡面有每個專案、每個分支的網址和 port，還有啟動失敗的原因。

## 改用別台主機

本機不想開某個服務，要用測試環境的時候，在專案的「設定」打開「進階」，填「其他主機的網址」，再勾選「改用」。那個伺服器平常的 port 和網域都會轉過去，其他專案設定檔裡的 `localhost:5200` 不用改，CORS 也會處理。

要登入的服務不適合這樣用，登入的 cookie 通常只認自己的網域。

資料庫這種不是網站的，用 [Port 轉送](#port-轉送)。

## 自己新增網域

按搜尋上面的 `+`，選「網域」，再選「目的地」：

| 目的地 | 什麼時候用 |
|---|---|
| 專案 | 替專案多取一個網域。清單最下面的「＋ 新增專案」可以直接加一個，加好就選起來 |
| 伺服器 | 目標在另一台電腦或 container 裡，或不在 git 裡 |
| 資料夾 | 直接看電腦上某個資料夾裡的檔案，不用開伺服器，例如編好的 `dist` 或一份報表 |
| PHP | 網站是 PHP 寫的，用 PHP-FPM 執行，前面不用再開 nginx 或 Apache |
| 轉址 | 打開之後換到另一個網址 |
| 固定回應 | 一律回同樣的內容，例如假的 API |

例如選「伺服器」，網域填 `shop`、目標填 `5173`，之後打開 `https://shop.localhost`，看到的就是跑在 `localhost:5173` 的網站。跟自動偵測的專案同名時，用自己新增的。

- **調整順序**：直接拖拉，或在「更多操作」按「上移」「下移」。

- **資料夾**要填這台電腦上的完整位置，不能選別台電腦分享的。沒有 `index.html` 時會列出檔案。點開頭的不給看，例如 `.env`、`.git`。
- **PHP** 要填 PHP-FPM 的 port（平常是 `9000`）和網站的資料夾，Laravel 填 `public` 那一層。圖片和 CSS 直接給，`.php` 和其他網址交給 PHP。PHP 在 container 裡時，「PHP 端的資料夾路徑」要填同一個資料夾在 container 裡的位置，例如 `/var/www/html`。看到 `File not found.` 通常是這一項填錯。
- **伺服器開在這台電腦的哪個位址都連得到**，不用改啟動指令。`devdomain-host` 沒有在跑時才需要開在 `127.0.0.1`，在 Linux 上直接安裝 Docker 的話是 `172.17.0.1`。
- **目標用 https 的**，由 container 直接連，要開在 `127.0.0.1`。開在別的位址連不到時，網域的「設定」會說明。

### 好幾個目標

一個網域可以填好幾個目標，例如同一個後端開兩份，或新版和舊版各一份：

- **怎麼分**：「負載平衡」預設照順序，前面的沒開才用下一個。也可以輪流、隨機、給最閒的，或讓同一個人固定連到同一個，看 cookie、來源位址、標頭或網址的參數。選「輪流」時可以填比重，例如 3 比 1。
- **停用**：要關掉其中一個時勾「停用」，請求就會送到其他的，不用刪掉再重填。
- **壞掉的自動跳過**：連不到的馬上換下一個，2 秒後再試。「進階」的「故障處理」可以改成回 `502` 這種狀態碼也算壞掉，或定時去問 `/healthz` 這種路徑。
- **現在怎樣**：網域多了「目標」分頁，看得到每一個好不好、正在處理幾個請求，和最近一小時分到幾次、出錯幾次、多快。

兩個不同的服務不要填在一起，用「路徑規則」讓 `/api` 這種路徑接到另一個。

存檔就會重開的伺服器，在「故障處理」填「等待伺服器重新啟動」，例如 10 秒。重開的那一兩秒，請求會等到伺服器好，不會出錯。只有一個目標時也能用。

### 照條件接到不同的地方

「路徑規則」可以加條件：方法、標頭、網址的參數、cookie。例如 `/api` 帶 `X-Version: 2` 的接到新版，其他的接到舊版。沒有填路徑就是整個網域。

送出的路徑也能換掉，例如 `/api/users` 送到後端時變成 `/v2/users`。

## container 也自動有網域

用 docker 或 podman 開的網站，也可以自動有 https 網域。先在「設定」的「自動偵測」打開「自動為 container 建立網域」。

| 怎麼開的 | 網址 |
|---|---|
| compose，`shop` 專案裡的 `web` | `https://web.shop.localhost` |
| 其他的，名稱是 `blog` | `https://blog.localhost` |

- **只看有對外開 port、而且是網站的。** 開了好幾個 port 時，用 container 裡面最小的那一個網站。資料庫不會列出來。
- **跟專案或自己新增的網域撞名時**，那兩個優先。
- **想改設定的話**，點左邊「container」裡的那一列，按「存成網域」，就變成自己新增的網域。
- **自己在終端機停掉的會留在清單上 10 分鐘。** 從 DevDomain 停掉的會一直留著，隨時可以再啟動。

名稱和 port 可以用標籤指定：

```yaml
services:
  web:
    ports: ["8080:3000", "9090:9090"]
    labels:
      devdomain.domain: "shop"   # 變成 https://shop.localhost，也可以寫 api.shop
      devdomain.port: "3000"     # container 裡面的 port
      # devdomain.enable: "false"  不要網域
```

每 10 秒看一次，可以在同一頁改。停掉的留多久、docker 多久沒有回答就放棄，是 `host\projects.json` 的 `containerKeep`（`10m`）和 `containerWait`（`10s`）。cmd 版要打開的話，也是在那裡把 `containers` 改成 `true`。要先執行 `.\devdomain down` 再改。

## 啟動和停止 container

![「Containers」頁：每個 compose 專案一張卡片，寫出幾個在執行、CPU、記憶體、網域和 port](docs/images/containers.webp)

左下角的「Containers」列出 Docker 和 Podman 裡全部的 container，停掉的也有。資料庫這種不是網站的，也可以啟動、停止、重新啟動和看 log。上面可以搜尋，也可以只看執行中或未執行的。DevDomain 自己也會列出來，但是只能看 log。

- **一個 compose 專案一張卡片**，可以整組啟動和停止，寫出幾個在執行、用了多少 CPU 和記憶體。不是用 compose 開的放在最下面。
- **點一個 container，或卡片的標題**，會打開詳細的畫面：左邊換別的看，中間是 log，右邊是用量的變化、網址和 volume，不看時可以收合。用量只在這一頁開著時才問，不會存起來。
- **寫出網域和 port**，例如 `https://web.shop.localhost` 和 `localhost:5433`。像網站、還沒有網域的，在「更多操作」按「建立網域」就有。
- **寫出在哪些群組裡**，點了會到那個群組。還沒加過的在「更多操作」按「加到群組」。
- **「更多操作」**還可以開啟終端機（直接進到 container 裡面）、複製連線的位址和打開 compose 檔的資料夾。
- **停掉的可以刪除。** 刪除時會列出它的 volume（存資料的地方），要一起刪的自己勾選，預設都不勾。別的 container 也在用的不能選。

要先開 container，好了才開伺服器，就把它們放進同一個[群組](#一次啟動好幾個專案)。在「Containers」頁按「加到群組」，或在群組的「設定」勾選：

- **可以選整個 compose**，也可以按左邊的箭頭展開，只選其中幾個。
- **勾選之後排在最前面**，可以再拖到別的步驟。群組裡只有 container 也可以。
- **啟動失敗時**，後面的伺服器會等著，並寫出原因。修好按「重試」，或在別的地方把它打開，後面的會自己接著開。
- **停止群組時 container 也一起停**，不管是從哪裡打開的。別的開著的群組還在用的不會停。

網域接到的 container 停著時，「總覽」和打不開的提示頁會寫出是哪一個，在「總覽」可以直接啟動。

有健康檢查的 container，會等到檢查通過。`docker compose down` 刪掉的，下次啟動群組時會照原本的 compose 檔重新建立，旁邊有 `compose.override.yaml` 的話也會一起讀。在「Containers」頁按「啟動」只是把現有的開起來，不會套用改過的 compose 檔。

只停止專案時，container 會繼續跑，因為好幾個專案常常共用一個資料庫。DevDomain 不會自己刪除 container、image 和 volume。

### 從 compose 檔或 Dockerfile 建立

按左上角的 + 選「Container」，再選資料夾，DevDomain 會列出裡面的 compose 檔和 Dockerfile。檔案裡已經寫好的不用再填，只問檔案裡沒有的，看得出來的會先填好：

| 檔案 | 要填什麼 |
|---|---|
| compose 檔 | 名稱、要啟動哪些服務、檔案裡用 `${變數}` 留空的值。`.env`、電腦的環境變數或檔案裡已經有值的，收在「已有值的變數」，不用填 |
| Dockerfile | 名稱、port、環境變數、要保留的資料夾。「進階」可以改建置的資料夾、階段和參數 |

- **port** 寫 `3000` 時，由電腦挑一個沒有人用的。寫 `8080:3000` 就固定用 8080。都只有這台電腦連得到。
- **port 被佔用時**不會新增，會寫出是哪個 container 或程式在用。
- **同一個檔案新增過了**，會寫出是清單上的哪一個，按「開啟設定」就能修改。要用同一個檔案再開一組，按「另外新增一組」，換一個名稱和 port。
- **保留的資料夾**寫 `/data` 會存在 volume，寫 `./src:/app/src` 是用電腦上的資料夾。
- **建置的時候**看得到最新的一行，可以看完整的 log，也可以按「停止」。失敗的列在「總覽」的「需要處理」，可以重試。
- **檔案或設定改過**會寫出來，按「套用」才會重新建立。程式改了要按「更多操作」的「重新建置」。
- **下載新版 image** 也在「更多操作」，下載完會用新的重新建立 container，volume 的資料會留著。按下去會先列出要換掉哪些。資料庫最好在檔案裡寫明版本，例如 `postgres:18`，不然換到新的大版本後，可能開不了原本的資料。下載時看得到正在下載哪一個 image 和進度，可以按「取消」，原本的 container 照舊執行。
- **container 刪掉之後**還是留在清單上，按「啟動」就重新建立。不要了就按「從清單移除」，已經建立的 container 不受影響。
- **填的值會取代 `.env` 裡同名的**，電腦的環境變數有同名的也一樣，但是只有從 DevDomain 啟動時才用。不會修改 `.env`，在終端機執行 `docker compose up` 時還是用 `.env` 的。
- **填的內容用純文字存在 `host` 資料夾**，密碼請放在 `.env`。

要有 `docker compose`，podman 要另外裝 compose。建置最多等 30 分鐘、往下找 2 層資料夾、專案或 container 超過 8 個才有搜尋，是 `host\projects.json` 的 `buildWait`（`30m`）、`lookDepth`（`2`）和 `searchFrom`（`8`）。要先執行 `.\devdomain down` 再改。

### WSL 裡的 container

Docker 或 Podman 裝在 WSL 裡、沒有用 Docker Desktop 時，Windows 上的 DevDomain 一樣能啟動和停止裡面的 container，網站也自動有網域。後面會寫在哪個 WSL，指令寫成 `shop-db@Ubuntu`。

- **關著的 WSL 不會被打開。** 要用裡面的 container 時，在「Containers」頁最下面按那個 WSL 的「啟動」。
- **WSL 沒有人用時，大約 15 秒會自己關掉**，container 也會跟著停。從 DevDomain 啟動的，或已經自動有網域的，會讓 WSL 保持開著，全部停掉就放開。
- **專案裡的 compose 檔**也能用 WSL 裡的 Docker 開。

這部分在 Windows 和 Linux 的 podman、Linux 的 docker 和 WSL 裡的 docker 實際驗證過，Docker Desktop 還沒有。

## 記錄

![「連線」列出每一筆請求的時間、狀態、網址、目標和回應時間，上面可以搜尋、篩選和匯出](docs/images/requests.webp)

左下角的「記錄」有四個分類：

| 分類 | 看得到 |
|---|---|
| 連線 | 每一筆連線。點一列看詳細：接到哪個目標和分支、多久開始回應、瀏覽器、出錯的原因 |
| 統計 | 每個網域和路徑的請求數、錯誤的比例、回應時間的中位數和 P95（95% 的請求在這個時間內）。可以看最近一小時到 30 天 |
| 事件 | 發生過什麼事、是誰做的，例如伺服器自己停掉、AI 工具切換分支、改了哪個網域或 port 轉送 |
| Caddy 訊息 | Caddy 自己的訊息，網域打不開時用 |

- **從網域打開的才會記。** 從 `http://localhost:3000` 這種平常的 port 打開的沒有連線記錄，也沒有統計。
- **標頭和內容不記**，只記瀏覽器、來源頁和回應的類型，cookie 和登入的 token 不會留在檔案裡，打開[記錄完整內容](#看請求的完整內容)時除外。網址會照原樣記，包含 `?` 後面的。
- **專案的回應多了一個標頭** `X-DevDomain-Served`，在瀏覽器的開發者工具就看得到是哪個 port、哪個分支回的。

![「統計」：請求數、錯誤的比例、回應時間，還有這段時間的變化](docs/images/stats.webp)

**篩選和清除**

- **篩選**：按搜尋旁邊的篩選圖示，選狀態、方法和時間，也可以直接搜尋。選好的條件列在下面，可以一個一個拿掉。先列出最近 500 筆，按「載入更多」再往前看。清單最下面寫全部有幾筆。
- **清除**：按「清除」選網域、時間和狀態，會先寫要刪幾筆。清掉就救不回來。統計的數字不會跟著變。

**匯出**

按「匯出」，選格式、網域、時間和狀態碼。畫面上的篩選會直接帶進去。匯出前會寫有幾筆，跟檔案裡的一樣。密碼、token 和個資會先遮掉。匯出時可以繼續用別的頁面，要停就按右下角的「取消」。

| 格式 | `--format` | 給誰用 |
|---|---|---|
| Excel | `xlsx` | Excel、Google 試算表。日期和欄寬都設好了，標題照畫面的語言 |
| CSV | `csv` | 其他的試算表和資料庫 |
| Combined | `combined` | Apache、nginx 的格式，GoAccess 這類分析工具都讀得懂。最前面加上網域的是 `vcombined` |
| Common | `common` | 比較舊的工具 |
| W3C | `w3c` | 讀 IIS 記錄的工具 |
| JSON Lines | `jsonl` | 自己寫的程式，欄位最完整 |
| HAR | `har` | 瀏覽器的開發者工具可以匯入。從畫面匯出時，有[記錄完整內容](#看請求的完整內容)的會帶標頭和內容，用指令匯出的沒有 |
| ECS | `ecs` | Elasticsearch、Kibana |
| OTLP | `otlp` | OpenTelemetry Collector |
| syslog | `syslog` | 收集系統記錄的工具。只有事件和 Caddy 訊息 |

統計可以選 Excel、CSV 和 JSON Lines。

用指令的話，`-o` 後面寫要存成哪個檔案：

```powershell
.\devdomain logs export shop --since 1h -o shop.log
.\devdomain logs export --format xlsx --status 5xx --method POST -o errors.xlsx
.\devdomain events export -o events.csv
.\devdomain stats export --since 7d --format xlsx -o stats.xlsx
```

連線不寫 `--format` 就是 Combined。加 `--raw` 不會遮，給別人之前先看過。不要用 `>` 存檔，Windows PowerShell 會改成別的編碼。

**接到 Prometheus**

讀 `http://localhost:8900/metrics`，有每個網域的次數、花費和大小。只收這台電腦的請求，跑在 container 裡的 Prometheus 讀不到。管理畫面有設密碼的話，要[帶 token](#密碼和登入)。

**要留多少**

在「設定」的「進階 → 記錄檔」改，或用指令，例如 `.\devdomain settings statsDays=60`：

| 名稱 | 預設值 | 說明 |
|---|---|---|
| `logMaxSize` | `5MB` | 連線和 Caddy 訊息的檔案最大，滿了就換新的 |
| `logKeep` | `3` | 舊檔案保留幾份，`0` 是不刪除 |
| `historyKeep` | `50` | 變更紀錄保留幾筆，`0` 是不刪除 |
| `statsDays` | `30` | 統計保留幾天，最多 365 |
| `statsPaths` | `100` | 統計裡每個網域最多幾個路徑，最多 500 |
| `eventMaxSize` | `1MB` | 事件的檔案最大 |
| `eventKeep` | `3` | 事件的舊檔案保留幾份，`0` 是不刪除 |

改 `logMaxSize` 和 `logKeep` 時，Caddy 會重新啟動一次，網站中斷不到 1 秒。

「進階 → 記錄檔」也可以改伺服器 log 保留幾次、每次最大多少，預設是 5 次和 5 MB。

伺服器和專案的事件由 `devdomain-host` 另外存，大小在 `host\projects.json` 的 `eventSize` 和 `eventKeep`，預設也是 `1MB` 和 `3`，`-1` 是不刪除。要先執行 `.\devdomain down` 再改。

## 儲存空間

左下角「設定」的「儲存空間」列出每一種資料用了多少、從什麼時候開始、現在設定留多久，用最多的在最上面。點寫著留多久的那幾個字，就直接到那個設定。有記錄的完整內容、連線記錄、Caddy 訊息、伺服器 log、信件、事件、變更紀錄、壓力測試結果和統計。

- **清除**：選 1 天、7 天、30 天以前的，或全部。會先寫出要刪掉多少，按「刪除」才真的刪。執行中的伺服器 log 和現在的設定不會動到。
- **可以一直留著**：這些資料大多可以選「不刪除」，會一直占用磁碟，要記得回來清。
- **磁碟剩不到 5 GB 時**，每一頁最上面會提醒，寫出用最多的是哪一種，旁邊就能清。大小在同一頁改，`0` 是不提醒。用指令是 `.\devdomain settings diskWarn=10GB`。

在 Windows 和 macOS 上，container 的資料放在一個虛擬磁碟裡。清掉 container 裡的資料，空出來的地方 DevDomain 會再拿來用，這台電腦的剩餘空間不會馬上變多。這台電腦的空間不夠時，先清「伺服器 log」，清了馬上就會變多。

## Port 轉送

![一筆資料庫的轉送：目前幾條連線、目標正不正常、最近是誰連的](docs/images/ports.webp)

把這台電腦的一個 port 接到別的地方。資料庫、Redis、MQTT 這些不是網站的也可以，TCP 和 UDP 都行。

例如測試環境的資料庫在 `db.internal:5432`。按左下角的「Port 轉送」，再按「新增」，「本機 port」填 `5433`，「目標」填 `db.internal:5432`。之後工具和程式都連 `localhost:5433` 就好。

- **同一個 port 可以存好幾筆**，例如測試和正式的資料庫都用 `5433`。同時只有一筆能開著，在另一筆按「恢復」，會問要不要「切換」。
- **填了兩個以上的目標**，連不到的會換下一個。負載平衡、比重、停用和順序都跟[網域的目標](#好幾個目標)一樣。
- **點進去**看得到目標連不連得到、現在有幾條連線、最近的連線是誰連的、為什麼結束。
- **port 被佔住時**會說是哪個程式，對方放掉之後會自動恢復。

「進階」還有這些：

| 想做什麼 | 改哪裡 |
|---|---|
| 雲端的資料庫只收加密的連線 | 「使用 TLS 連線到目標」。PostgreSQL 要選「PostgreSQL 模式」 |
| 讓程式用加密的方式連，例如 `rediss://` | 「接收 TLS 連線」。用的是 DevDomain 的憑證 |
| 目標在公司裡，要先登入一台主機才連得到 | 「透過 SSH 主機」填 `me@bastion.example.com`。用這台電腦的 `ssh` 和金鑰，斷線會自己重連 |
| 試網路很慢的時候 | 「模擬延遲」，例如 200 毫秒 |
| 只讓某些來源連 | 「允許的來源 IP」 |
| 目標要知道真正的來源 | 「傳送來源 IP」（PROXY protocol） |

「暫停全部網域」不會動到轉送。

## 信件

![「信件」左邊是收到的信，右邊是信的內容](docs/images/mail.webp)

開發中的程式寄出的信（註冊、忘記密碼）會留在這台電腦，不會真的寄出去。

按左下角的「信件」，再按「開始收信」，程式寄信的設定改成這樣，帳號密碼不用填：

```
SMTP_HOST=localhost
SMTP_PORT=1025
```

- **看得到網頁、純文字和原始內容**，附件可以下載，連結可以點。外面的圖片要按「載入圖片」才會載入。
- **程式在 container 裡的話**，主機不能填 `localhost`，要填的位址寫在「信件」的「設定」。
- **程式一定要加密才肯寄**，或寄信時說憑證不對，看「設定」的「支援加密（STARTTLS）」，預設是關的。
- 預設保留最新的 200 封，可以改成「不刪除」。收到時不跳通知。都在「設定」改。

## 異常通知

伺服器在背景自己停掉時，可以送訊息到 Slack、Microsoft Teams、Discord，或你自己的網址。預設不通知。

1. 先拿到網址：
   - Slack：在 [api.slack.com/apps](https://api.slack.com/apps) 建立 app，打開 Incoming Webhooks。
   - Microsoft Teams：在 Workflows 找 Send webhook alerts to a channel。以前的 Office 365 connector 在 2026 年 5 月停用了，不能用。
   - Discord：在頻道設定的整合建立 webhook。
2. 在「設定」的「通知」選送到哪裡，貼上網址，按「傳送測試」。
3. 收到之後按「儲存」。

會通知「伺服器異常停止」「伺服器啟動失敗」「Caddy 停止」和「磁碟空間不足」。0.27 以前就設定好通知的，「磁碟空間不足」要自己勾。有好幾個目標的網域，可以再勾「目標無法連線」和「目標恢復」。大約 5 秒內送出去。

| 名稱 | 預設值 | 說明 |
|---|---|---|
| `alertTo` | 空白 | `slack`、`teams`、`discord` 或 `json`（自己的網址） |
| `alertUrl` | 空白 | 網址。要用 `https`，只有 `localhost` 可以用 `http` |
| `alertOn` | `crash,fail,caddy` | 哪些事要通知，可以再加 `down`、`up` |
| `alertGroup` | `5m` | 一樣的事多久合成一則，最多 `24h`。`0s` 是每次都送 |
| `alertTries` | `5` | 送不出去時最多試幾次，最多 10。都失敗時記在「事件」裡 |

也可以用指令改，例如 `.\devdomain settings alertGroup=10m`。

送到自己的網址時，內容像這樣。標頭另外帶 [CloudEvents](https://cloudevents.io/) 的 `ce-id`、`ce-type`、`ce-source` 和 `ce-time`：

```json
{
  "text": "shop 的 api 異常停止（結束代碼 1）",
  "events": [
    {"at": "2026-12-30T10:20:30+08:00", "kind": "crash", "text": "shop 的 api 異常停止（結束代碼 1）", "count": 1, "project": "k3f9"}
  ]
}
```

DevDomain 停著的時候發生的事不會補送。用公司的 proxy 上網時，照 `DEVDOMAIN_PROXY` 送。

## 手機預覽

在專案或網域的「更多操作」按「手機預覽」（container 的頁面上直接就有），選多久之後關掉，再用手機掃 QR code。手機要跟這台電腦在同一個網路。

- **前端和後端一起分享**：頁面裡的 `localhost:5000` 和 `https://api.shop.localhost` 會換成手機連得到的網址，登入和熱更新都會動。
- **沒有連結的人看不到**：網址裡有一段猜不到的字。同一個網路的人掃到這個 port，也看不出是哪個專案。
- **時間到自己關掉**：預設 1 小時，最長 24 小時，也可以按「停止分享」。正在看的會馬上斷線。電腦重開、DevDomain 更新之後要重新分享。
- **一次最多 30 個網域，一個連結最多記住 200 台裝置**：這兩個上限是 `host\projects.json` 的 `shareDomains` 和 `shareDevices`，改之前要先執行 `.\devdomain down`。
- **只開在你選的那個網路**：電腦同時接著 VPN 時，不會連那邊一起開。

第一次用的時候，系統可能會問要不要讓 `devdomain-host` 接受連線，選允許就好。公司的電腦要問過管理的人。

手機上是 http，所以相機、定位、Service Worker 這些一定要 https 的功能不能用。登入服務通常只認登記過的網址，從手機上可能登入不了。

只分享一個網域，頁面卻會用到別的網域時，用指令一起分享：

```powershell
.\devdomain share shop.test api.test
```

## 密碼和登入

**管理畫面的密碼**

在「設定」的「密碼」設定，預設沒有。設了之後，打開管理畫面要先登入，7 天後再登入一次。指令不用密碼。

- 忘記的話，執行 `.\devdomain password`，會換一個新的並印出來。只用 `docker run` 開的，執行 `docker exec devdomain devdomain password`。
- 連續輸入錯誤時，每次要等更久，最長 1 分鐘。
- AI 工具和 Prometheus 不會登入，要用 token。按「產生 token」，下面會列出每一種工具的接法。Prometheus 是在設定裡加 `authorization: { credentials: dd_… }`。token 只能查專案、開關伺服器和讀統計，不能改設定。

**打開網站之前先登入**

在網域「設定」的「進階」的「登入」，可以用帳號密碼，或先問過登入服務。每個請求都會先問，登入服務回答 2xx 才放行。

| 欄位 | [Authelia](https://www.authelia.com/integration/proxies/caddy/) | [oauth2-proxy](https://oauth2-proxy.github.io/oauth2-proxy/configuration/integrations/caddy/) |
|---|---|---|
| 登入服務 | `http://localhost:9091/api/authz/forward-auth` | `http://localhost:4180/oauth2/auth` |
| 帶給目標的標頭 | `Remote-User`、`Remote-Email` | `X-Auth-Request-User`、`X-Auth-Request-Email` |
| 不用問的路徑 | 不用填 | `/oauth2/*` |
| 沒登入時轉去 | 不用填 | `/oauth2/sign_in?rd={url}` |

oauth2-proxy 還要加一條路徑規則，把 `/oauth2` 接到 `localhost:4180`。標頭是登入服務說的那個人，瀏覽器自己帶的會先拿掉。登入服務沒有回應時不會放行。

## 憑證

**簽一張給別的程式用**

資料庫、訊息佇列這些自己收 TLS 的程式，在「設定」的「憑證」最下面填名稱，按「簽發並下載」，拿到的 zip 裡有憑證、私鑰和根憑證。這台電腦信任 DevDomain 的憑證之後，也會信任這一張。

只能簽 `.localhost`、`.test`、`.internal`、`.home.arpa` 結尾的網域，和這台電腦的 IP。私鑰只給這一次，弄丟了再簽一張。

**用自己的憑證**

在網域「設定」的「進階 → 連線」按「使用自訂憑證」，選憑證和私鑰的檔案，或把內容貼上。要 PEM 格式，而且要包含這個網域。剩 14 天到期時，會在「總覽」和網域的「設定」提醒。

## 壓力測試

![壓力測試的結果：每秒請求數、平均、P95、錯誤的比例，跟上一次比，還有回應時間的分布](docs/images/bench.webp)

想知道改完程式快了多少、好幾個人同時用撐不撐得住，打開專案或網域的「壓力測試」，填路徑後開始。

- **看得到**每秒請求數、平均、P95、錯誤的比例，還有回應時間的分布。
- **改完再按一次**，會跟上一次同樣的量法比，寫快了還是慢了多少。也可以自己選要跟哪一次比。差不到一成算「相近」，同樣的程式量兩次本來就會差一點。
- **「同時連線數」**每個人收到回應才送下一次。「進階 → 請求數」的「固定每秒請求數」不等回應，伺服器卡住的時間也算得出來，來不及送的會說有幾次。
- **只能量自己的網域。** 會接到公開網站的、設了帳號密碼的不能量，伺服器沒有在跑的也不行，都會說原因。
- **不留痕跡**：量的請求不會寫進「記錄」和「統計」，「記錄完整內容」不會記，「複製請求」也不會多送一份。
- **用 GET 以外的方法時會真的送出去**，例如 POST 會新增很多筆資料。

量的程式和你的伺服器用的是同一台電腦，數字適合拿來比較，不代表正式環境撐得住多少。用指令也可以，不寫網域會列出最近量過的：

```
.\devdomain bench shop /api/orders -c 10 -t 10s
```

`-n 200` 是送幾次就停，`-r 100` 是固定每秒送幾次，`-X POST --data '{"name":"apple"}'` 是換方法和送內容。

上限在「設定」的「進階 → 壓力測試」改，或用指令，例如 `.\devdomain settings benchClients=100`：

| 名稱 | 預設值 | 說明 |
|---|---|---|
| `benchClients` | `50` | 同時連線數的上限，最多 500 |
| `benchTime` | `1m` | 最久量多久。留空是不限時間，會量到你按「停止」 |
| `benchTimeout` | `10s` | 一次最多等多久，最久 `5m` |
| `benchKeep` | `10` | 每個網域留最近幾次，`0` 是不刪除 |

## 兩種版本

| | 有介面的版本 | cmd 版 |
|---|---|---|
| 啟動 | `.\devdomain up` | `.\devdomain up --cmd` |
| 操作 | 網頁和指令都可以 | 只用指令 |
| 記錄 | 四個分類都有 | 用指令看。沒有 Caddy 啟動、停掉的事件，也沒有 `/metrics` |
| 通知 | 有 | 沒有 |
| 記憶體 | 約 20 MB | 約 17 MB |

記憶體是在 Windows 的 Podman 上量的，沒有連線的時候。`devdomain-host` 在你的電腦上另外用約 20 MB，從它啟動的伺服器每個再多約 11 MB。兩種版本用同一份設定，隨時可以切換。

cmd 版不能記錄完整內容，[假回應、模擬網路和其他](#假回應模擬網路和其他)也沒有作用。設定會留著，換回有介面的版本就恢復。`.\devdomain check` 會列出有哪些。

## 指令

```powershell
.\devdomain up                         # 啟動
.\devdomain down                       # 關掉，設定會留著
.\devdomain open                       # 打開管理畫面
.\devdomain trust                      # 讓這台電腦信任憑證
.\devdomain add shop 5173              # 新增網域
.\devdomain rule shop /api 5000        # /api 轉到另一個伺服器
.\devdomain rule shop /api 5001 --when "header X-Version is 2" # 有條件的，可以加 --rewrite /v2
.\devdomain target shop                # 看每個目標現在怎樣
.\devdomain target shop 5174 off       # 停用其中一個。on 是啟用，寫數字是改比重
.\devdomain list                       # 列出網域，看目標連不連得到
.\devdomain pause shop                 # 暫停一個網域，不寫網域就是全部
.\devdomain start shop                 # 啟動
.\devdomain edit shop                  # 列出這個網域可以改的參數
.\devdomain edit shop compress=off     # 修改參數
.\devdomain save shop                  # 把 shop 的網域存起來，才能用 edit 改
.\devdomain logs shop -f               # 持續看連線記錄
.\devdomain logs export shop -o a.log  # 匯出連線記錄，格式和條件看「記錄」
.\devdomain stats shop                 # 看次數、錯誤和速度，不寫網域就是全部
.\devdomain events -f                  # 持續看發生了什麼事、是誰做的
.\devdomain port                       # 列出 port 轉送
.\devdomain port add 5433 db.internal:5432  # 連 localhost:5433 就會到 db.internal:5432
.\devdomain port show 5433             # 看目標連不連得到、最近的連線
.\devdomain port edit 5433             # 列出這一筆可以改的參數
.\devdomain port pause 5433            # 暫停。start 是恢復，rm 是刪除
.\devdomain mail on                    # 開始收信。off 是停止
.\devdomain mail                       # 列出收到的信
.\devdomain mail show 12               # 看第 12 封，加 --raw 看原始內容
.\devdomain bench shop /api -c 10 -t 10s  # 壓力測試：每秒幾次、花多久，並跟上一次比
.\devdomain server                     # 列出自動偵測的專案
.\devdomain server start shop          # 啟動，等到打得開才結束。失敗會印出原因
.\devdomain server start shop fix-cart # 啟動 fix-cart 這個分支，加 --use 會切換過去
.\devdomain server stop shop           # 停掉
.\devdomain server stop --all          # 停掉全部從 DevDomain 啟動的
.\devdomain server restart shop        # 重新啟動
.\devdomain server logs shop -f        # 持續看伺服器印出來的內容
.\devdomain server use shop fix-cart   # 切換到 fix-cart，不寫分支就是主資料夾
.\devdomain server add C:\work\shop    # 把資料夾加進清單，就能從 DevDomain 啟動
.\devdomain server edit shop           # 列出這個專案可以改的參數
.\devdomain server edit shop wake=on idle=30m # 打開網址時自動啟動，30 分鐘沒有人用就停掉
.\devdomain server rm shop             # 從清單移除沒有在跑的專案
.\devdomain group                      # 列出群組和啟動順序
.\devdomain group start my-site        # 照順序啟動群組。stop 是停止
.\devdomain group set my-site container:db api.shop shop # 一個參數是一步，同一步用逗號分開。compose 專案或 container 前面加 container:。rm 是刪除
.\devdomain container                  # 列出 container
.\devdomain container start shop-db    # 啟動 container，也可以用 stop、restart、logs。rm 是刪除停掉的
.\devdomain container add .\Dockerfile name=shop-web port=3000 # 從 compose 檔或 Dockerfile 建立。build 是重新建置
.\devdomain run npm run dev            # 在目前的終端機啟動，並接上專案
.\devdomain check                      # 檢查每個目標，說明怎麼修
.\devdomain history                    # 變更紀錄
.\devdomain restore 2                  # 還原到第 2 筆
.\devdomain share shop                 # 手機預覽，印出 QR code。加 --for 30m 改時間
.\devdomain share off                  # 停止分享，不寫名稱就是全部
.\devdomain password                   # 重設管理畫面的密碼。off 是拿掉，token 是給 AI 工具用的
.\devdomain cert new db.test -o db.pem # 簽一張憑證給別的程式用
.\devdomain upgrade                    # 更新 DevDomain，加 --check 只看有沒有新版
.\devdomain doctor                     # 檢查哪裡有問題，說明怎麼修
.\devdomain help                       # 全部的指令
```

`server` 的 `start`、`stop`、`restart`、`logs`、`rm` 加上 `--only api`，只處理其中一個伺服器。

`custom` 可以直接寫 Caddyfile 語法。內容很多行時，從檔案送進去：

```powershell
Get-Content extra.txt | .\devdomain edit shop custom=-
```

## 更新

每天檢查一次 DevDomain 和 Caddy 有沒有新版。有的話每一頁上面都會說，按「更新」才會換。版本、更新內容和檢查的間隔都在「設定」的「版本」。

**DevDomain**

- 按「更新」會先問一次，並列出會重新啟動的伺服器。網域會中斷幾秒，從 DevDomain 啟動的伺服器會自己再開起來。右下角圖示的清單，和指令 `.\devdomain upgrade` 也能更新。
- 新版會先在背景下載好。不想要的話，在「版本」關掉「自動下載新版」。
- 換上之前會備份設定和專案清單，放在 `host\update`。新版起不來時，會自動換回原本的版本。
- 用 git 複製下來的資料夾不會自己更新，要用 `git pull`。

**Caddy**

- 第一次啟動會用當時最新的穩定版。用指令更新的話是 `.\devdomain update` 和 `.\devdomain update apply`。
- 更新前會先核對官方的檢查碼，再用新版檢查目前的設定。新版起不來時，會自動換回原本的版本。

## 換 port 和其他環境設定

80、443 或 8900 被別的程式佔用時，把 `.env.example` 複製成 `.env`，改掉裡面的值，再執行一次 `.\devdomain up`。

| 名稱 | 預設值 | 說明 |
|---|---|---|
| `DEVDOMAIN_HTTP_PORT` | `80` | http 的 port |
| `DEVDOMAIN_HTTPS_PORT` | `443` | https 的 port。改掉之後網址要帶 port，例如 `https://shop.localhost:8443` |
| `DEVDOMAIN_UI_PORT` | `8900` | 管理畫面的 port |
| `DEVDOMAIN_HOST_PORT` | `8901` | `devdomain-host` 的 port。這個程式在你的電腦上跑，負責認出你開的伺服器 |
| `DEVDOMAIN_HOST` | 自動偵測 | container 連回這台電腦的位址 |
| `DEVDOMAIN_LANG` | 跟著系統 | 指令和安裝程式的語言，例如 `zh-TW`、`en`。管理畫面的語言在畫面上選 |
| `DEVDOMAIN_PROXY` | 不使用 | 下載 Caddy 和 DevDomain 新版時走的 proxy |
| `DEVDOMAIN_IMAGE` | `ghcr.io/mukula1221/devdomain` | 從別的地方下載 image，例如公司自己的倉庫。版本號會自己加在後面 |
| `DEVDOMAIN_MCP_WAIT` | `90s` | AI 工具啟動伺服器時最多等多久，超過就先回答「還在啟動」 |
| `DEVDOMAIN_MCP_MAX_TEXT` | `20000` | AI 工具看 log、連線記錄和事件時，一次最多給幾個字 |
| `DEVDOMAIN_SITES_MAX` | `500` | 網域頁列出 sites 資料夾時，最多列幾個資料夾 |
| `DEVDOMAIN_SITES_DEPTH` | `3` | sites 資料夾往下最多看幾層，`3` 代表第 3 層以內 |
| `DEVDOMAIN_REACH_TTL` | `4s` | 網域連得到不到的結果，多久內不重新檢查，可填 `1s` 到 `1m` |

同時裝了 Docker 和 Podman 時，可以用環境變數 `DEVDOMAIN_ENGINE` 指定要用哪一個。

## 資料放在哪裡

| 資料 | 位置 |
|---|---|
| 設定、變更紀錄、憑證、下載的 Caddy、連線記錄、錄到的完整內容、統計、網域的事件 | Docker 或 Podman 的 volume，名稱是 `devdomain_data` |
| 沒有 `devdomain-host` 時要打開的資料夾 | 放進這個資料夾裡的 `sites` |
| `devdomain-host`、專案的設定、伺服器 log、伺服器的事件、收到的信 | 這個資料夾裡的 `host` |
| 更新時的備份和過程 | 這個資料夾裡的 `host\update` |

**volume 裡有根憑證的私鑰。** 拿到私鑰的人，可以偽造你的電腦會信任的網站。錄到的完整內容也在裡面，可能有密碼和 cookie。所以不要把 volume 給別人。「匯出設定」的檔案可以分享，裡面沒有私鑰、登入密碼、標頭裡的 token、資料夾的位置和「container 連線到本機的位址」。自己寫的 Caddyfile 指令會照原樣匯出，有寫密碼的話要先刪掉。標頭裡的 token 是看名稱和內容判斷的，例如 `X-Auth`，看不出來的會照原樣匯出。port 轉送的目標和 SSH 主機也會匯出，不想讓別人知道的話要先刪掉。

備份或搬到另一台電腦：

```powershell
.\devdomain export backup.json
.\devdomain import backup.json        # 整份換掉
.\devdomain import --add backup.json  # 只加進沒有的，原本的不動
```

已經有 nginx 或 Caddy 的設定檔時，不用一個一個重新填。在「設定」的「備份」按「匯入設定」，或用指令：

```powershell
.\devdomain import --from nginx C:\work\shop\nginx.conf
.\devdomain import --from caddy C:\work\shop\Caddyfile
```

會先列出找到哪些網域、每個接到哪裡、哪幾行沒有加進來，看過再決定要不要加。`shop.example.com` 這種真的網域，會換成 `shop.localhost`，可以改。接到資料夾和需要密碼的會先暫停。

搬到另一台電腦時，登入密碼和標頭裡的 token 要重新填。少了這些的網域會先暫停，在「設定」填好再啟動。接到專案的網域，專案要重新選一次。port 轉送也會先暫停，看過接到哪裡再按「恢復」。「container 連線到本機的位址」不會被匯入的檔案改掉。

## 移除

1. 在「Containers」頁刪掉從 DevDomain 建立、之後用不到的 container。要連資料一起刪的話，刪除時勾選它的 volume。這些是你的資料，移除 DevDomain 時會留著。
2. 確認 Docker 或 Podman 開著，再開始移除。

   - **Windows**：雙擊 `uninstall.cmd`。
   - **macOS 和 Linux**：執行 `./devdomain.sh uninstall`。

   會先問一次，輸入 `y`。Windows 接著問要不要刪除憑證，按「是」。按「否」會停在這裡，重新執行一次就好。

3. 刪掉 DevDomain 的資料夾。自己放進 `sites` 的檔案也在裡面，要留的先搬走。
4. 接過 AI 工具的話，在那個工具裡移除 `devdomain`。Claude Code 是 `claude mcp remove --scope user devdomain`。

| 會移除 | 會留著 |
|---|---|
| 設定、變更紀錄、連線記錄、錄到的完整內容、統計和憑證 | 專案的檔案，包含啟動新分支時複製過去的 `.env` 和裝好的套件 |
| 專案清單、伺服器 log、收到的信 | 從 DevDomain 建立的 container，和它的 image、volume |
| DevDomain 的 container 和 image | 匯出或下載的檔案 |
| 開始功能表的捷徑、登入 Windows 時開啟、`devdomain` 指令 | 自己加進 hosts 檔的內容 |
| 這台電腦對憑證的信任 | 自己匯入 Firefox 的憑證，名稱開頭是 `DevDomain Local CA` |

[只用 container](#只用-container) 的話，沒有移除程式，執行這三行：

```sh
docker rm -f devdomain
docker volume rm devdomain_data
docker rmi ghcr.io/mukula1221/devdomain
```

## 常見問題

**打開網域還是有憑證警告。** 把瀏覽器全部關掉再打開。Firefox 要 120 版以上，才會使用系統的憑證清單（[說明](https://support.mozilla.org/en-US/kb/automatically-trust-third-party-certificates)）。

**公司的電腦可以用嗎？** 信任憑證會在你的帳號底下加一張根憑證。公司可能會監控或禁止，先確認政策再做。沒有信任憑證也能用，只是瀏覽器會跳警告。

**改用別的分支時說 port 被佔住。** 伺服器只開在 `127.0.0.1` 時，DevDomain 接不過來，要先停掉佔住的那一份。「總覽」和「狀態」都有「停止佔用的程式」可以按。

**按「啟動」說還沒安裝套件。** 新的 worktree 沒有 `node_modules`，照說明在那個資料夾執行一次，再按「重試」。不想每次自己裝的話，在專案的「設定」勾選「缺少時自動安裝」，[說明在這裡](#準備新的分支)。

**按「啟動」說這個專案要某個版本。** 這台電腦沒有專案要的 SDK 或 Node。照說明裝好，再按「重試」。想用現在的版本試試看的話，用 `devdomain run` 開，或把 `.nvmrc`、`global.json` 改成你有的版本。

**從 DevDomain 啟動之後，Visual Studio 說 port 被佔用。** 平常的 port 已經由 DevDomain 拿著。先在畫面上按「停止」，再從 Visual Studio 開。

**啟動的時候卡住，log 停在一個問題。** 需要在終端機回答問題的指令，改用 `devdomain run`。

**分支的網址不能登入。** 登入服務通常只認登記過的網址。先按那個分支的「改用這個分支」，再從平常的網址登入。

**用瀏覽器登入的指令工具，登入失敗或一直等。** 有些工具只接一次連線，登入超過 3 秒的話，會先被 DevDomain 連走。先執行 `.\devdomain down`，把 `host\projects.json` 裡的 `"askAfter": "3s"` 改成 `"askAfter": "1m"`，再執行 `.\devdomain up`。

**關掉 DevDomain 之後伺服器也停了。** 要用 `.\devdomain down` 關。從工作管理員強制結束 `devdomain-host`，有些伺服器會因為連線突然中斷而停掉。

**自己新增的網域可以不用 `.localhost` 結尾嗎？** 可以，例如 `shop.test`。但是要自己加進 hosts 檔，而且需要系統管理員權限。填網域的地方會給可以複製的指令。

**Safari 打不開 `.localhost`。** macOS 26 之前的 Safari 不一定認得（[WebKit 的討論](https://bugs.webkit.org/show_bug.cgi?id=160504)）。在 `/etc/hosts` 加一行 `127.0.0.1 shop.localhost`，或是改用 Chrome、Firefox。

**用 `curl` 連會出錯。** Windows 內建的 `curl` 會去查憑證有沒有被撤銷，但是自己簽的憑證查不到。加上 `--ssl-no-revoke` 就可以。

**電腦重開機之後，網域打不開，圖示也不見了。** 先開 Docker 或 Podman（Podman 用 `podman machine start`），再從開始功能表打開「DevDomain」，或執行 `.\devdomain up`。設定和憑證都還在。伺服器要再按一次「啟動」，或打開[恢復上次的伺服器](#恢復上次的伺服器)。那裡也可以選登入 Windows 時自己打開。

**Node 程式找不到 `api.localhost`。** 認得 `.localhost` 的是瀏覽器，不是 Windows。在 Windows 上，Node 程式要連本機網域的話，要在 hosts 檔加一行 `127.0.0.1 api.localhost`，需要系統管理員權限。比較簡單的做法是讓程式直接連 `http://localhost:5000`。

**Node 程式連本機網域出現憑證錯誤。** 舊版的 Node 不看系統的憑證清單。啟動時加上 `--use-system-ca`。

**.NET 程式或 PowerShell 第一次連 `localhost` 要等 20 秒左右。** WSL 用 mirrored 網路模式時，Windows 走 IPv6 的 `::1` 連不到 container，等很久才會改試 IPv4（[WSL 開發者的說明](https://github.com/microsoft/WSL/issues/10803#issuecomment-1883712221)）。不只 DevDomain，資料庫這些別的 container 也一樣。網址改寫 `127.0.0.1` 就不用等，例如 `http://127.0.0.1:8900`。.NET 程式要連 `https://shop.localhost` 這種網域的話，執行之前把環境變數 `DOTNET_SYSTEM_NET_DISABLEIPV6` 設成 `1`。設了之後會連不到只開在 `::1` 的伺服器，Vite 常常就是這樣。.NET 10 和更早的版本認不得 `.localhost`，要先照上面 Node 的做法改 hosts 檔。瀏覽器只會慢 0.3 秒，而且只有第一次連線。

**伺服器說不認得這個網域。** 自己新增的網域，在「設定」的「進階 → 連線」把「傳給目標的 Host」改成「使用目標位址」。

**目標是另一個 container。** 讓兩個 container 在同一個 network，目標填「container 名稱:port」。

**程式寄不出信。** 先看「信件」有沒有寫「收信中」。程式說憑證不對的話，把「信件」的「設定」裡的「支援加密（STARTTLS）」關掉。

**Port 轉送說這台電腦還不認得 SSH 主機。** 畫面上有一行 `ssh` 指令，在終端機執行一次，確認是對的主機，再按「重試」。只能用金鑰登入，不能打密碼。

**手機可以連嗎？** 可以，看[手機預覽](#手機預覽)。平常所有 port 都只開給這台電腦。

**手機掃了 QR code 打不開。** 先確認手機連的是同一個 Wi-Fi，不是行動網路或訪客網路。再看防火牆有沒有擋住 `devdomain-host`。電腦有好幾個網路時，換一個「網路」試試。

## 開發

```
backend/                  後端（Go）
backend/cmd/              程式進入點，devdomain 在 container 裡跑，devdomain-host 在你的電腦上跑
backend/internal/         設定、更新、網頁的 API、指令、給 AI 工具的功能
backend/internal/caddy/   跟 Caddy 有關的都在這裡：產生設定檔、控制、下載新版、意外結束時重開。其他地方只透過這裡用 Caddy
backend/internal/edge/    port 轉送和收信
backend/internal/filter/  記錄完整內容、假回應、模擬網路這些 Caddy 沒有的功能
backend/internal/host/    devdomain-host：認出伺服器、切換分支、接手 port、啟動伺服器、右下角的小圖示
backend/internal/webui/   把編好的網頁包進執行檔
backend/lang/             後端訊息的翻譯，一種語言一個檔
backend/pages/            「已暫停」「沒有回應」這類提示頁
frontend/                 前端，網頁介面（React）
frontend/lang/            網頁的翻譯，一種語言一個檔
scripts/                  Windows 指令的實際內容
tools/                    檢查版本號和翻譯、打包、產生 Release 的說明和更新用的說明檔
test/                     對真的 container 跑的整體測試，image 的測試，還有 Windows 和 Linux 的指令入口、憑證、podman
docs/superpowers/         設計文件和實作計畫
```

單元測試會啟動真的 Caddy，所以在 container 裡跑：

```powershell
podman build -t devdomain-dev -f test/Dockerfile .
podman run --rm -v "${PWD}:/src" devdomain-dev go test ./...
npm --prefix frontend test
```

`backend/internal/host` 有些部分只有 Windows 才跑得到，要編成 Windows 的測試執行檔再執行：

```powershell
podman run --rm -e GOOS=windows -v "${PWD}:/src" devdomain-dev go test -c -o ../host/gate.test.exe ./internal/host/gate
.\host\gate.test.exe
```

整體測試用獨立的 container 和 port，不會動到正在用的那一套。需要 Node 22 以上：

```powershell
node test/e2e.mjs
```

Windows 的指令入口（`devdomain.cmd`）另外測。Docker 和加憑證的程式都換成假的，不會動到正在用的那一套：

```powershell
node test/windows.mjs
```

在 Windows 和 macOS 上，也可以確認 Linux 沒有壞掉。下面的指令會開一台獨立的 Linux，在裡面裝 Docker、啟動 DevDomain、跑整體測試，最後全部刪掉。第一次大約 5 分鐘：

```powershell
node test/linux.mjs
```

只用 `docker run` 開 image 的測試。用的是別的 port，不會動到正在用的那一套：

```powershell
node test/image.mjs ghcr.io/mukula1221/devdomain:0.29.1
```

推上 GitHub 之後，每次都會自動跑上面的測試。推 `v0.5.0` 這種標籤會自動建立 image、打包並建立 Release，步驟在 [CONTRIBUTING.md](CONTRIBUTING.md)。每一版改了什麼在 [CHANGELOG.md](CHANGELOG.md)。

改了 `frontend/public/icon.svg` 之後，Windows 用的圖示要重做：

```powershell
podman run --rm -v "${PWD}:/src" -w /src docker.io/library/alpine:3 sh backend/internal/host/tray/icon.sh
```
