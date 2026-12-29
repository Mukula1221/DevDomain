# DevDomain：PHP 網站和自訂錯誤頁

使用者有一個 PHP 寫的網站，用 PHP-FPM 執行。PHP-FPM 不會自己回答瀏覽器，前面要有 nginx、Apache 或 Caddy。以前 DevDomain 接不了這種網站，現在新增網域時選「PHP」，填 port 和資料夾就能打開。

另外，網域可以設定 `404`、`5xx` 這些錯誤時，換成自己的網頁。編號用 D600 到 D609。

## Claude 自己補的決定

| 編號 | 決定 | 理由 |
|---|---|---|
| D600 | 「接到哪裡」多一種「PHP」，不是在「伺服器」裡多一種協定。〔Claude 定〕 | 要填的東西不一樣，多了資料夾，少了協定。混在一起的話，選了之後畫面會變來變去。 |
| D601 | 網址直接指到 `.php` 的交給那一支。有這個檔案的直接給，資料夾裡有 `index.php` 的用那一支，其他的都交給最上層的 `index.php`。〔Claude 定〕 | 〔查過〕跟 Caddy 的 [php_fastcgi](https://caddyserver.com/docs/caddyfile/directives/php_fastcgi) 一樣，Laravel 和 WordPress 都是這樣用。 |
| D602 | 資料夾在電腦上時，先問 `devdomain-host` 是檔案還是要由 PHP 回答。〔Claude 定〕 | container 看不到電腦上的檔案。問的時候改成 GET，表單的內容不會先被送掉。〔查過〕Caddy 的 forward_auth 也是這樣做。 |
| D603 | 檔名裡有 `.php` 的一律不當成檔案給，例如 `index.php.`、`index.php::$DATA`、`old.php.bak`。〔Claude 定〕 | Windows 上這幾種寫法打開的是同一個檔案，會把程式碼送出去。 |
| D604 | 「PHP 看到的資料夾」空白時，當成跟網站的資料夾一樣。〔Claude 定〕 | PHP 直接裝在電腦上時不用多填。 |
| D605 | 補上結尾的 `/` 時用 307，不用 308。〔Claude 定〕 | 永久的瀏覽器會一直記著，之後網域改接別的地方就打不開。資料夾的網域也是這樣。 |
| D606 | 錯誤頁由中間層做，不用 Caddy 的 `handle_errors`。〔Claude 定〕 | `handle_errors` 只管 Caddy 自己的錯誤，伺服器回的 404 要另外寫。在中間層做，每一種網域都一樣，也分得出 DevDomain 自己的提示頁。cmd 版沒有中間層，所以沒有作用。 |
| D607 | 只有瀏覽器要網頁時才換，看 `Accept` 有沒有 `text/html`。狀態碼不變。〔Claude 定〕 | 前端呼叫 API 要的是 JSON，換成網頁會看不懂。 |
| D608 | 「伺服器沒有回應」這些提示頁、假回應都不換。資料夾裡沒有這個檔案的提示頁會換。〔Claude 定〕 | 提示頁說的是怎麼處理。假回應是使用者自己寫好的。沒有這個檔案跟網站自己的 404 是同一件事。 |
| D609 | 拿不到錯誤頁時（例如 `/404.html` 自己也是 404），照原本的回應。〔Claude 定〕 | 不然會看不出真正的錯誤是什麼。 |

## 使用者定的

- 支援更多種不同的連線協議。〔使用者定 12/29〕

## 畫面

「接到哪裡」選「PHP」之後：

```
目標               [localhost:9000            ]   PHP-FPM 的 port，平常是 9000
                   ＋ 再加一個目標
資料夾             [C:\work\shop\public       ] [選擇]
PHP 看到的資料夾    [跟上面一樣，或 /var/www/html]
```

「測試」的「自訂錯誤頁」，一條一列：

```
[x] [404       ] [網站裡的一頁 ▾]  🗑
    [/404.html                 ]
[x] [5xx       ] [直接寫      ▾]  🗑
    [<h1>等一下就好</h1>        ]
```

## 參數

| 名稱 | 預設 | 是什麼 |
|---|---|---|
| `type=php` | | 網域的類型 |
| `phpRoot` | 空白 | PHP 看到的資料夾，空白是跟 `folder` 一樣 |
| `errorPages` | 空的 | 每一條有 `off`、`status`、`path`、`body`。`path` 空白時用 `body` |

直接寫的內容最多多大，用現有的 `mockSize`（預設 256KB）。從網站拿的，用現有的 `holdSize`（預設 10MB）。

## 怎麼測

- 真的 Caddy 加上假的 PHP-FPM：每一種網址交給哪一支、圖片直接給、表單送得到、放在路徑規則底下、PHP 直接裝在 Windows 上時的位置。
- 真的 PHP-FPM（官方的 `php:8-fpm-alpine`），資料夾在這台 Windows 上、名稱有中文和空白：網址、`PATH_INFO`、表單、上傳 1.5 MB 的檔案、https、停掉時的提示頁。經過中間層再測一次。
- 不能送出程式碼：大小寫、結尾多一個點或空白、`::$DATA`、備份檔。
- 錯誤頁：兩種寫法、提示頁和假回應不換、JSON 不換、拿不到時照原本的。

## 已知限制

- 上傳檔案時，瀏覽器沒有先說長度的話會送不過去。〔沒查〕FastCGI 需要先知道內容多長，一般的瀏覽器都會說。
- PHP 官方的 image 會把錯誤寫在自己的 container 記錄裡，DevDomain 看不到。〔查過〕用真的 image 試過，要用 `docker logs` 看。
- `$_SERVER['REMOTE_ADDR']` 會是 container 網路的位址，不是 `127.0.0.1`。〔查過〕跟其他類型的網域一樣，container 只看得到閘道。
- 沒有自己執行 PHP。〔Claude 定〕PHP-FPM 要使用者自己開，或放在專案的啟動指令。
- 錯誤頁在 cmd 版沒有作用，`devdomain check` 會列出來。〔Claude 定〕
