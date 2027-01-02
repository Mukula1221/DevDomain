# DevDomain：功能要不要拆成獨立的套件

結論是不拆。檔案管理、收信、大量記錄、容器管理和介面元件都留在 DevDomain，只有一個 repo。

這一份留下決定的原因，和當時跟現成工具比較的結果。以後有別的專案要用其中一塊時，從這裡接著看，不用重查。

## 使用者定的

- Gokula（放 Go 套件的 repo）收回 DevDomain，回到拆分前的樣子。GitHub 上的 Gokula 刪除。〔使用者定 01/02〕
- 用到 Gokula 的版本標成 Deprecated，也就是 0.28.2。〔使用者定 01/02〕
- 先發布 0.28.2，讓大家拿到安全修正，再盡快發布收回之後的 0.28.3。〔使用者定 01/02〕
- 容器管理不拆。〔使用者定 01/02〕
- 通用的介面元件不拆，例如按鈕、欄位和對話框。〔使用者定 01/02〕

## Claude 自己補的決定

| 編號 | 決定 | 理由 |
|---|---|---|
| D941 | 檔案管理在 Windows 上也能鎖定檔案。〔Claude 定・使用者看過 01/02〕 | 三種系統用同一套寫法，不用另外處理「這個系統不支援」。 |
| D947 | Windows 上換掉檔案失敗時，每 1 毫秒再試一次，最多試 1 秒。兩個數字寫死在程式裡。〔Claude 定〕 | 〔查過〕原本每次等待的時間加倍，1 秒內只試大約 10 次。八個同時存、一個一直讀的測試，原本的寫法 20 輪失敗 6 輪，新的寫法 20 輪都成功。 |
| D949 | 別人正在用時，三種系統都回傳同一個 `ErrLocked`。〔Claude 定〕 | 呼叫的程式才分得出是「有人在用」，還是真的出錯。 |
| D950 | 存檔的位置是捷徑（symlink）時，捷徑會換成一般的檔案，原本指到的檔案不動。〔Claude 定〕 | 跟著捷徑走的話，可能寫到別人指定的地方。 |
| D953 | 拿了鎖卻沒把放開的函式存起來時，一直鎖到程式結束。〔Claude 定〕 | 〔查過〕不這樣做的話，Go 回收記憶體時會順便把鎖放掉。 |
| D959 | DevDomain 不換成 Mantine，維持現在的元件。〔Claude 定〕 | 換掉的話，每個畫面的樣子都會變，使用者也沒有多得到什麼。 |
| D960 | 收回來的是修正過的那一版，放在 `internal/filesys`，不換回拆分前的程式。〔使用者定 01/02〕 | 換回去的話，D947 修好的問題會再出現。 |
| D961 | 0.28.3 只做收回，不加別的。〔Claude 定〕 | 改得少，才能盡快發布。 |
| D962 | Deprecated 寫在 GitHub 上 0.28.2 的標題和說明最上面，還有 `CHANGELOG.md`。已經發布的 image 和檔案都留著。〔Claude 定〕 | 有人還在用 0.28.2，拿掉的話會裝不起來，也退不回去。 |

## 為什麼不拆

- **沒有第二個專案要用。** 〔查過〕`Tools` 裡只有 DevDomain 用到 Gokula，也只有 DevDomain 用 React。
- **值得拆的很少。** 跟現成的工具比較之後，大部分都有更通用的選擇，看下面的比較。
- **多一個 repo 就多一份工作。** 說明、自動測試和發布都要各做一份。後端和畫面一起改時，要發布三次。

