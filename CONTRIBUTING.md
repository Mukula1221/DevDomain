# 參與開發

程式放在哪裡、怎麼跑測試，寫在 [README 的「開發」](README.md#開發)。

## 版本號

- 只有一個地方要改：`compose.yaml` 的 `VERSION`。`image` 的標籤、`README.md` 和 `CHANGELOG.md` 最上面那一版要跟著改，`node tools/check.mjs` 會檢查有沒有一致。
- 只修問題加第三碼，加功能加第二碼，舊設定不能直接沿用時加第一碼。
- 使用者執行 `devdomain up` 時，版本號變了才會重新建立 image。所以改了程式就要改版本號。

## 發新版

1. 從 `main` 開一個用版本號命名的分支，例如 `0.6.0`。
2. 改好之後更新版本號和 `CHANGELOG.md`。寫使用者看得到的行為，不寫檔名和函式名稱。
3. 執行 `node tools/check.mjs`，全部通過再推上去開 PR。
4. 合併到 `main` 之後，在 `main` 上推標籤：`git tag v0.6.0`、`git push origin v0.6.0`。
5. GitHub Actions 會重跑全部的測試，都過了才打包，並建立 GitHub Release。

## 寫程式

- 不用第三方的 Go 套件。
- 註解用繁體中文，只寫看程式看不出來的原因。
- 使用者看得到的文字要短，用畫面上已經有的說法。訊息裡用「」寫按鈕或頁面名稱時，`node tools/check.mjs` 會檢查畫面上有沒有。
- 後端的錯誤只說發生什麼事。要按哪裡、執行什麼，由網頁、指令、通知和給 AI 工具的功能各自說明。
