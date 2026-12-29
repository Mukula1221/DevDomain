# DevDomain 右下角的小圖示

執行 `devdomain up` 之後，Windows 右下角的時鐘旁邊會出現 DevDomain 的圖示。左鍵直接打開管理畫面，右鍵跳出清單，可以打開管理畫面、打開在跑的專案、啟動專案，也可以關掉 DevDomain。不用記管理畫面的 port，也不用開終端機。

編號接在[自動接上開發 server 的設計](2026-12-26-devdomain-host-design.md)後面，從 D38 開始。

## Claude 自己補的決定

要改哪一條，直接講編號。

| 編號 | 決定 | 理由 |
|---|---|---|
| D38 | 左鍵直接打開管理畫面〔使用者定 12/28〕，右鍵跳出清單〔Claude 定・使用者看過 12/28〕。連點和鍵盤怎麼處理見 [0.7.0 的設計](2026-12-28-devdomain-0.7.0-design.md) D84、D85。 | 最常做的事一下就好。 |
| D39 | 從清單啟動專案之後，右下角會跳通知，說好了或失敗。不會自己打開瀏覽器。〔Claude 定・使用者看過 12/27〕 | 常常要一次開好幾個互相要用的專案，每個都打開網頁會很亂。想看的話，點通知就會打開。 |
| D40 | 按「關掉 DevDomain」會先問一次。〔Claude 定・使用者看過 12/27〕 | 全部的網域都會打不開，從 DevDomain 啟動的 server 也會停，要開終端機才能再打開。這一項離滑鼠最近，容易按錯。 |
| D41 | 這次只做 Windows。macOS 和 Linux 打開 `https://devdomain.localhost`，或執行 `./devdomain.sh open`。〔Claude 定・使用者看過 12/27〕 | 手邊沒有 Mac 可以試。Linux 要看桌面環境，GNOME 預設不顯示這種圖示。〔查過〕[GNOME 的說明](https://wiki.gnome.org/Initiatives/StatusIconMigration) |
| D42 | DevDomain 不另外做「要不要顯示圖示」的設定。〔Claude 定・使用者看過 12/29〕 | Windows 的工作列設定可以關掉個別的圖示。〔查過〕[Microsoft 的說明](https://support.microsoft.com/en-us/windows/customize-the-taskbar-notification-area-e159e8d2-9ac5-b2bd-61c5-bb63c1d437c3) |
| D43 | 圖示的樣子固定，不會隨狀態變色。〔Claude 定・使用者看過 12/29〕 | 點開清單就看得到哪些專案在跑。 |

還沒實際驗證的推測：

- 真的重開檔案總管之後，圖示會補回來。〔沒查〕只用單元測試模擬過。
- 125% 以外的放大比例。〔沒查〕

## 範圍

- 服務啟動之後，右下角要有小圖示，不用記管理畫面的 port。〔使用者定 12/27〕
- 清單有四塊：打開 DevDomain、在跑的專案、啟動專案、關掉 DevDomain。〔使用者定 12/27〕從三版預覽裡選的。

這次不做：

- macOS 和 Linux 的圖示（D41）。
- 在清單裡切換分支、停止 server、看 log。〔Claude 定〕這些要看到比較多資訊才好決定，打開管理畫面再做。
- 電腦開機時自動啟動。〔Claude 定〕跟現在一樣，先開 Docker 或 Podman，再執行一次 `devdomain up`。

## 你會看到什麼

```
  打開 DevDomain
  ───────────────────────
  在跑的專案
  shop           fix-cart
  search         主資料夾
  ───────────────────────
  啟動專案              ▸    blog
  ───────────────────────
  關掉 DevDomain
```

| 項目 | 點下去 | 什麼時候不會出現 |
|---|---|---|
| 打開 DevDomain | 用瀏覽器打開管理畫面，跟 `devdomain open` 一樣 | cmd 版，因為沒有管理畫面 |
| 在跑的專案 | 打開那個專案的網域，例如 `https://shop.localhost` | 沒有專案在跑 |
| 啟動專案 | 跟「網域」頁的「啟動」按鈕一樣，把還沒開的 server 開起來 | 沒有可以啟動的專案 |
| 關掉 DevDomain | 問過之後關掉，跟 `devdomain down` 一樣 | 一直都在 |

- 專案的右邊寫目前使用哪一份，也就是主資料夾或分支的資料夾名稱。還在啟動時寫「啟動中」，改用別台主機時寫「別台主機」。
- 專案的順序跟「網域」頁一樣。開關關掉的專案不會列出來。
- 只有後端在跑時，打開後端的網域，例如 `https://api.shop.localhost`。
- 只缺其中幾個 server 的專案，兩邊都會列。「啟動專案」裡會在右邊寫缺哪一個，例如「前端」。
- 按下「關掉 DevDomain」之後，圖示會留到 server 都停好才消失。這段時間點開，清單只有一行「正在關掉」。

## 規則

- `devdomain-host` 開起來就有圖示，停掉圖示就消失。`devdomain-host` 是 DevDomain 在這台電腦上跑的背景程式，`devdomain up` 會啟動。
- 檔案總管重開之後，圖示會自己補回來。
- 更新 DevDomain 之後，圖示還在原本的位置。〔查過〕Windows 用執行檔的位置記住圖示的設定，DevDomain 的執行檔位置固定。
- 清單在點下去的時候才產生，看到的是當時的狀態。
- Windows 11 會先把新的圖示收在 `^` 裡，把圖示拖出來就會一直顯示，或在工作列設定的「其他系統匣圖示」打開。〔查過〕
- 用鍵盤也可以操作：按 `Win`+`B` 移到工作列右邊，選到圖示再按 `Enter` 打開管理畫面，按 `Shift`+`F10` 跳出清單。

## 出錯的時候

| 狀況 | 使用者看到什麼 |
|---|---|
| Docker 或 Podman 關掉了，圖示還在，這時打開管理畫面或專案 | 通知寫「DevDomain 的 container 沒有在跑」，並說明先開 Docker 或 Podman，再執行 `devdomain up`。不會打開連不上的網頁。 |
| 從清單啟動專案，但是失敗 | 通知寫哪個專案沒有啟動成功。點通知會打開管理畫面，那一列有原因和 log。cmd 版寫看 log 的指令。 |
| 圖示放不上去，例如從遠端連線執行 `devdomain up` | 其他功能照常，原因記在 `devdomain-host.log`。 |
| `devdomain-host` 被強制結束 | 圖示會留到滑鼠移過去才消失。Windows 上的程式都是這樣。 |

## 整體結構

- 圖示由 `devdomain-host` 顯示，不多開一個程式。〔Claude 定〕`devdomain-host` 本來就一直在跑，也知道每個專案的狀態。
- 清單用 Windows 內建的選單，不用第三方套件。〔Claude 定〕樣子跟其他程式的選單一致，也能用鍵盤操作，深淺色跟著 Windows。
- 執行檔裡寫了「DevDomain」這個名稱和圖示，通知上才不會顯示 `devdomain-host.exe`。〔查過〕
- 詢問視窗由 DevDomain 自己提到最上面。〔查過〕程式不在前景時，新版的 Windows 11 會忽略一般的「最上層」設定，視窗會被蓋住。
- 用系統管理員身分執行時，瀏覽器交給檔案總管打開，瀏覽器才不會也有系統管理員權限。〔查過〕
- 「啟動專案」跟「網域」頁的「啟動」按鈕走同一段程式，規則才會一樣。
- 「關掉 DevDomain」會在背景執行 DevDomain 資料夾裡的 `devdomain.cmd down`，不會跳出終端機視窗。
- `devdomain up` 要多告訴 `devdomain-host` 管理畫面開在哪個 port。改了 port 再執行一次 `devdomain up`，圖示會跟著換。

要改的地方：

| 檔案 | 負責什麼 | 改什麼 |
|---|---|---|
| `internal/host/tray/` | 新增的資料夾，負責圖示本身 | 放圖示、跳清單、跳通知。macOS 和 Linux 不做事 |
| `internal/host/tray.go` | 新增的檔案，決定清單的內容 | 從專案的狀態算出要列哪幾行、點下去做什麼 |
| `internal/host/host.go` | `devdomain-host` 的開始和結束 | 開始時放圖示，結束時拿掉 |
| `internal/host/background.go`、`control.go` | 判斷正在跑的 `devdomain-host` 要不要換新的 | 多比對管理畫面的 port |
| `internal/host/power.go` | `devdomain server start` 這個指令 | 把「等 server 好了」那一段抽出來，讓圖示共用 |
| `scripts/devdomain.ps1` | Windows 上的 `devdomain` 指令 | 啟動 `devdomain-host` 時，多帶管理畫面的 port |
| `compose.yaml`、`README.md` | 版本號、使用說明 | 0.4.0，加上小圖示的說明 |

## 怎麼測

- **清單的內容**：單元測試，三個系統都跑。包含沒有專案、啟動中、只缺前端、別台主機、cmd 版、改過 https 的 port。
- **圖示本身**：Windows 上的單元測試。真的建立視窗，模擬點擊、點通知、檔案總管重開，確認有做對應的事。
- **整體測試**：`test/e2e.mjs` 執行時不放圖示，才不會在使用者的右下角閃來閃去。
- **實際操作**：在 Windows 11 上，用淺色、深色、放大過的螢幕各點一遍，再試系統管理員身分和更新版本。

## 參考的工具

- [Docker Desktop](https://docs.docker.com/desktop/use-desktop/)：鯨魚圖示點下去是清單，可以打開主畫面、改設定、重新啟動、結束。
- [Laravel Herd](https://herd.laravel.com/docs/windows)：開發用的 PHP 環境，從右下角的圖示打開。
