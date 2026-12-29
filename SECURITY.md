[English](#security-policy)

# 資安政策

## 回報資安問題

發現可能讓別人連進來、偷看開發中的網站，或在你的電腦上執行程式的問題，請不要開公開的 issue。

請到這個專案的「Security」分頁按「Report a vulnerability」私下回報，寫明版本號、作業系統和重現步驟。

## 會修哪些版本

只修最新版。回報前請先更新，確認問題還在。

## 誰連得到

- 管理畫面、網域、背景程式都只開在 `127.0.0.1` 和 `::1`，別台電腦連不進來。
- 管理畫面不用登入。只收 `localhost` 和 `devdomain.localhost` 的請求，別的網站送來的會被擋掉。
- 管理畫面能啟動程式，所以多人同時登入的電腦不適合使用。別的使用者打得開管理畫面，等於能用你的身分啟動程式。
- 背景程式 `devdomain-host` 的操作都要帶 token。token 在 `host/token`，第一次啟動時自動產生。
- 自己新增的網域，會請 `devdomain-host` 連到這台電腦的某個 port，或讀某個資料夾。這種請求也要帶 token，別的網站不能借它連其他 port、讀其他檔案。token 不會交給你的伺服器，也不會出現在「看 Caddyfile」和匯出的檔案裡。
- 接到資料夾的網域，只看得到那個資料夾裡面的，網址寫 `..` 或捷徑指到外面都出不去。點開頭的檔案和資料夾不給看，例如 `.env`、`.git`。打開「允許其他網域呼叫（CORS）」的話，你打開的別的網站也讀得到裡面的檔案。
- 匯入別人給的設定檔時，接到資料夾的網域會先暫停，你在「設定」確認過才會打開。
- 管理畫面可以用檔案總管打開專案的資料夾，只能打開清單上的專案，不能指定其他位置。
- 新增專案和接到資料夾時，只收這台電腦的磁碟機上的資料夾。網路上的資料夾不會去讀，免得 Windows 把登入資訊送出去。AI 工具不能新增專案，也不能指定啟動指令。
- 打開「container 也自動有網域」之後，`devdomain-host` 會定時執行 `docker ps` 和 `podman ps`，只看名稱、image、port 和幾個標籤。不連 docker 的 socket，也不會啟動、停掉或改 container。對外開的 port 會連過去問是不是網站，資料庫常用的 port 不會連。預設不打開。
- Docker 直接裝在 Linux 上時，`devdomain-host` 還會開在 Docker 的橋接網路，這台電腦的其他 container 也連得到開發中的網站。
- container 不是用 root 跑，檔案系統唯讀，也沒有任何特殊權限。
- 只用 `docker run` 開的時候，port 開給誰是由那行指令決定的。README 的指令只開給這台電腦。拿掉 `127.0.0.1:` 的話，同一個網路的人都打得開管理畫面，不要這樣寫。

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
- 匯出時，有固定格式的密碼、token 和個資會先遮掉。姓名、地址這種沒有固定格式的遮不掉。取消勾選「遮掉密碼、token 和個資」，或在指令加 `--raw`，匯出的就是原本的內容，給別人之前先看過。
- `/metrics` 跟管理畫面一樣不用登入，只收這台電腦的請求。裡面有網域的名稱、次數、花費和大小，沒有網址。
- 專案的回應，和有用到「記下完整內容」、「假回應」這些功能的網域，有一個標頭 `X-DevDomain-Served`，寫是哪個 port 和分支回的。打得開網域的人就看得到。

## 記下的請求內容

- 「記下完整內容」平常是關的，打開之後會自己關掉，預設是 1 小時，再過同樣的時間就清掉。內容裡有 cookie、密碼和 token，只放在 container 的記憶體，不會寫進檔案。
- 打得開管理畫面的人都看得到記下的內容。畫面上先遮掉標頭裡的 cookie 和 token，內容裡的密碼不會遮。
- 記下的網頁和程式在管理畫面只會顯示成文字，或當成檔案下載，不會執行。
- 「再送一次」只能送到你自己的網域，不能借它連到別的地方。
- 匯出成 HAR 時會帶記下的內容。勾選「遮掉密碼、token 和個資」時，cookie 和登入用的標頭整個遮掉，不是文字的內容不放進去，其他的只遮得到有固定格式的。
- 「複製請求」會把每個請求連同 cookie 送到你填的地方。匯入別人給的設定檔時，這一項會先關掉。
- 「快取」預設不存帶 cookie 或登入資訊的請求。打開「登入後的內容也存」時，每個人分開存。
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

## 出事時通知

- 預設不通知。打開之後，出事時會把專案、伺服器或網域的名稱、發生的時間和原因，送到你填的網址。原因裡可能有資料夾的位置。有固定格式的密碼、token 和個資會先遮掉。
- webhook 的網址等於密碼，拿到的人都能送訊息。它存在 volume `devdomain_data` 裡，跟其他設定放在一起。網頁和 `devdomain settings` 只看得到一個記號，匯出的檔案、事件和 log 裡都沒有。
- 匯入別人給的設定檔時，不會改用檔案裡寫的網址。
- 只送到 `https` 的網址，只有這台電腦的 `localhost` 可以用 `http`。對方要求轉到別的網址時不會跟過去。

## AI 工具看得到什麼、能做什麼

- 網址是管理畫面加上 `/mcp`。跟管理畫面一樣不用登入，也一樣擋掉別的網站送來的請求。沒有接到 AI 工具，就不會有人用。
- 看得到專案的名稱、資料夾、網址、port、伺服器 log、連線記錄、事件，還有開發中的程式寄出的信。附件只看得到名稱和大小。這些內容會送到你用的 AI 服務。
- 你勾選「記下完整內容」之後，也看得到請求和回應的標頭和內容。AI 不能自己打開。
- 有固定格式的密碼、token 和個資會先遮掉。姓名、地址這種沒有固定格式的遮不掉。
- 能啟動清單上的專案，停止和重新啟動從 DevDomain 啟動的伺服器，還有切換網址接到哪一份。
- 不能改網域、port 轉送和設定，不能刪信，也不能指定要執行什麼指令。
- 允許 AI 啟動伺服器，等於允許執行那個專案自己的啟動指令。AI 能改 `package.json`，改完再啟動，就會執行改過的內容。

## 憑證

- 第一次啟動時會產生一張根憑證，私鑰只存在 volume `devdomain_data` 裡。拿到私鑰的人可以偽造你的電腦會信任的網站，不要把 volume 給別人。
- 自動接上的專案只會簽 `localhost`、`*.localhost` 和 `*.*.localhost`。自己新增的網域，簽的是你填的那一個。port 轉送收 TLS 時，簽的是 `localhost`、`127.0.0.1`、`::1` 和你填的網域。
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

- The DevDomain page, the domains and the background program only listen on `127.0.0.1` and `::1`, so other computers can't connect.
- The DevDomain page has no sign-in. It only accepts requests for `localhost` and `devdomain.localhost`, and requests sent by other websites are blocked.
- The DevDomain page can start programs, so it isn't suitable for computers that several people are signed in to at the same time. Another user who can open the page can start programs as you.
- Every action of the background program `devdomain-host` needs a token. The token is in `host/token` and is created on the first start.
- For domains you added yourself, `devdomain-host` is asked to connect to a port of this computer or to read a folder. These requests need a token too, so other websites can't use it to reach other ports or read other files. The token is never passed to your servers, and it doesn't appear in “View Caddyfile” or in exported files.
- A domain that leads to a folder only shows what is inside that folder. Neither `..` in an address nor shortcuts can get out of it. Files and folders starting with a dot, such as `.env` and `.git`, are never shown. If you turn on “Allow calls from other domains (CORS)”, other websites you open can read the files in it too.
- When you import a settings file from someone else, domains that lead to a folder are paused first. They only open after you check them in “Settings”.
- The DevDomain page can open a project's folder in the file manager. It can only open projects in the list, not any other location.
- Only folders on this computer's drives are accepted for projects and domains. Network folders are never read, so Windows doesn't send your sign-in information to another computer. AI tools can't add projects or set start commands.
- If you turn on “Give containers a domain too”, `devdomain-host` regularly runs `docker ps` and `podman ps` and reads only names, images, ports and a few labels. It doesn't connect to the docker socket, and it never starts, stops or changes containers. It connects to published ports to ask whether they are websites, but not to ports that databases usually use. This is off by default.
- If Docker is installed directly on Linux, `devdomain-host` also listens on Docker's bridge network, so other containers on this computer can reach the websites you are developing.
- The container doesn't run as root. Its file system is read-only and it has no special privileges.
- When you start it with `docker run` yourself, that command decides who can reach the ports. The one in the README only opens them to this computer. Without `127.0.0.1:`, everyone on the same network can open the DevDomain page, so don't leave it out.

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
- `/metrics` has no sign-in, like the DevDomain page, and only answers requests from this computer. It contains the names of domains and the number, duration and size of requests, but no addresses.
- Responses from projects, and from domains that use “Record full content”, “Mock responses” and the like, have an `X-DevDomain-Served` header that says which port and branch answered. Anyone who can open the domain can see it.

## Recorded requests

- “Record full content” is off by default. It turns itself off again, after an hour unless you change that, and what was recorded is cleared after the same time again. It includes cookies, passwords and tokens. It is only kept in the container's memory and never written to a file.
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

- The address is that of the DevDomain page plus `/mcp`. Like the page, it has no sign-in and blocks requests sent by other websites. If you don't connect an AI tool, nobody uses it.
- AI tools can see project names, folders, addresses, ports, server logs, requests, events and the mail your app sends. For attachments they only see the name and size. This is sent to the AI service you use.
- After you turn on “Record full content”, they can also see the headers and bodies of requests and responses. They can't turn it on themselves.
- Passwords, tokens and personal data with a fixed format are masked first. Things without a fixed format, such as names and postal addresses, can't be masked.
- AI tools can start projects in the list, stop and restart servers started from DevDomain, and switch which copy an address leads to.
- They can't change domains, port forwards or settings, can't delete mail, and can't choose what command to run.
- Letting an AI start a server means letting it run that project's own start command. The AI can edit `package.json`, and starting the project then runs whatever it wrote.

## Certificates

- A root certificate is created on the first start. Its private key is only stored in the volume `devdomain_data`. Anyone who has the key can fake websites that your computer trusts, so never give the volume to anyone.
- For automatically connected projects, only `localhost`, `*.localhost` and `*.*.localhost` are signed. For domains you added yourself, the domain you entered is signed. For port forwards that accept TLS, `localhost`, `127.0.0.1`, `::1` and the domain you entered are signed.
- `devdomain untrust` and `devdomain uninstall` remove the trust.

## Which websites it connects to

- `github.com`: to check for and download new versions of DevDomain and Caddy. Caddy downloads are checked against the official SHA-512 checksums. Set the hours between update checks to 0 in the settings to turn the checks off.
- `ghcr.io`: to download the image.
- Docker Hub, npm and the Alpine package repository, only if the image can't be downloaded and is built on your computer instead. Install scripts of npm packages are not run.
- The targets and SSH hosts you entered yourself.
- Nothing else. No usage data is sent.

## Dependencies

CI scans Go and npm for known vulnerabilities every time and verifies the signatures of npm packages. GitHub Actions are pinned to a commit.
