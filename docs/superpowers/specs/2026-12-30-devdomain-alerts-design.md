# DevDomain：出事時通知

後端在背景自己停掉了，使用者半小時後才發現網頁打不開。打開「通知」之後，伺服器停掉的幾秒內，Slack、Microsoft Teams 或 Discord 就會收到「shop 的 api 自己停掉了」。

在「設定」多一個分類「通知」。預設不通知。編號用 D515 到 D529。

## Claude 自己補的決定

| 編號 | 決定 | 理由 |
|---|---|---|
| D515 | 只通知到一個地方：Slack、Microsoft Teams、Discord，或自己的網址。〔Claude 定〕 | 這是給一個人在自己電腦上用的工具，一個就夠。要送到好幾個地方時，接自己的網址再轉。 |
| D516 | 預設通知「伺服器自己停掉」「伺服器沒有啟動成功」「Caddy 停掉」。「目標壞掉」「目標恢復」要自己勾。〔Claude 定〕 | 主對話交代的。目標會因為存檔重新啟動而短暫壞掉，預設打開會很吵。 |
| D517 | 每 5 秒看一次有沒有新的事件，不是發生的當下送。只送打開通知之後才發生的。〔Claude 定〕 | 事件分別記在 container 和使用者的電腦，電腦那一邊只能用問的。剛打開時不能把以前的全部送一次。 |
| D518 | 第一次發生馬上送。之後 5 分鐘內又發生一樣的，先數著，時間到再送一則，後面寫次數，例如「×12」。同時發生好幾件不一樣的，放在同一則。〔Claude 定〕 | 一直重開又當掉的伺服器，幾分鐘就會有幾十筆。文字不一樣就算不一樣的事，前端和後端同時停掉時兩個都會說。 |
| D519 | 送不出去時最多試 5 次，間隔 2 秒、8 秒、32 秒、1 分鐘。對方說太常送（429）時照它說的等，最多 1 分鐘。只有連不到、429 和 5xx 才再試。〔Claude 定〕 | 筆電剛醒來時，網路要過一下才會通。網址停用（404）再試也不會好。〔查過〕[Discord](https://docs.discord.com/developers/topics/rate-limits) 要求 404 之後不要再送，不然會暫時擋掉這個 IP。 |
| D520 | 全部都失敗時記成事件「通知送不出去」。這種事件不會再觸發通知。〔Claude 定〕 | 不然會沒完沒了。 |
| D521 | 網頁拿不到存著的網址，只拿到一個記號。存設定時收到記號就照舊。指令 `devdomain settings` 也只印記號。〔Claude 定〕 | 〔查過〕[Slack](https://docs.slack.dev/messaging/sending-messages-using-incoming-webhooks/) 說網址裡有密鑰，外流的會被停用。用瀏覽器的 AI 工具看得到網頁收到的全部內容。 |
| D522 | 匯出時拿掉通知到哪裡和網址。匯入時照這台電腦現在的，不看檔案寫的。選「不通知」存檔後，網址就清掉。〔Claude 定〕 | 檔案可能是別人給的，照它寫的會把這台電腦的事送給別人。 |
| D523 | `http` 只能是 `localhost`、`127.0.0.1`、`[::1]`，其他的要用 `https`。localhost 指的是使用者的電腦，經過 `devdomain-host` 連過去。〔Claude 定〕 | 管理程式在 container 裡，它自己的 localhost 不是使用者要的。經過 `devdomain-host`，只開在 127.0.0.1 的程式也收得到。 |
| D524 | 對方要求轉到別的網址時不跟過去，當成失敗。〔Claude 定〕 | 內容不能送到使用者沒有填的地方。 |
| D525 | 送到自己的網址時是一般的 JSON，標頭另外帶 [CloudEvents](https://github.com/cloudevents/spec/blob/main/cloudevents/bindings/http-protocol-binding.md) 的 `ce-id`、`ce-type`、`ce-source`、`ce-time`。〔Claude 定〕 | CloudEvents 是國際通用的事件格式，看得懂的工具直接能用。看不懂的當成一般 JSON 讀，不用另外處理。 |
| D526 | 「目標壞掉」是本來好好的，連續兩次（隔 10 秒）連不到，或 Caddy 不送請求過去。兩樣都好了才算「目標恢復」。一開始就沒開的不算壞掉。只看有好幾個目標的網域。不管有沒有打開通知，都會記成事件。〔Claude 定〕 | 〔查過〕用真的 Caddy 2.11.9 試過，它每 10 秒才更新一次健康狀態。沒有設定時檢查的網域，壞掉 2 秒後 Caddy 就會忘記，只看它的話幾乎不會通知。 |
| D527 | 「送一則測試」用畫面上正在填的內容，不用先存。只試一次，失敗馬上說原因。〔Claude 定〕 | 貼上網址之後先試再存，比較不會存到錯的。 |
| D528 | 訊息用「外觀和語言」選的語言，沒選就跟著系統。內容再遮一次密碼和個資，一件最多 200 個字，一則最多 10 件。〔Claude 定〕 | 〔查過〕Discord 一則最多 2000 個字，Teams 最多 28 KB。 |
| D529 | 有設定公司的 proxy（`DEVDOMAIN_PROXY`）時，也經過 proxy 送。cmd 版沒有通知。〔Claude 定〕 | cmd 版沒有常駐的管理程式，沒有人可以送。 |

## 使用者定的

- 記錄還可以多記別的東西，再自己想其他功能。〔使用者定 12/29〕通知這一項是主對話從整體計畫裡挑的。

## 主對話交代的

- 接在事件上，符合使用者選的才通知。通知到 Slack、Microsoft Teams、Discord 和自己的網址。〔Claude 定〕
- 一樣的事合成一則，多久是參數。不能無限重試，也不能因為通知失敗又觸發通知。〔Claude 定〕
- 網址等於密碼：畫面遮起來，匯出時拿掉，不寫進 log 和事件。內容用 `internal/mask` 遮過。〔Claude 定〕
- 由 container 裡的管理程式送。只收 https，`http` 只准這台電腦的位址。〔Claude 定〕

## 各家的格式

- Slack：`{"text": "…"}`，`&`、`<`、`>` 要換成 `&amp;`、`&lt;`、`&gt;`。〔查過〕[官方文件](https://docs.slack.dev/messaging/formatting-message-text/)。成功是 200。Mattermost 這類相容的也能用。〔沒查〕
- Microsoft Teams：Workflows 的 Adaptive Card。〔查過〕[官方文件](https://learn.microsoft.com/en-us/microsoftteams/platform/webhooks-and-connectors/how-to/add-incoming-webhook)說舊的 Office 365 connector 在 2026 年 5 月停用，要在 Teams 的「Workflows」建立。
- Discord：`{"content": "…", "allowed_mentions": {"parse": []}}`，不會標記到任何人。〔查過〕[官方文件](https://docs.discord.com/developers/resources/webhook)。成功是 204。
- 自己的網址：

```json
{
  "text": "shop 的 api 自己停掉了（結束代碼 1）",
  "events": [
    {"at": "2026-12-30T10:20:30+08:00", "kind": "crash", "text": "shop 的 api 自己停掉了（結束代碼 1）", "count": 1, "project": "k3f9"}
  ]
}
```

`kind` 是 `crash`（自己停掉）、`fail`（沒有啟動成功）、`caddy`、`down`（目標壞掉）、`up`（目標恢復）。測試的那一則 `events` 是空的。

## 畫面

「設定」多一個分類「通知」：

```
通知到                [Slack            v]
網址                  [••••••••••••••••]  [送一則測試]
什麼時候通知          [x] 伺服器自己停掉
                      [x] 伺服器沒有啟動成功
                      [x] Caddy 停掉
                      [ ] 目標壞掉
                      [ ] 目標恢復
一樣的事多久合成一則  [5m]
送不出去時試幾次      [5]
```

選「不通知」時只剩第一列。「記錄」的「事件」多三種：目標壞掉、目標恢復、通知送不出去。

## 怎麼做

- `internal/config/alerts.go`（新的，設定的一部分）：檢查網址，把網址換成記號。
- `internal/alerts`（新的）：各家的格式、送出去、把一樣的事合起來。
- `internal/engine/alerts.go`（新的，把設定、事件和通知串起來）：看有沒有新的事件，送不出去時再試，看目標有沒有壞掉。
- `internal/api`：`POST /api/alerts/test`。
- `web/src/pages/settings.tsx`（設定頁）。

參數，都在「設定」的「通知」，也能用 `devdomain settings` 改：

| 名稱 | 預設 | 可以填 | 是什麼 |
|---|---|---|---|
| `alertTo` | 空白 | `slack`、`teams`、`discord`、`json` | 通知到哪裡，空白是不通知 |
| `alertUrl` | 空白 | | 網址 |
| `alertOn` | `crash`、`fail`、`caddy` | 再加 `down`、`up` | 哪些事要通知 |
| `alertGroup` | `5m` | 0s 到 24h | 一樣的事多久合成一則，0s 是每次都送 |
| `alertTries` | `5` | 1 到 10 | 送不出去時最多試幾次 |

## 怎麼測

- 每一家的格式：假的伺服器收下來，跟官方文件的範例比。
- 合起來：一樣的、不一樣的、時間到了、設成 0。
- 送不出去：連不到、429、500、404、要求轉走。確認試幾次、記成事件、事件裡沒有網址、不會再觸發通知。
- 網址外流：`/api/state`、變更紀錄、匯出檔、指令、事件，都找不到。
- 整體測試（`test/e2e.mjs`）：真的讓一個伺服器當掉，停掉再開兩個目標裡的一個。電腦上只開在 127.0.0.1 的程式收得到。
- 畫面：1360 寬、手機 390 寬、深色、英文和阿拉伯文。

## 已知限制

- 沒有用真的 Slack、Teams、Discord 帳號送過。〔沒查〕格式照官方文件，要使用者按一次「送一則測試」。
- 新增或修改 port 轉送、開始或停止收信，都不通知。〔Claude 定〕那是使用者自己做的，不是出事。port 轉送的目標連不到時沒有記成事件，所以也不會通知，要到「Port 轉送」看。收到信有自己的通知，在「信件」的「設定」打開。
- container 停著的那段時間發生的事，不會補送。〔Claude 定〕事件都還在「記錄」裡。
- 自己的網址是 https、憑證是自己簽的，會送不出去。〔Claude 定〕改用 `http://localhost`。
- 訊息裡會有專案名稱，啟動失敗的原因可能有資料夾的位置。〔Claude 定〕
