# DevDomain：container 自動有網域

用 `docker compose up` 開了一個網站，對外開 `8080`。以前要自己到 DevDomain 新增網域、填 port。打開「設定」的「container 也自動有網域」之後，`https://web.shop.localhost` 就直接能用。

左邊的清單多一組「container」，點進去看得到網域、image、port、在不在跑，也能存成自己新增的網域。預設不打開。編號用 D500 到 D514。

## Claude 自己補的決定

| 編號 | 決定 | 理由 |
|---|---|---|
| D500 | 用 compose 開的叫 `<service>.<project>.localhost`，其他的用 container 的名稱。同一個 service 開了好幾個時，第一個用這個名稱，其他的用 container 的名稱。〔Claude 定〕 | 〔查過〕跟 [OrbStack](https://docs.orbstack.dev/docker/domains) 一樣，用過的人不用重新記。 |
| D501 | 標籤 `devdomain.domain` 指定名稱，可以寫 `shop` 或 `api.shop`，只能是 `.localhost`，最多兩段。寫錯的不用，畫面上會說。〔Claude 定〕 | 自動簽憑證只簽到兩段。其他結尾要改 hosts 檔，自動做不了。 |
| D502 | 標籤 `devdomain.port` 寫的是 container 裡面的 port。〔Claude 定〕 | 〔查過〕Traefik、nginx-proxy、OrbStack 都是這樣。對外的 port 常常是隨機的，寫不出來。 |
| D503 | 沒有標籤、又開了好幾個 port 時，照 container 裡面的 port 從小到大，用第一個是網站的。http 的優先，再來才是 https。〔Claude 定〕 | 〔查過〕[Traefik](https://doc.traefik.io/traefik/providers/docker/) 用最小的，[nginx-proxy](https://github.com/nginx-proxy/nginx-proxy/blob/main/docs/README.md) 用 80。通常最小的就是網站。 |
| D504 | 資料庫、訊息佇列這類 container 裡面的 port（例如 5432、3306、6379）完全不連。〔Claude 定〕 | 連過去問是不是網站，資料庫的 log 會多一行錯誤。 |
| D505 | 其他的 port 看到 3 秒後才問（跟伺服器同一個參數 `askAfter`）。回答不是網站的，之後不再問。沒有回答的隔久一點再問，最多問 10 次，container 重開才會重新問。〔Claude 定〕 | container 開了 port，裡面的程式還沒好的時候，連得上但是馬上斷線，只問一次會認錯。 |
| D506 | Testcontainers 開的不算。〔Claude 定〕 | 跑測試時才有。〔查過〕它的清理程式看有沒有人連著來決定要不要刪掉全部，連過去再斷線可能會害測試失敗。 |
| D507 | 每 10 秒看一次。有人打開不認得的網域時馬上再看一次。〔Claude 定〕 | 〔查過〕在 Windows 上量，podman 列一次要 0.4 秒、用掉 0.25 秒的 CPU。提示頁本來就會自己重新檢查，剛開好的幾秒內就會打開。 |
| D508 | 停掉的留在清單上 10 分鐘，網域打開會說「沒有在跑」。〔Claude 定〕 | `docker compose up` 重新建立時會先停掉再開，不留著清單會一直閃。 |
| D509 | docker 或 podman 有一次沒有回答，先照上次的，連續兩次才當作都停了。連續失敗時隔一分鐘才再試。指令最多等 10 秒。〔Claude 定〕 | 電腦忙的時候偶爾會慢。沒開 Docker Desktop 的人，不用一直去試。 |
| D510 | 名稱被專案用掉時，改用 container 的名稱，還是被用掉就沒有網域。畫面上會說。〔Claude 定〕 | 專案優先是主對話交代的，網域不能因為多開一個 container 就換人。 |
| D511 | 已經有自己新增的網域接到同一個 port 時，那個 container 不列出來。〔Claude 定〕 | 跟「還沒有網域的伺服器」同一個規則，不會同一個東西出現兩次。 |
| D512 | container 的網頁內容照原樣轉，不加 DevDomain 的程式碼，CORS 也不處理。〔Claude 定〕 | 跟自己新增的網域一樣。不知道 container 跟哪個專案有關係。 |
| D513 | DevDomain 的 image 自己帶標籤 `devdomain.enable=false`，另外也照名稱認。〔Claude 定〕 | 同一台電腦放兩套時，另一套的名稱不一樣，看標籤才認得出來。 |
| D514 | 只用 `docker run` 開 DevDomain、沒有接上這台電腦時，沒有這個功能。〔Claude 定〕 | 要由電腦上的 `devdomain-host` 執行 docker 或 podman 的指令。container 裡看不到，也不應該把 docker 的 socket 交給它。 |

## 使用者定的

- 支援更多情況、多一些全新的功能。〔使用者定 12/29〕這一項是主對話從整體計畫裡挑的。

## 主對話交代的

- 用使用者裝的 `docker`、`podman` 指令，兩個都裝就兩個都看，不連 socket。沒裝或沒開時安靜地當作沒有。〔Claude 定〕
- 預設不打開。多久看一次是參數。〔Claude 定〕
- 自己新增的網域和專案優先。`devdomain.enable=false` 是不要。〔Claude 定〕
- 只算有對外開 port、而且真的是網站的。〔Claude 定〕
- `devdomain server` 的清單和 AI 工具的 `list_projects` 也看得到。〔Claude 定〕

## 畫面

左邊的清單，在專案和沒有專案的網域下面：

```
container
● web.shop        :8080
○ blog            :32768
```

點進去：

```
web.shop .localhost  [複製]                              [打開] [存成網域]
● 在跑

狀態   連線
────
網域        https://web.shop.localhost
image       docker.io/library/nginx:alpine
port        8080，container 裡面是 80
docker      shop-web-1
```

- 按「存成網域」會變成自己新增的網域，直接打開它的「設定」。container 那一列就不見了，因為同一個 port 已經有網域。
- 停掉的，圓點是空心的，寫「沒有在跑」。
- 標籤寫錯或名稱被用掉時，寫得出原因。沒有網域的那一種沒有按鈕，也沒有「連線」。

「總覽」多一區「container」，一列一個：圓點、名稱、image，右邊是「打開」。

「設定」的「自動接上」多兩項：

```
container 也自動有網域                          [ ]
  用 docker 或 podman 開的網站，會多一個 https 網域。
多久看一次 container                            [10s]
```

打開停掉的 container 的網域，提示頁寫「web.shop.localhost 沒有在跑」「把 container 開起來，這一頁會自己打開。」

指令 `devdomain server` 的最後面：

```
container：
  shop-web-1  ● 在跑       8080   https://web.shop.localhost
  blog        ○ 沒有在跑   32768  https://blog.localhost
```

## 怎麼做

- `internal/host/containers`（新的）：執行 docker 和 podman、看懂回答、決定想要的名稱和 port 的順序。兩個指令用同一個 `--format`，每個欄位都用 `json` 印，標籤裡有逗號也不會看錯。
- `internal/host/boxes.go`（電腦上的背景程式）：定時看、問是不是網站、停掉的留多久。
- `internal/host/probe.go`（問一個 port 是不是網站）：分出「接了又不說話就斷線」，這種可能是還沒準備好。
- `internal/host/registry/containers.go`（記住有哪些專案和網域）：排好名稱，`Route` 找不到專案時再找 container。
- `internal/host/gate`（轉送）：container 的內容照原樣轉。有人打開不認得的網域時，請 `boxes.go` 馬上再看一次。
- `web/src/lib/items.ts`（整理左邊的清單）、`sidebar.tsx`、`pages/overview.tsx`、`site/container.tsx`（新的，container 的頁面）、`pages/settings.tsx`。
- `internal/host/command`（`devdomain server`）、`internal/host/view/list.go`、`internal/assistant`（給 AI 工具的功能）。

參數在 `host/projects.json` 的 `settings`，前兩個在「設定」的「自動接上」也能改：

| 名稱 | 預設 | 可以填 | 是什麼 |
|---|---|---|---|
| `containers` | `false` | | 要不要自動有網域 |
| `containerEvery` | `10s` | 2s 到 10m | 多久看一次 |
| `containerKeep` | `10m` | 0 到 24h | 停掉的留多久 |
| `containerWait` | `10s` | 1s 到 1m | docker 或 podman 多久沒有回答就放棄 |

## 怎麼測

- 看懂回答：真的 Docker 29.10 和 Podman 6.2 的輸出各存一份，內容改成 shop、blog。
- 假的 docker 指令：出現、停掉、重新建立、沒有回答、卡住、沒有安裝、標籤寫錯、撞名、好幾個 port、資料庫不會被連。
- 整體測試（`test/e2e.mjs`）：真的開一個 container，網域打得開、停掉會說、存成網域之後還是打得開。只認名稱是測試用開頭的，不碰使用者的 container。
- 畫面：1360 寬、手機 390 寬、深色、英文和阿拉伯文。

WSL 用鏡像網路時，Windows 的清單裡沒有 container 對外開的 port。〔查過〕在這種電腦上試過：container 先開了，我們就開不了同一個 port，從 `127.0.0.1` 和 `127.0.0.2` 都連得到它。所以：

- 有哪些 container、開在哪個 port，一律看 docker 和 podman 說的，不看 Windows 的清單。「已經有網域接到同一個 port」比的是 port 的號碼，不受影響。
- 專案平常的 port、或 port 轉送要用的 port 被 container 佔住時，寫得出是哪個 container，不會只說「別的程式」。只認得清單上的 container。

## 已知限制

- 沒有對外開 port 的 container 沒有網域。〔Claude 定〕在 Windows 和 macOS 上，電腦連不到 container 自己的位址。
- 用 `network_mode: host` 開的認不到。〔查過〕docker 和 podman 列出來的沒有 port。
- 一個 container 只有一個網域。〔Claude 定〕裡面有好幾個網站時，其他的要自己新增網域。
- 網站在 container 裡面會自己轉到 https 的，會一直轉不完。〔Claude 定〕用標籤 `devdomain.port=443` 指定 https 的那個 port。
- 對外的 port 是隨機的（例如 `-p 80`），存成網域之後，container 重開換了 port 就要自己改。〔Claude 定〕
- container 的網域沒有「記下完整內容」，也沒有假回應、快取這些設定。〔Claude 定〕按「存成網域」之後就有。
- 啟動、停掉 container 和看 log 在 0.27.0 加上，寫在 [2026-12-30-devdomain-start-design.md](2026-12-30-devdomain-start-design.md)。
