# DevDomain：群組可以選 container 和 compose

群組是把常常一起開的東西放在一起，按一次就照順序啟動。以前群組裡只能放專案，container 要掛在某個專案底下。改成群組直接選 container 或整個 compose，跟專案一起排順序，專案和 container 不再互相綁定。

算在 0.27.0。以前的做法沒有發布過，不用轉換舊的設定。編號接在 D800 後面。

## Claude 自己補的決定

| 編號 | 決定 | 理由 |
|---|---|---|
| D801 | 群組可以選專案、整個 compose 和單獨一個 container，一起排啟動順序。〔使用者定 12/31〕取代 D711。 | 一組服務要用到資料庫時，直接放進同一個群組就好。 |
| D802 | 專案不能再加 container：拿掉「Container」頁的「加到專案」、專案「設定」的「需要的 container」、專案頁的「啟動專案時一起啟動」，和新增 container 時的「一起啟動的專案」。〔使用者定 12/31〕 | 兩個地方都能設定的話，看不出 container 是誰開的。 |
| D803 | 專案頁不再列出 container。〔使用者定 12/31〕網域頁照舊列出開著那個 port 的 container。〔Claude 定・使用者看過 12/31〕 | 網域頁那一塊是自動認出來的，不是加進去的。 |
| D804 | 「Container」頁的「加到專案」換成「加到群組」，卡片上寫在哪些群組裡。〔Claude 定・使用者看過 12/31〕 | 從 container 那邊也能加，不用先找到群組。 |
| D805 | 停止群組時，裡面的 container 一起停。別的開著的群組也在用的保留，並寫出是哪一個群組。〔使用者定 12/31〕在別的地方打開的也會停。〔Claude 定・使用者看過 12/31〕取代 D715 裡停止群組的部分。 | 跟群組裡的專案一樣。 |
| D806 | 只停止專案、或專案因為閒置而停止時，不動 container。〔Claude 定〕 | 其他專案可能還在用。 |
| D807 | 勾選 container 時排在最前面自己一步，後面的往後移。第 1 步已經都是 container 時，加在同一步。〔Claude 定・使用者看過 12/31〕 | 通常是資料庫要先開。可以再拖拉。 |
| D808 | 群組可以只有 container。〔Claude 定・使用者看過 12/31〕 | 幾個 compose 要一起開時用得到。 |
| D809 | 前一步的 container 就緒之後才啟動下一步，怎麼算就緒照 D713。啟動失敗時後面的先等，寫出原因，可以重試。在別的地方把它打開了，後面的也會繼續。〔Claude 定〕 | 跟群組裡的伺服器一樣。 |
| D810 | container 已經被刪掉時，有 compose 檔的重新建立，沒有的寫「找不到」。〔Claude 定・使用者看過 12/31〕 | 照 D712。 |
| D811 | 專案選了「一起啟動的群組」時，按專案的「啟動」、打開網址自動啟動、AI 工具啟動，都會連群組裡的 container 一起開。沒有選的只開專案自己。〔Claude 定・使用者看過 12/31〕 | 照 D690。 |
| D812 | 重新打開 DevDomain 恢復伺服器時，群組裡的 container 也照順序開。只有 container 的群組，上次開著就恢復。裡面的伺服器都已經個別停掉的群組不恢復。〔Claude 定〕 | 伺服器停掉之後不會恢復，只開 container 沒有用。 |
| D813 | 選了整個 compose，就不能再選裡面的其中一個，反過來也一樣。〔Claude 定〕 | 兩個都選的話，同一個 container 會排在兩個步驟。 |
| D814 | 不能選 DevDomain 自己的 container。〔Claude 定〕 | 停止群組時會把自己關掉。 |
| D815 | 指令的步驟用 `container:名稱` 寫，compose 寫專案的名稱，例如 `group set 網站 container:shop api.shop shop`。拿掉 `project set` 的 `needs`。〔Claude 定〕 | compose 專案常常跟專案同名，一定要分得出來。 |
| D816 | 刪除從 Dockerfile 建立的那一項時，從群組裡一起拿掉。群組空了就刪掉。〔Claude 定〕取代 D796。 | 那一份 compose 檔是 DevDomain 寫的，刪掉之後沒辦法再建立。 |
| D817 | 只有 container 的群組，裡面有在跑就寫「執行中」，不管是從哪裡打開的。沒有從這個群組啟動過的話，不會擋住別的群組停止同一個 container。〔Claude 定〕 | 電腦重開之後，Podman Desktop 會自己把 container 打開。這時寫「未執行」，按「啟動」又說都已在執行，會看不懂。 |
| D818 | 群組裡的 container 一律寫成「container（名稱）」。〔Claude 定〕 | compose 專案常常跟專案同名，排順序和看狀態時分不出來。 |

