---
name: devdomain
description: 用 DevDomain 啟動和查詢本機的開發 server，不用自己挑 port。Use when starting, stopping or looking up a local dev server, opening a project in the browser, testing a git worktree side by side, or when a dev server's port is already in use.
---

# 用 DevDomain 開本機的 server

這台電腦裝了 DevDomain。每個專案有固定的網址，例如 `https://shop.localhost`，每個 worktree 也有自己的，例如 `https://shop-fix-cart.localhost`。不要自己挑 port，也不要為了避開衝突去改專案的設定檔。

先確認能用：執行 `devdomain server --json`。找不到這個指令，或回報沒有在跑時，照平常的方式開 server，並告訴使用者 DevDomain 沒有在跑。

## 查現在有什麼

```
devdomain server --json
```

- `url`：專案固定的網址。`now` 是現在接到哪一份，`main` 是主資料夾。
- `copies`：正在跑的每一份。每一份的 `url` 固定接到那一份，不會跟著切換。
- 專案列出來了但 `copies` 是空的，代表沒有在跑。

## 啟動

專案已經在清單裡：

```
devdomain server start shop            主資料夾
devdomain server start shop fix-cart   worktree，寫資料夾名稱或分支名稱
```

會等到打得開才結束，並印出網址。失敗時會印出原因和最後幾行 log。

還沒在清單裡，或要用別的指令啟動時，在那個 worktree 的資料夾執行。給 server 的 port 會放在 `{port}` 和環境變數 `PORT`：

```
devdomain run npm run dev
```

## 規則

- 測試自己的 worktree 時，用那一份自己的網址。不要執行 `devdomain server use`，也不要加 `--use`，那會把使用者正在看的畫面換掉。使用者要求切換時才做。
- 只停自己啟動的：`devdomain server stop shop fix-cart`。使用者用 Visual Studio 開的不要停。
- 看 log：`devdomain server logs shop fix-cart -n 100`。
- 專案的設定檔照樣寫平常的位址，例如 `localhost:5000`。連到別的服務和 CORS 由 DevDomain 處理。
- 用程式連 https 網址時，憑證是這台電腦自己簽的。Node 加上 `--use-system-ca`，或改連 `devdomain server --json` 裡的 `port`。
