[English](#security-policy)

# 資安政策

## 回報資安問題

發現可能讓別人連進來、偷看開發中的網站，或在你的電腦上執行程式的問題，請不要開公開的 issue。

請到這個專案的「Security」分頁按「Report a vulnerability」私下回報，寫明版本號、作業系統和重現步驟。

## 會修哪些版本

只修最新版。回報前請先更新，確認問題還在。

## 誰連得到

- 管理畫面、網域、背景程式都只開在 `127.0.0.1`，別台電腦連不進來。背景程式替專案接手的 port 也開在 `::1`，一樣只有這台電腦連得到。只有你按「手機預覽」的時候，會另外開 port 給同一個網路，看下面的「手機預覽」。
- 管理畫面預設不用登入，可以在「設定」設密碼。只收 `localhost`、`127.0.0.1`、`::1` 和 `devdomain.localhost` 的請求，別的網站送來的會被擋掉。
- 管理畫面能啟動程式。多人同時登入的電腦上，別的使用者打得開管理畫面，等於能用你的身分啟動程式，一定要設密碼。背景程式和開發中的伺服器還是用你的身分在跑，密碼只擋管理畫面。
- 背景程式 `devdomain-host` 的操作都要帶 token。token 在 `host/token`，第一次啟動時自動產生。
- 自己新增的網域，會請 `devdomain-host` 連到這台電腦的某個 port，或讀某個資料夾。這種請求也要帶 token，別的網站不能借它連其他 port、讀其他檔案。token 不會交給你的伺服器，也不會出現在「檢視 Caddyfile」和匯出的檔案裡。
- 接到資料夾的網域，只看得到那個資料夾裡面的，網址寫 `..` 或捷徑指到外面都出不去。點開頭的檔案和資料夾不給看，例如 `.env`、`.git`。打開「允許跨來源請求（CORS）」的話，你打開的別的網站也讀得到裡面的檔案。
- 匯入別人給的設定檔時，接到資料夾的網域會先暫停，你在「設定」確認過才會打開。
- 匯入 nginx 和 Caddy 的設定檔時，會先列出要加進什麼，包含照原樣放進去的 Caddyfile 指令，按了才加。檔案裡引用的其他檔案和環境變數都不會讀。`{env.…}` 和 `{file.…}` 執行時會讀 container 裡面的內容，不加進來。
- 管理畫面可以用檔案總管打開專案的資料夾，只能打開清單上的專案，不能指定其他位置。
- 新增專案和接到資料夾時，只收這台電腦的磁碟機上的資料夾。網路上的資料夾不會去讀，免得 Windows 把登入資訊送出去。AI 工具不能新增專案，也不能指定啟動指令。
- 打開「自動為 container 建立網域」之後，`devdomain-host` 會定時執行 `docker ps` 和 `podman ps`，只看名稱、image、port 和幾個標籤。對外開的 port 會連過去問是不是網站，資料庫常用的 port 不會連。預設不打開。沒有打開時，用到 container 的功能才會執行這兩個指令。能對 container 做什麼，寫在下面操作 container 的那一段。
- Docker 直接裝在 Linux 上時，`devdomain-host` 還會開在 Docker 的橋接網路，這台電腦的其他 container 也連得到開發中的網站。
- container 不是用 root 跑，檔案系統唯讀，也沒有任何特殊權限。
- 只用 `docker run` 開的時候，port 開給誰是由那行指令決定的。README 的指令只開給這台電腦。拿掉 `127.0.0.1:` 的話，同一個網路的人都打得開管理畫面，不要這樣寫。

## 操作 container

- 打得開管理畫面的人，可以啟動、停止、重新啟動和刪除這台電腦上的 container，看 log、開終端機，也可以從 compose 檔或 Dockerfile 建立新的。不只從 DevDomain 建立的，`docker` 和 `podman` 指令列得出來的都可以，包含 WSL 裡的。管理畫面設了密碼，就要登入才能操作。
- 實際操作的是背景程式 `devdomain-host`，用你的身分執行 `docker` 或 `podman` 指令，跟你自己在終端機執行一樣。DevDomain 的 container 沒有接上 Docker 或 Podman 的 socket，不能直接控制別的 container，要帶 token 請 `devdomain-host` 做。
- 在 DevDomain 裡不能停止、重新啟動或刪除 DevDomain 自己的 container。
- 只能刪除停掉的 container。volume 要你勾選才會一起刪，別的 container 也在用的刪不掉。
- 從 compose 檔或 Dockerfile 建立，等於允許執行檔案裡寫的指令。compose 檔還可以讓 container 讀寫這台電腦的資料夾，不要用來路不明的檔案。
- compose 檔可以引用別人的 git 網址或 OCI image。選檔案、填表單和看有哪些 image 時不會下載，按「啟動」、「套用」或「重新建置」才會，所以有引用的檔案不能新增。真的需要的話，把電腦的環境變數 `COMPOSE_EXPERIMENTAL_GIT_REMOTE` 或 `COMPOSE_EXPERIMENTAL_OCI_REMOTE` 設成 `true`，再執行 `.\devdomain down` 和 `.\devdomain up`。
- 在 Windows 上，compose 檔的 `include`、`extends`、`env_file` 和 `label_file` 引用別台電腦分享的檔案（`\\電腦\資料夾`）時，不能新增。光是讀內容就會連過去，Windows 會把登入資訊送給那台電腦。compose 檔本身就放在那台電腦的不受影響。這是用文字比對的，故意藏起來的寫法不一定擋得到，所以還是不要選來路不明的檔案。
- compose 檔的變數，只把名稱、預設值和有沒有值送到管理畫面，不會送 `.env` 裡的值。你在 DevDomain 填的值用純文字存在 `host` 資料夾，不要填密碼。
- AI 工具不能單獨啟動、停止、建立或刪除 container。專案有選一起啟動的群組時，AI 啟動專案會連群組裡的 container 一起啟動。看得到自動有網域的 container 的名稱、image、port 和網址，事件裡也有 container 的名稱。

## 手機預覽

- 平常不會開。按「開始分享」之後，才在你選的那一個位址開 port，不會開在 `0.0.0.0`。只列得出家裡和公司用的位址，不會列出網際網路上的。
- 連結裡有一段 128 bit 的隨機文字，打開之後換成 cookie。沒有 cookie 的請求看不到任何內容，也不會送到你的伺服器，只看得到一行說明，叫他在電腦上重新分享。
- 一個 port 只到得了一個網域，不管請求裡寫什麼。管理畫面和 `devdomain.localhost` 不能分享，也不能借這個 port 連到別的 port。
- 手機跟電腦之間是 http，沒有加密。同一個網路的人有辦法攔截連線的話，看得到內容和 cookie。不要在不信任的網路（例如咖啡店的 Wi-Fi）分享，也不要用真的帳號密碼登入。
- 時間到、按停止、背景程式停掉、更新 DevDomain 或電腦重開時會關掉，正在看的也馬上斷線。分享只放在記憶體，不會自己恢復。
- 拿到連結的人，在分享結束之前都打得開。連結不會出現在事件、log、匯出的檔案和給 AI 工具的內容裡。
- AI 工具不能開始分享。

## 管理畫面的密碼

- 設了之後，管理畫面的每一個功能、`/mcp` 和 `/metrics` 都要登入或帶 token。不用登入的只有網頁本身的程式、根憑證（沒有私鑰）和安裝用的腳本，裡面沒有你的資料。
- 密碼用 PBKDF2-HMAC-SHA256 算 600,000 次之後才存，登入的 cookie 和 token 只存雜湊。都在 volume `devdomain_data` 的 `login.json`，匯出的檔案、變更紀錄、事件和 log 裡都沒有。
- cookie 是 `HttpOnly` 和 `SameSite=Strict`，7 天後失效。改密碼、登出之後，舊的 cookie 馬上不能用。
- 連續輸入錯誤 3 次之後，每次要多等一倍，最長 1 分鐘。container 分不出是誰在試，所以等的時候密碼對了也不收，已經登入的不受影響。
- 給程式用的 token 只能用在 `/mcp` 和 `/metrics`，不能看或改設定。
- 指令不用密碼。能執行 `docker exec` 的人本來就拿得到全部的資料。
- 瀏覽器的 cookie 不分 port，所以你打開的 `http://localhost:3000` 這種網站，伺服器也會收到管理畫面的 cookie。不要執行不信任的程式。
- 換回沒有這個功能的舊版時，管理畫面就不用密碼了。

## 登入服務

- 網域設了登入服務之後，每個請求都先問過，回答 2xx 才放行。登入服務沒有回應、回錯誤時都不放行。自訂指令、假回應和快取都在這之後，沒登入的人看不到。
- 每個請求的 cookie 和標頭都會送到登入服務，不會送內容。
- 「轉送給目標的標頭」一律先拿掉瀏覽器自己帶的，不用問的路徑也一樣，免得有人假裝成別的使用者。目標會看的標頭都要列在這裡，沒有列的不會拿掉。
- 只擋得住從網域連進來的。直接連 `http://localhost:3000` 不會經過登入服務。
- 匯入別人給的設定檔時，登入服務跟現在不一樣的網域會先暫停，免得你的 cookie 送到他的主機。

## 自己更新

- 按了「更新」或執行 `devdomain upgrade` 才會換上新版。「自動下載新版」只會先把檔案放在 `host/update`，不會執行。
- 新版只從這個專案的 GitHub Release 下載，並核對一起發布的 SHA-256 檢查碼。image 用那次發布的檢查碼下載，不會拿到別的內容。
- 檢查碼跟檔案放在同一個地方，所以擋得住下載出錯，擋不住有人偷了這個專案的 GitHub 帳號。想自己確認是不是這個專案打包的，照 Release 說明裡的 `gh attestation verify` 做。發布之後，Release 上的檔案不能再換。
- 用 `DEVDOMAIN_IMAGE` 指定別的 image 來源時，不會核對檢查碼，照那個來源給的用。

## 記錄了什麼

- 每一筆連線會記時間、網址、狀態碼、大小、花多久、接到哪個目標和分支、從哪裡連來、瀏覽器、來源頁、回應的類型和出錯的原因。網域設了帳號密碼的話，也會記是哪個帳號。
- 檔案裡不記其他標頭和內容，所以 cookie、登入的 token 和表單的內容不會留在檔案裡。網址會照原樣記，`?` 後面有密碼或 token 的話會留在檔案裡。
- 事件會記伺服器什麼時候啟動和停掉、改了哪個網域，和是從網頁、指令還是哪個 AI 工具做的。
- 連線記錄、統計和網域的事件存在 volume `devdomain_data`，伺服器的事件存在 `host`。都只留在這台電腦，滿了會刪掉最舊的，也可以在「記錄」按「清除」。
- 匯出時，有固定格式的密碼、token 和個資會先遮掉。姓名、地址這種沒有固定格式的遮不掉。取消勾選「遮蔽機敏資料」，或在指令加 `--raw`，匯出的就是原本的內容，給別人之前先看過。
- `/metrics` 只收這台電腦的請求。管理畫面有設密碼的話，要登入或帶 token。裡面有網域的名稱、次數、花費和大小，沒有網址。
- 壓力測試的請求不寫進連線記錄。DevDomain 用一個只有這台電腦知道的記號認出這種請求，其他網站或程式加了同樣的標頭也沒有用，照樣會記。量過的結果只留網址和數字，網址裡的密碼和 token 會先遮掉。
- 壓力測試只會送到這台電腦和同一個網路裡的伺服器。接到公開網站的網域不能量，免得對別人的網站送很多請求。
- 專案的回應，和有用到「記錄完整內容」、「假回應」這些功能的網域，有一個標頭 `X-DevDomain-Served`，寫是哪個 port 和分支回的。打得開網域的人就看得到。

## 記下的請求內容

- 「記錄完整內容」平常是關的，打開之後會自己關掉，預設是 1 小時。內容裡有 cookie、密碼和 token，會存在 volume `devdomain_data` 的 `captures` 資料夾，只有 DevDomain 的帳號讀得到，沒有加密。
- 錄到的內容預設 7 天後刪掉，最多晚 12 小時。可以在「設定」改短，也可以選不刪除。按「清除」會真的從檔案拿掉。
- 換回 0.27 以前的版本之前，先按「清除」。舊版不認得這些檔案，不會列出來，也不會刪掉。
- 打得開管理畫面的人都看得到記下的內容。畫面上先遮掉標頭裡的 cookie 和 token，內容裡的密碼不會遮。
- 記下的網頁和程式在管理畫面只會顯示成文字，或當成檔案下載，不會執行。
- 「重新送出」只能送到你自己的網域，不能借它連到別的地方。
- 匯出成 HAR 時會帶記下的內容。勾選「遮蔽機敏資料」時，cookie 和登入用的標頭整個遮掉，不是文字的內容不放進去，其他的只遮得到有固定格式的。
- 「複製請求」會把每個請求連同 cookie 送到你填的地方。匯入別人給的設定檔時，這一項會先關掉。
- 「快取」預設不存帶 cookie 或登入資訊的請求。打開「快取登入後的內容」時，每個人分開存。
- 「假回應」標頭裡的 token，匯出設定時會拿掉。

## Port 轉送和信件

- 兩個都預設沒有。自己新增轉送、按「開始收信」之後，才會開 port，一樣只開在 `127.0.0.1` 和 `::1`。
- 轉送開著的時候，這台電腦上的任何程式都連得到目標，跟目標開在這台電腦上一樣。要不要登入由目標決定。
- DevDomain 不看也不記轉送的內容，只記時間、來源、目標、資料量和為什麼結束，而且只放在記憶體。
- 透過 SSH 時用這台電腦的 `ssh`，照你自己的設定和金鑰登入。DevDomain 不會讀金鑰，也不會問密碼。不認得的主機會停下來，不會自動信任。那一格只收使用者、主機和 port，不能夾帶 `ssh` 的其他選項。
- 收 TLS 用的憑證和它的私鑰會交給 `devdomain-host`，存在 `host/edge.json`。根憑證的私鑰不會離開 volume。
- 匯入設定檔時，轉送會先暫停，你看過接到哪裡才會打開。不然別人給的檔案可以讓你的程式把帳密送到他的主機。
- 收到的信存在 `host/mail`，沒有加密，也不會寄到任何地方。寄信的程式填的帳號密碼看過就丟掉，不會記下來。
- 網頁格式的信放在隔離的框框裡，不執行程式、不送表單，也碰不到管理畫面。外面的圖片要按了才會載入，寄件人不會知道你看過。
- 別的網站叫瀏覽器送請求到收信的 port 時會被擋掉，不能塞假的信進來。

## 異常通知

- 預設不通知。打開之後，伺服器異常時會把專案、伺服器或網域的名稱、發生的時間和原因，送到你填的網址。原因裡可能有資料夾的位置。有固定格式的密碼、token 和個資會先遮掉。
- webhook 的網址等於密碼，拿到的人都能送訊息。它存在 volume `devdomain_data` 裡，跟其他設定放在一起。網頁和 `devdomain settings` 只看得到一個記號，匯出的檔案、事件和 log 裡都沒有。
- 匯入別人給的設定檔時，不會改用檔案裡寫的網址。
- 只送到 `https` 的網址，只有這台電腦的 `localhost` 可以用 `http`。對方要求轉到別的網址時不會跟過去。

## AI 工具看得到什麼、能做什麼

- 網址是管理畫面加上 `/mcp`。跟管理畫面一樣，設了密碼才要帶 token，也一樣擋掉別的網站送來的請求。沒有接到 AI 工具，就不會有人用。
- 看得到專案的名稱、資料夾、網址、port、伺服器 log、連線記錄、事件，還有開發中的程式寄出的信。附件只看得到名稱和大小。這些內容會送到你用的 AI 服務。
- 你勾選「記錄完整內容」之後，也看得到請求和回應的標頭和內容。AI 不能自己打開。
- 有固定格式的密碼、token 和個資會先遮掉。姓名、地址這種沒有固定格式的遮不掉。
- 能啟動清單上的專案，停止和重新啟動從 DevDomain 啟動的伺服器，還有切換網址接到哪一份。
- 不能改網域、port 轉送和設定，不能刪信，也不能指定要執行什麼指令。
- 允許 AI 啟動伺服器，等於允許執行那個專案自己的啟動指令。AI 能改 `package.json`，改完再啟動，就會執行改過的內容。

## 憑證

- 第一次啟動時會產生一張根憑證，私鑰只存在 volume `devdomain_data` 裡。拿到私鑰的人可以偽造你的電腦會信任的網站，不要把 volume 給別人。
- 自動偵測的專案只會簽 `localhost`、`*.localhost` 和 `*.*.localhost`。自己新增的網域，簽的是你填的那一個。port 轉送收 TLS 時，簽的是 `localhost`、`127.0.0.1`、`::1` 和你填的網域。
- 「簽發憑證給其他程式」只簽 `localhost`、`.localhost`、`.test`、`.internal`、`.home.arpa` 結尾的網域，和這台電腦的位址，不能簽真的網站。私鑰只在下載的檔案裡，DevDomain 不留。
- 你自己的憑證和私鑰存在 volume `devdomain_data`，只有 DevDomain 讀得到（權限 0600）。畫面、匯出的檔案、變更紀錄和錯誤訊息裡都沒有私鑰。沒有網域和變更紀錄在用的，過一天刪掉。
- `devdomain untrust` 或 `devdomain uninstall` 會取消信任。

## 會連到哪些網站

- `github.com`：檢查和下載 DevDomain 和 Caddy 的新版。Caddy 下載後會核對官方的 SHA-512 檢查碼。在「設定」把檢查的時間填 0 就不會自己檢查。
- `ghcr.io`：下載建好的 image。
- 下載不到 image 時會在這台電腦建立，那時候會連到 Docker Hub、npm 和 Alpine 的套件庫。npm 套件的安裝腳本不會執行。
- 你自己填的目標和 SSH 主機。
- 除此之外不會連到外面，也不會送出任何使用資料。

## 用到的套件

CI 每次都會掃 Go 和 npm 的已知漏洞，並核對 npm 套件的簽章。GitHub Actions 都固定在某個 commit。

---

# Security policy

## Reporting a security problem

If you find a problem that could let someone else connect, look at a website you are developing, or run programs on your computer, please don't open a public issue.

Go to the “Security” tab of this repository, click “Report a vulnerability” and report it privately. Include the version, your operating system and the steps to reproduce it.

## Supported versions

Only the latest version is fixed. Please update first and check whether the problem is still there.

## Who can connect

- The DevDomain page, the domains and the background program only listen on `127.0.0.1`, so other computers can't connect. Ports that the background program takes over for your projects are also opened on `::1`, which only this computer can reach too. Only when you use “View on phone” is another port opened for the same network, see “Viewing on a phone” below.
- The DevDomain page has no sign-in by default. You can set a password in “Settings”. It only accepts requests for `localhost`, `127.0.0.1`, `::1` and `devdomain.localhost`, and requests sent by other websites are blocked.
- The DevDomain page can start programs. On a computer that several people are signed in to at the same time, another user who can open the page can start programs as you, so always set a password there. The background program and your dev servers still run as you. The password only protects the page.
- Every action of the background program `devdomain-host` needs a token. The token is in `host/token` and is created on the first start.
- For domains you added yourself, `devdomain-host` is asked to connect to a port of this computer or to read a folder. These requests need a token too, so other websites can't use it to reach other ports or read other files. The token is never passed to your servers, and it doesn't appear in “View Caddyfile” or in exported files.
- A domain that leads to a folder only shows what is inside that folder. Neither `..` in an address nor shortcuts can get out of it. Files and folders starting with a dot, such as `.env` and `.git`, are never shown. If you turn on “Allow calls from other domains (CORS)”, other websites you open can read the files in it too.
- When you import a settings file from someone else, domains that lead to a folder are paused first. They only open after you check them in “Settings”.
- When you import nginx and Caddy files, everything that would be added is listed first, including Caddyfile directives that are kept as they are. Nothing is added until you confirm. Other files and environment variables the file refers to are never read. `{env.…}` and `{file.…}`, which read from inside the container at run time, are left out.
- The DevDomain page can open a project's folder in the file manager. It can only open projects in the list, not any other location.
- Only folders on this computer's drives are accepted for projects and domains. Network folders are never read, so Windows doesn't send your sign-in information to another computer. AI tools can't add projects or set start commands.
- If you turn on “Give containers a domain too”, `devdomain-host` regularly runs `docker ps` and `podman ps` and reads only names, images, ports and a few labels. It connects to published ports to ask whether they are websites, but not to ports that databases usually use. This is off by default. While it's off, these commands only run when you use something that involves containers. What can be done to containers is described below, under Controlling containers.
- If Docker is installed directly on Linux, `devdomain-host` also listens on Docker's bridge network, so other containers on this computer can reach the websites you are developing.
- The container doesn't run as root. Its file system is read-only and it has no special privileges.
- When you start it with `docker run` yourself, that command decides who can reach the ports. The one in the README only opens them to this computer. Without `127.0.0.1:`, everyone on the same network can open the DevDomain page, so don't leave it out.

## Controlling containers

- Anyone who can open the DevDomain page can start, stop, restart and delete the containers on this computer, read their logs, open a terminal in them, and create new ones from a compose file or Dockerfile. This isn't limited to containers created in DevDomain. It covers everything the `docker` and `podman` commands list, including containers in WSL. If the page has a password, you have to sign in first.
- The background program `devdomain-host` does the work. It runs `docker` or `podman` commands as you, just as if you ran them in a terminal. The DevDomain container isn't connected to the Docker or Podman socket, so it can't control other containers directly. It has to ask `devdomain-host`, with the token.
- DevDomain can't be used to stop, restart or delete its own container.
- Only stopped containers can be deleted. Volumes are only deleted if you select them, and volumes that other containers use can't be deleted.
- Creating a container from a compose file or Dockerfile means letting it run the commands in that file. A compose file can also give containers access to folders on this computer, so don't use files you don't trust.
- A compose file can refer to someone else's git URL or OCI image. Choosing the file, filling in the form and looking at the list of images never download it. Only “Start”, “Apply” and “Rebuild” do, so a file with such a reference can't be added. If you really need it, set the environment variable `COMPOSE_EXPERIMENTAL_GIT_REMOTE` or `COMPOSE_EXPERIMENTAL_OCI_REMOTE` to `true` on your computer, then run `.\devdomain down` and `.\devdomain up`.
- On Windows, a compose file can't be added if its `include`, `extends`, `env_file` or `label_file` refers to a file shared by another computer (`\\computer\folder`). Just reading it would connect to that computer, and Windows would send it your sign-in details. Compose files that are themselves on that computer aren't affected. The check only compares text and may miss paths that are hidden on purpose, so still don't choose files you don't trust.
- For variables in a compose file, the page only receives their names, their defaults and whether they have a value, never the values in `.env`. What you fill in is stored as plain text in the `host` folder, so don't enter passwords.
- AI tools can't start, stop, create or delete containers on their own. If a project has a group to start with, starting the project also starts the containers in that group. They can see the names, images, ports and addresses of containers that got a domain automatically, and events include container names.

## Viewing on a phone

- Nothing is open until you click “Start sharing”. Then a port opens on the one address you chose, never on `0.0.0.0`. Only addresses used at home and in offices are listed, not ones on the internet.
- The link contains 128 bits of random text, which is exchanged for a cookie when it is opened. Requests without the cookie see nothing and never reach your server. They only get a line that says to share it again on the computer.
- One port leads to one domain, whatever the request says. The DevDomain page and `devdomain.localhost` can't be shared, and the port can't be used to reach other ports.
- The connection between the phone and the computer is http and isn't encrypted. Someone on the same network who can intercept it sees the content and the cookie. Don't share on networks you don't trust, such as a café's Wi-Fi, and don't sign in with real passwords.
- Sharing ends when time is up, when you stop it, when the background program stops, when DevDomain is updated and when the computer restarts. Phones that are connected are cut off at once. It is only kept in memory and never resumes by itself.
- Anyone who has the link can open it until sharing ends. The link doesn't appear in events, logs, exported files or what AI tools get.
- AI tools can't start sharing.

## The password of the DevDomain page

- With a password, everything on the DevDomain page, `/mcp` and `/metrics` needs a sign-in or a token. The only exceptions are the program files of the page itself, the root certificate (without its private key) and the install scripts. None of them contain your data.
- The password is only stored after 600,000 rounds of PBKDF2-HMAC-SHA256. Of sign-in cookies and tokens, only hashes are stored. They are in `login.json` in the volume `devdomain_data`, and not in exported files, history, events or logs.
- The cookie is `HttpOnly` and `SameSite=Strict` and expires after 7 days. After you change the password or sign out, old cookies stop working at once.
- After 3 wrong passwords in a row, the wait doubles each time, up to 1 minute. The container can't tell who is trying, so even the right password is refused while waiting. Browsers that are signed in aren't affected.
- The token for programs only works for `/mcp` and `/metrics`. It can't be used to see or change settings.
- Commands don't need the password. Anyone who can run `docker exec` can get all the data anyway.
- Browsers don't separate cookies by port, so the server of a site you open at `http://localhost:3000` also receives the cookie of the DevDomain page. Don't run programs you don't trust.
- If you go back to an older version without this feature, the DevDomain page no longer asks for a password.

## Sign-in services

- When a domain has a sign-in service, every request is asked about first and only goes through if the answer is 2xx. Nothing goes through if the service doesn't respond or returns an error. Your own directives, mock responses and the cache come after this, so nobody sees them without signing in.
- The cookies and headers of every request are sent to the sign-in service, but not the body.
- “Headers passed to the target” are always removed from what the browser sent, on paths that skip sign-in too, so nobody can pretend to be someone else. List every header your target looks at. Headers that aren't listed aren't removed.
- This only protects the domain. `http://localhost:3000` doesn't go through the sign-in service.
- When you import a settings file from someone else, domains whose sign-in service differs from yours are paused first. Otherwise your cookies could be sent to their host.

## Updating itself

- A new version is only installed when you click “Update” or run `devdomain upgrade`. “Download new versions automatically” only puts the files in `host/update`. It doesn't run them.
- New versions are only downloaded from the GitHub releases of this repository, and checked against the SHA-256 checksums published with them. The image is downloaded by the digest of that release, so you can't get anything else.
- The checksums are in the same place as the files. They protect against broken downloads, but not against someone who takes over the GitHub account of this project. To check yourself that this repository built a file, use `gh attestation verify` as described in the release notes. Files of a release can't be replaced after it is published.
- If you choose another image source with `DEVDOMAIN_IMAGE`, no checksum is compared and whatever that source provides is used.

## What is recorded

- For every request: the time, address, status code, size, duration, the target and branch it went to, where it came from, the browser, the referring page, the type of the response and why it failed. If the domain has a password, also which user signed in.
- No other headers and no contents are written to the files, so cookies, sign-in tokens and form data don't end up there. Addresses are recorded as they are. A password or token after `?` stays in the file.
- Events record when servers start and stop, which domains were changed, and whether it was done on the web page, with a command or by which AI tool.
- Requests, statistics and events of domains are in the volume `devdomain_data`. Events of servers are in `host`. All of it stays on this computer. The oldest entries are deleted when the files are full, or you can click “Clear” in “Activity”.
- When you export, passwords, tokens and personal data with a fixed format are masked first. Things without a fixed format, such as names and postal addresses, can't be masked. If you clear “Mask passwords, tokens and personal data” or add `--raw`, the file contains the original data, so check it before you give it to anyone.
- `/metrics` only answers requests from this computer. If the DevDomain page has a password, it needs a sign-in or a token. It contains the names of domains and the number, duration and size of requests, but no addresses.
- Requests of a speed test aren't logged. DevDomain recognizes them by a token that only this computer knows. If another website or program sends the same header, its requests are logged as usual. Results only keep the address and the numbers, and passwords and tokens in the address are masked first.
- Speed tests only reach servers on this computer and in the same network. Domains that lead to public websites can't be tested, so other people's websites don't get lots of requests.
- Responses from projects, and from domains that use “Record full content”, “Mock responses” and the like, have an `X-DevDomain-Served` header that says which port and branch answered. Anyone who can open the domain can see it.

## Recorded requests

- “Record full content” is off by default, and turns itself off again, after an hour unless you change that. What it records includes cookies, passwords and tokens. It is saved in the folder `captures` in the volume `devdomain_data`, which only DevDomain's own account can read. It isn't encrypted.
- Recorded content is deleted after 7 days, at most 12 hours late. You can choose a shorter time in “Settings”, or keep it forever. “Clear” really removes it from the files.
- Click “Clear” before you go back to 0.27 or earlier. Older versions don't know these files, so they neither list nor delete them.
- Anyone who can open the DevDomain page can see what was recorded. Cookies and tokens in headers are hidden at first. Passwords inside a body are not.
- Recorded pages and scripts are only shown as text or downloaded as files on the DevDomain page. They never run there.
- “Send again” only sends to your own domains, so it can't be used to reach other places.
- HAR files include what was recorded. With “Mask passwords, tokens and personal data” on, cookies and sign-in headers are masked completely, content that isn't text is left out, and everything else is only masked where it has a fixed format.
- “Mirrored requests” sends every request, cookies included, to the address you enter. It is turned off first when you import a settings file from someone else.
- “Cache” doesn't keep requests with cookies or sign-in information by default. With “Cache signed-in content too”, each person's content is kept separately.
- Tokens in the headers of “Mock responses” are removed when you export the settings.

## Port forwarding and mail

- Neither is there by default. A port is only opened after you add a port forward or click “Start receiving mail”, and it only listens on `127.0.0.1` and `::1` too.
- While a port forward is open, any program on this computer can reach its target, as if the target ran on this computer. Whether a sign-in is needed is up to the target.
- DevDomain doesn't look at or record what is forwarded. It only keeps the time, source, target, amount of data and why a connection ended, and only in memory.
- SSH connections use this computer's `ssh` with your own settings and keys. DevDomain never reads the keys and never asks for a password. It stops at hosts it doesn't know instead of trusting them. The field only accepts a user, a host and a port, not other `ssh` options.
- Certificates for accepting TLS and their private keys are passed to `devdomain-host` and stored in `host/edge.json`. The private key of the root certificate never leaves the volume.
- When you import a settings file, port forwards are paused until you check where they lead. Otherwise a file from someone else could make your programs send passwords to their host.
- Received mail is stored in `host/mail`. It isn't encrypted and is never sent anywhere. The username and password your app enters are thrown away right after they are read.
- Mail in web page format is shown in an isolated frame. It can't run programs, send forms or reach the DevDomain page. External images are only loaded when you ask for them, so the sender doesn't learn that you read it.
- Requests that other websites make your browser send to the mail port are refused, so they can't plant fake mail.

## Notifications

- They are off by default. When you turn them on, DevDomain sends the names of the project, server or domain, the time and the reason to the address you entered. The reason can contain the location of a folder. Passwords, tokens and personal data with a fixed format are masked first.
- The address of a webhook works like a password: anyone who has it can send messages. It is stored in the volume `devdomain_data` with the other settings. The web page and `devdomain settings` only show a placeholder, and it doesn't appear in exported files, events or logs.
- When you import a settings file from someone else, the address in the file isn't used.
- Messages are only sent to `https` addresses. Only `localhost` on this computer can use `http`. Redirects to other addresses aren't followed.

## What AI tools can see and do

- The address is that of the DevDomain page plus `/mcp`. Like the page, it blocks requests sent by other websites, and it needs a token if the page has a password. If you don't connect an AI tool, nobody uses it.
- AI tools can see project names, folders, addresses, ports, server logs, requests, events and the mail your app sends. For attachments they only see the name and size. This is sent to the AI service you use.
- After you turn on “Record full content”, they can also see the headers and bodies of requests and responses. They can't turn it on themselves.
- Passwords, tokens and personal data with a fixed format are masked first. Things without a fixed format, such as names and postal addresses, can't be masked.
- AI tools can start projects in the list, stop and restart servers started from DevDomain, and switch which copy an address leads to.
- They can't change domains, port forwards or settings, can't delete mail, and can't choose what command to run.
- Letting an AI start a server means letting it run that project's own start command. The AI can edit `package.json`, and starting the project then runs whatever it wrote.

## Certificates

- A root certificate is created on the first start. Its private key is only stored in the volume `devdomain_data`. Anyone who has the key can fake websites that your computer trusts, so never give the volume to anyone.
- For automatically connected projects, only `localhost`, `*.localhost` and `*.*.localhost` are signed. For domains you added yourself, the domain you entered is signed. For port forwards that accept TLS, `localhost`, `127.0.0.1`, `::1` and the domain you entered are signed.
- “Sign a certificate for another program” only signs `localhost`, domains ending in `.localhost`, `.test`, `.internal` or `.home.arpa`, and addresses of this computer. It can't sign real websites. The private key is only in the downloaded file. DevDomain doesn't keep it.
- Your own certificates and private keys are stored in the volume `devdomain_data`, readable only by DevDomain (mode 0600). The private key doesn't appear on the page, in exported files, in the history or in error messages. Ones that no domain and no history entry uses are deleted after a day.
- `devdomain untrust` and `devdomain uninstall` remove the trust.

## Which websites it connects to

- `github.com`: to check for and download new versions of DevDomain and Caddy. Caddy downloads are checked against the official SHA-512 checksums. Set the hours between update checks to 0 in the settings to turn the checks off.
- `ghcr.io`: to download the image.
- Docker Hub, npm and the Alpine package repository, only if the image can't be downloaded and is built on your computer instead. Install scripts of npm packages are not run.
- The targets and SSH hosts you entered yourself.
- Nothing else. No usage data is sent.

## Dependencies

CI scans Go and npm for known vulnerabilities every time and verifies the signatures of npm packages. GitHub Actions are pinned to a commit.