有別的專案要用其中一塊，或有人來問的時候再拆。〔Claude 定〕不分 repo 也能發布：〔查過〕[Go](https://go.dev/doc/modules/managing-source) 和 [npm](https://docs.npmjs.com/cli/v11/configuring-npm/package-json) 都可以從子資料夾發布，只是 Go 套件的安裝路徑會有 DevDomain 這個名字。

## 跟現成工具的比較

2027-01-02 查的。

### 收信

DevDomain 的「信件」頁：攔下開發中的網站寄的信，可以看內容和附件。

| 工具 | 差在哪 |
|---|---|
| [Mailpit](https://github.com/axllent/mailpit) 1.35 | 最多人用的獨立程式，有自己的網頁。收信和存信的程式不開放給別人引用 |
| [Inbucket](https://github.com/inbucket/inbucket) 3.2 | 類似 Mailpit。部分可以引用，設定檔列了 38 個套件。沒有試過 |
| [go-smtp](https://github.com/emersion/go-smtp) 加 [go-message](https://github.com/emersion/go-message) | 收信和解開信件的零件。存信、清單和搜尋要自己寫 |
| [go-smtp-mock](https://github.com/mocktools/go-smtp-mock) 2.5 | 寫測試用的。信只放在記憶體，也不解開內容 |

只有「把信件清單放進自己的管理畫面」這種需求，沒找到現成的。要拆的話先拆這一塊。

〔查過〕`edge/smtp` 沒有用到別的套件。`edge/mailbox` 用到翻譯、`filesys` 和「儲存空間」的型別。「信件」頁有 57 處直接寫中文再翻譯，也用到 DevDomain 的狀態、換頁和 17 種通用元件。

### 大量記錄

存連線完整內容的地方：一直往後寫，當掉也不會少，太舊或太多時自動刪掉。

| 工具 | 差在哪 |
|---|---|
| [lumberjack](https://github.com/natefinch/lumberjack) 2.2 | 文字 log 自動換檔、刪舊的，不能查某一筆 |
| [SQLite](https://pkg.go.dev/modernc.org/sqlite) 1.64 | 放進程式裡的資料庫，什麼都能查。設定檔列了 18 個套件 |
| [immulog](https://github.com/ayeshLK/immulog) 0.4 | 最像，會照時間和大小刪舊的。2026 年 9 月才開始，介面還會變 |

DevDomain 的是照錄製功能設計的，別人要先學一套特別的寫法才能用。

### 容器管理

- 〔查過〕[Docker 官方的 Go 套件](https://github.com/moby/moby/tree/master/client)做得到列出、啟動、停止和看 log，Docker 和 Podman 都能用。在這台 Windows 連 Podman 試過，也比執行指令快。
- 〔查過〕官方的不會讀 compose 檔，也沒有內建連到 WSL 裡的做法。讀 compose 檔有[另一個官方套件](https://github.com/docker/compose/blob/main/docs/sdk.md)，會多帶一百多個套件。
- DevDomain 維持現在的寫法：執行 `docker`、`podman` 指令，不用多帶套件。〔使用者定 01/02〕

### 介面元件

- 〔查過〕[Mantine](https://mantine.dev/) 9.9 有大部分一樣的元件，也有[深淺色](https://mantine.dev/theming/color-schemes/)和十幾種顏色。少數幾個沒看到現成的，例如「數字加單位」和右下角的儲存列。
- 〔查過〕Mantine 比較大。打包差不多的功能再壓縮，DevDomain 的大約 14 KB，Mantine 大約 134 KB，總共會裝 30 個套件。
- 〔查過〕[Radix Themes](https://www.radix-ui.com/themes/docs/theme/color) 也有外觀，但是快一年沒有新版。[Base UI](https://base-ui.com/react/overview/about)、[React Aria](https://react-aria.adobe.com/) 和 [Radix](https://www.radix-ui.com/primitives) 沒有外觀，要自己寫樣式。

### 檔案管理

〔查過〕看過的現成套件裡，沒有一個同時做到安全存檔、鎖定和看磁碟空間，又不帶其他套件：

- [renameio](https://github.com/google/renameio)：只做安全存檔，不支援 Windows。
- [natefinch/atomic](https://github.com/natefinch/atomic)：只做安全存檔，支援 Windows，2022 年之後沒有更新。
- [flock](https://github.com/gofrs/flock)：只做鎖定，會多帶一個套件。
