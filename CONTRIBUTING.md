# 參與開發 / Contributing

翻譯不順、想加一種語言的話，看下面的 [Translations](#翻譯--translations)，有英文說明。

程式放在哪裡、怎麼跑測試，寫在 [README 的「開發」](README.md#開發)。

## 翻譯 / Translations

程式裡直接寫繁體中文，翻譯放在下面這四個資料夾，一種語言一個檔，左邊是中文原文，右邊是翻譯：

The source text in the code is Traditional Chinese. Translations are JSON files, one per language, with the Chinese text on the left and the translation on the right:

| 檔案 / File | 用在哪裡 / Used in |
|---|---|
| `frontend/lang/<code>.json` | 管理畫面 / The web page |
| `backend/lang/app/<code>.json` | 錯誤訊息、右下角的圖示和通知 / Error messages, tray icon and notifications |
| `backend/pages/lang/<code>.json` | 網域打不開時的提示頁 / The page shown when a domain can't be opened |
| `backend/lang/cli/en.json` | 指令和給 AI 工具的說明，只有英文 / Commands and instructions for AI tools, English only |

**改一句翻譯 / Fixing a translation**：找到那一句，改右邊就好。Find the sentence and change the text on the right.

**加一種語言 / Adding a language**：

1. 在 `backend/lang/languages.json` 加一筆：語言代碼的第一段、代碼、用自己的寫法寫的名稱、網頁的 `lang` 屬性。`backend/pages/notice.html` 的 `$known` 也加同一組。有分單數和複數的語言，`backend/lang/lang.go` 的 `plural` 也要加規則。
   Add an entry to `backend/lang/languages.json` (base code, code, the language's own name, and the value for the HTML `lang` attribute), and the same pair to `$known` in `backend/pages/notice.html`. If the language has plural forms, add its rule to `plural` in `backend/lang/lang.go` too.
2. 建立三個檔案，內容先寫 `{}`，再執行 `node tools/lang.mjs <code>`，會印出要翻的全部句子。
   Create the three files with `{}` in them, then run `node tools/lang.mjs <code>` to print every sentence that needs translating.
3. 執行 `node tools/check.mjs`，會列出少翻的和寫錯的地方。
   Run `node tools/check.mjs` to list missing or broken translations.

從右寫到左的語言（例如希伯來文）還要改版面，先開 issue 討論。Right-to-left languages such as Hebrew also need layout changes, so please open an issue first.

寫的時候要注意 / Rules：

- `{name}` 這種是執行時才填的內容，可以換位置，不能少。
  Placeholders such as `{name}` can move, but all of them must stay.
- 有 `{n}` 的句子要照那個語言的規則寫單數和複數，例如 `{ "one": "{n} domain", "other": "{n} domains" }`。沒有分的語言寫一句就好。
  Sentences with `{n}` need the plural forms of that language. Languages without plural forms use a single string.
- `<a>…</a>` 是連結，要留著。
  Keep `<a>…</a>`, which marks a link.
- 原文裡的 `｜` 後面是給翻譯的人看的說明，不會顯示，不用翻。
  Text after `｜` is a note for translators. It isn't shown, so don't translate it.
- 句子提到按鈕時，要跟那個語言的按鈕名稱一模一樣，檢查工具會比對。
  When a sentence mentions a button, use exactly the same words as the button. The check tool compares them.
- 錯誤訊息最後不加句號，後面常常會再接一句。
  Don't end error messages with a period. Another sentence is often added after them.

## 版本號

- 只有一個地方要改：`compose.yaml` 的 `VERSION`。`image` 的標籤和 `CHANGELOG.md` 最上面那一版要跟著改，`node tools/check.mjs` 會檢查有沒有一致。
- 只修問題加第三碼，加功能加第二碼，舊設定不能直接沿用時加第一碼。
- 使用者執行 `devdomain up` 時，版本號變了才會換 image，會先下載發布的，下載不到才在他的電腦建立。所以改了程式就要改版本號。自己測試還沒發布的版本時，用 `devdomain up --build`，不會去下載。

## 發新版

1. 從 `main` 開一個用版本號命名的分支，例如 `0.15.0`。
2. 改好之後更新版本號和 `CHANGELOG.md`。寫使用者看得到的行為，不寫檔名和函式名稱。
3. 執行 `node tools/check.mjs`，全部通過再推上去開 PR。
4. 合併到 `main` 之後，在 `main` 上推標籤：`git tag v0.15.0`、`git push origin v0.15.0`。
5. GitHub Actions 會重跑 Linux、Windows 和整體測試，都過了才建立 image 放上 GHCR，再打包並建立 GitHub Release。Mac 的測試另外跑，不擋發版，推標籤之前先看 `main` 上的結果。發布之後，附的檔案和標籤都不能再改。

Release 一建立，別人的 DevDomain 就會看到新版。`devdomain.json` 是給它們看的說明檔：版本號、檔案的檢查碼、image 的 digest，還有這一版改了什麼。欄位只能加，不能改名或拿掉，舊版還在讀。

**要一起放到 Docker Hub 的話**，在 repo 的「Settings → Secrets and variables → Actions」加變數 `DOCKERHUB_USERNAME` 和 secret `DOCKERHUB_TOKEN`。發版時會把同一個 image 複製過去，名稱是 `<帳號>/devdomain`。沒有填就只放 GHCR。

## 寫程式

- 不用第三方的 Go 套件。
- 跟 Caddy 有關的程式只放在 `backend/internal/caddy`，其他地方透過裡面的 `Server` 使用，`node tools/check.mjs` 會檢查。之後要支援別的伺服器軟體時，才知道要改哪裡。
- 註解用繁體中文，只寫看程式看不出來的原因。
- 使用者看得到的文字要短，用畫面上已經有的說法。訊息裡用「」寫按鈕或頁面名稱時，`node tools/check.mjs` 會檢查畫面上有沒有。
- 使用者看得到的文字都要能翻譯。網頁用 `t()` 或 `rich()` 包起來，Go 用 `lang.T()`，提示頁用 `{{template "t" …}}`。改了原文，每種語言都要跟著改。
- README 有中文、英文、日文三份，改一份要三份一起改。
- 後端的錯誤只說發生什麼事。要按哪裡、執行什麼，由網頁、指令、通知和給 AI 工具的功能各自說明。