## 使用者定的（12/31）

1. container 和 compose 不要加到專案裡，改成群組可以選。
2. 停止群組時 container 一起停。
3. 專案頁不再列 container。

## 比較過的做法

| 做法 | 好處 | 壞處 |
|---|---|---|
| 群組裡的 container 也當成排隊的一項（選這個） | 重試、停止、「前面失敗就先等」都跟伺服器用同一套 | 排隊清單裡多一種不是伺服器的 |
| 另外做一份 container 的清單 | 不會影響伺服器 | 誰等誰要寫兩次，重試時兩邊的先後會對不起來 |

## 參考了哪些產品

- Aspire：container 和專案是同一層的東西，用 `WaitFor` 排先後（[文件](https://github.com/dotnet/docs-aspire/blob/main/docs/deployment/aspire-deploy/caching-integrations-deployment.md)）。

## 畫面

### 群組的「設定」和「新增」頁的「群組」

```
專案                          啟動順序
☑ api                         第 1 步
☑ web                           ⋮ cai
☐ blog                        第 2 步
                                ⋮ api
Container                     第 3 步
☑ cai          9 個 container     ⋮ web
  › 只選其中幾個
☐ mailbox
```

- 「Container」一個 compose 一列，不屬於 compose 的一個一列。打開「只選其中幾個」才列出裡面的。
- docker 和 podman 都沒有開時，已經選的照樣列在「啟動順序」，可以拿掉。

### 群組的「狀態」

一步一塊。container 那一列寫名稱、狀態和 port，可以啟動、停止。啟動失敗的列在最上面，有「重試」。

### 其他

- 「Container」頁的卡片：沒有加到群組的寫「加到群組」，加過的寫群組的名稱，點了到那個群組。
- 左側清單和「總覽」的群組狀態，把 container 也算進去。

## 怎麼做

| 在哪裡 | 負責什麼 | 改什麼 |
|---|---|---|
| `internal/host/registry/groups.go` | 記住群組 | 群組多一份 container 清單，每一項寫在第幾步 |
| `internal/host/runner` | 排隊和執行 | 可以排不執行程式、沒有 log 的 |
| `internal/host/queue.go`、`needs.go` | 輪到誰啟動 | 輪到 container 時啟動它，就緒之後從排隊清單拿掉 |
| `internal/host/groups.go`、`launch.go`、`visit.go`、`reopen.go` | 啟動、停止和恢復 | 帶著群組的 container 一起排 |
| `internal/host/command` | 指令 | `group` 認得 `container:`，拿掉 `needs` |
| `web/src/lib/project-groups.ts`、`site/group-form.tsx`、`pages/group.tsx` | 群組的畫面 | 列出和挑選 container |
| `web/src/site/bundle.tsx`、`crates.tsx`、`stack-form.tsx`、`project-form.tsx`、`own-crates.tsx` | Container 頁和專案頁 | 換成「加到群組」，拿掉跟專案有關的 |

步驟，每一步先寫會失敗的測試：

1. 群組記住 container：新增、修改、拒絕寫錯的、步驟重新編號、刪除之後拿掉。
2. 照順序啟動、等就緒、失敗時停下來、重試、停止時一起停、別的群組在用就保留。
3. 從專案啟動、打開網址自動啟動、恢復，都帶著群組的 container。
4. 拿掉專案需要的 container。
5. 指令和右下角的選單。
6. 畫面。
7. 翻譯、README、CHANGELOG、SECURITY 和以前的設計檔。
8. 真的用 Podman 走一遍，再用瀏覽器操作。

## 怎麼測

- 真的 Podman：compose 先開、網站等它就緒，停止群組時一起停。container 刪掉後從群組啟動會重新建立。
- 兩個群組共用一個 compose，停掉一個時不會停，兩個都停了才停。
- container 啟動失敗，後面的伺服器等著，重試成功後接著啟動。
- 畫面：勾選、改順序、只選其中幾個、手機寬度、英文和阿拉伯文。

## 這次不做

- 在群組裡設定 container 的 port 或環境變數。〔Claude 定〕在 container 自己的「設定」改。
- 從還沒啟動過的 compose 檔直接加進群組。〔Claude 定〕先在「新增」頁建立，再加到群組。
