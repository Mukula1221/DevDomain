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
- Docker 直接裝在 Linux 上時，`devdomain-host` 還會開在 Docker 的橋接網路，這台電腦的其他 container 也連得到開發中的網站。
- container 不是用 root 跑，檔案系統唯讀，也沒有任何特殊權限。

## 憑證

- 第一次啟動時會產生一張根憑證，私鑰只存在 volume `devdomain_data` 裡。拿到私鑰的人可以偽造你的電腦會信任的網站，不要把 volume 給別人。
- 自動接上的專案只會簽 `localhost`、`*.localhost` 和 `*.*.localhost`。自己新增的網域，簽的是你填的那一個。
- `devdomain untrust` 或 `devdomain uninstall` 會取消信任。

## 會連到哪些網站

- `github.com`：檢查和下載 Caddy。下載後會核對官方的 SHA-512 檢查碼。在「設定」把檢查的時間填 0 就不會自己檢查。
- 建立 image 時會連到 Docker Hub、npm 和 Alpine 的套件庫。npm 套件的安裝腳本不會執行。
- 除此之外不會連到外面，也不會送出任何使用資料。

## 用到的套件

CI 每次都會掃 Go 和 npm 的已知漏洞，並核對 npm 套件的簽章。GitHub Actions 都固定在某個 commit。
