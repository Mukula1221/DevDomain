# 階段 1：開 Gokula，放進檔案管理 Implementation Plan

> 做完之後已經收回 DevDomain，這一份只當紀錄。現在的程式在 `internal/filesys`，原因看[功能要不要拆成獨立的套件](../specs/2027-01-02-devdomain-modules-design.md)。

> **For agentic workers:** 用 superpowers:executing-plans 在主對話一個任務一個任務做，不派子 agent。做到 Task 6 要停下來，等使用者同意才能發布。

**Goal:** 開 Gokula 這個 Go 套件的 repo，第一版放檔案管理（安全存檔、鎖定檔案、看磁碟空間），DevDomain 改用它。

**Architecture:** Gokula 是獨立的 repo，放在 DevDomain 旁邊，裡面一個功能一個資料夾。三個功能從 DevDomain 的 `internal/fsutil` 和 `internal/storage` 搬過去，補上 Windows 的鎖定。發布之前，DevDomain 用 `go.work` 直接讀旁邊的資料夾，全部測試過了才發布，再換成發布的版本。

**Tech Stack:** Go（只用標準函式庫）、GitHub Actions。

**Spec:** [拆成別人也能用的模組](../specs/2027-01-02-devdomain-modules-design.md)

## 做完之後會看到什麼

- GitHub 上多一個公開的 repo `Mukula1221/Gokula`，有中文和英文的說明，照著貼就能跑。
- 別人在自己的 Go 專案執行 `go get github.com/Mukula1221/Gokula/filesys` 就能用。
- DevDomain 的畫面和操作都跟現在一樣。

## Claude 自己補的決定

| 編號 | 決定 | 理由 |
|---|---|---|
| D946 | 套件名稱用 `filesys`。〔使用者定 01/02〕 | 〔查過〕[Go 官方](https://go.dev/blog/package-names)建議不要用大家常拿來當變數的名稱，所以不用 `files`。 |
| D947 | Windows 上換掉檔案失敗時，每 1 毫秒再試一次，一樣最多試 1 秒。兩個數字寫死在程式裡。〔Claude 定〕 | 〔查過〕原本每次等待的時間加倍，1 秒內只試大約 10 次。八個同時存、一個一直讀的測試，原本的寫法 20 輪失敗 6 輪，新的寫法 20 輪都成功。DevDomain 會一起修好。 |
| D948 | 支援 Go 1.26 以上。〔Claude 定〕 | 〔查過〕[Go 官方](https://go.dev/doc/devel/release)只維護最新的兩版，現在是 1.26 和 1.27。 |
| D949 | 別人正在用時，三種系統都回傳同一個 `ErrLocked`。〔Claude 定〕 | 現在 Linux 和 macOS 回傳的是系統自己的錯誤，Windows 的不一樣，別人會分不出來。 |
| D950 | 存檔的位置是捷徑（symlink）時，捷徑會換成一般的檔案，原本指到的檔案不動。〔Claude 定〕 | 現在就是這樣。跟著捷徑走的話，可能寫到別人指定的地方。寫進說明。 |
| D951 | DevDomain 這次不改版本號，也不另外發布，跟著下一版出去。〔Claude 定〕 | 使用者看不出差別，不值得讓大家更新一次。 |
| D952 | Gokula 發布時只打標籤、寫 `CHANGELOG.md`，不另外建 GitHub Release。〔Claude 定〕 | Go 的套件用標籤就能安裝，沒有要下載的檔案。 |

還沒查的：

- macOS 上的結果。〔沒查〕這台沒有 Mac，只確認過編得過。推上 GitHub 之後由 Actions 的 Mac 跑。

## Global Constraints

- Gokula 不用外部套件。`go.mod` 只有 `module github.com/Mukula1221/Gokula` 和 `go 1.26`。
- Gokula 裡不能出現 DevDomain 的名稱、環境變數和固定的資料夾位置。
- 錯誤訊息用英文。程式註解用繁體中文，只寫看程式看不出來的原因。對外的函式都要有註解，Go 的套件網站會拿來當說明。
- 支援 Windows、macOS、Linux，處理器 amd64 和 arm64。
- 搬過去的程式不改行為。要改的只有 D947、D949，還有在 Windows 上用相對路徑問磁碟時，`Name` 不再是空白。
- commit 用 Mukula1221 的身分。Gokula 在 `feature/filesys`，DevDomain 在 `feature/gokula-filesys`。沒有使用者同意，不推、不合併、不打標籤。

## Review Focus

- Windows 上一邊有人一直讀、一邊有人存同一個檔：存檔要成功，讀到的不能只有一半。→ Task 1
- 存檔的位置是捷徑：照 D950。→ Task 1
- 拿著鎖的程式當掉：下一個程式要拿得到。→ Task 2
- 放開鎖的函式不小心呼叫兩次：不能把別人後來拿到的鎖放掉。→ Task 2
- 直接鎖住要存的那個檔，不是另外用一個檔：Windows 上會存不進去，要回傳錯誤，原本的內容還在。→ Task 2

---

### Task 1: 開 repo，放進安全存檔

**Files:**
- Create: `../Gokula/go.mod`、`LICENSE`（MIT，`Copyright (c) 2027 Mukula1221`）、`.gitignore`（`go.work`、`go.work.sum`）、`.gitattributes`（`* text=auto eol=lf`）
- Create: `../Gokula/doc.go`（`package gokula`，一句話介紹，列出有哪幾個套件）
- Create: `../Gokula/filesys/doc.go`、`write.go`、`write_test.go`、`write_windows_test.go`

**Interfaces:**
- Produces: `func WriteFile(path string, data []byte, perm os.FileMode) error`

- [x] **Step 1: 建本機的 repo。** 在 `Tools\Gokula` 執行 `git init -b feature/filesys`、`git config --local include.path ../../../.gitconfig`。用 `git var GIT_AUTHOR_IDENT` 確認是 Mukula1221 的 noreply 信箱。資料夾的擁有者如果是 Administrators，改回使用者。
- [x] **Step 2: 寫測試。**
  - `TestWriteFile`：存新的檔，再蓋過去，內容是新的。Windows 以外的系統，權限是 `0o600`。
  - `TestWriteFileMissingFolder`：`errors.Is(err, fs.ErrNotExist)`。
  - `TestWriteFileOntoFolder`：位置是資料夾時回傳錯誤。
  - `TestWriteFileTogether`：先存 70000 個 `z`。八個 goroutine 各存 25 次，內容是 70000 個同樣的字母，另一個一直讀。每次存檔都成功，讀得到的時候長度都是 70000，而且只有一種字母。Windows 上讀的人可以暫時打不開，不算失敗。
  - `TestWriteFileLink`：捷徑換成一般的檔案，原本指到的檔內容不變。這台不能建捷徑時跳過。
  - `TestWriteFileWhileOpened`：從 DevDomain 的 `fsutil_windows_test.go` 搬過來，不改內容。
  - 上面每一個最後都檢查資料夾裡沒有 `.tmp-*`。
- [x] **Step 3: 跑測試，確認編不過，因為還沒有 `WriteFile`。**
- [x] **Step 4: 實作。** 從 `internal/fsutil/fsutil.go` 搬過來，換成 D947 的重試。暫存檔只在失敗時刪掉，成功之後那個名稱可能已經是別人的。
- [x] **Step 5: 跑測試。** Linux 在 container 裡跑，Windows 編成測試執行檔在這台跑：

  ```powershell
  podman run --rm -v "${PWD}:/src" devdomain-dev go test ./...
  podman run --rm -e GOOS=windows -v "${PWD}:/src" devdomain-dev go test -c -o filesys.test.exe ./filesys
  .\filesys.test.exe "-test.count=20" "-test.run=Together"
  .\filesys.test.exe
  ```

  全部 PASS。跑完刪掉 `filesys.test.exe`。
- [x] **Step 6: Commit：`加入 filesys 的安全存檔`。**

### Task 2: 鎖定檔案，補上 Windows

**Files:**
- Create: `../Gokula/filesys/lock.go`、`lock_unix.go`、`lock_windows.go`、`lock_test.go`、`lock_unix_test.go`

**Interfaces:**
- Produces: `var ErrLocked error`，訊息是 `file is locked`
- Produces: `func Lock(path string) (unlock func(), err error)`，拿不到就等
- Produces: `func TryLock(path string) (unlock func(), err error)`，拿不到馬上回傳 `ErrLocked`

- [x] **Step 1: 寫測試。**
  - `TestTryLock`：拿著的時候再拿，是 `ErrLocked`。放開之後拿得到。
  - `TestLockWaits`：拿著的時候 `Lock` 200 毫秒內不回來，放開之後 5 秒內拿到。
  - `TestUnlockTwice`：A 放開，B 拿到，A 再放開一次，第三個人還是拿到 `ErrLocked`。
  - `TestLockMissingFolder`：是 `fs.ErrNotExist`，不是 `ErrLocked`。
  - `TestLockOtherProgram`：用測試自己的執行檔另外開一個程式拿著鎖，這邊拿到 `ErrLocked`。強制關掉那個程式，5 秒內拿得到。
  - `TestLockTheFileItself`：鎖住 `x` 再對 `x` 存檔。Windows 上回傳錯誤，放開之後讀到的是原本的內容。其他系統存得進去。
  - `TestUnlockWhileStartingPrograms`：從 DevDomain 的 `lock_unix_test.go` 搬過來，不改內容。
- [x] **Step 2: 跑測試，確認編不過。**
- [x] **Step 3: 實作。** Linux 和 macOS 搬 `internal/fsutil/lock_unix.go`，把 `EWOULDBLOCK` 換成 `ErrLocked`，等待時被系統訊號打斷（`EINTR`）就再等。Windows 用 `kernel32.dll` 的 `LockFileEx` 鎖第一個 byte，錯誤 33 換成 `ErrLocked`。放開的函式用 `sync.OnceFunc` 包起來。
- [x] **Step 4: `Lock` 的註解寫清楚兩件事：** 要另外用一個檔來鎖，例如 `config.json.lock`。放開之後那個檔會留著，不要刪。
- [x] **Step 5: 照 Task 1 的指令跑 Linux 和 Windows，全部 PASS。**
- [x] **Step 6: Commit：`加入 filesys 的鎖定檔案，Windows 也能用`。**

### Task 3: 看磁碟還剩多少

**Files:**
- Create: `../Gokula/filesys/disk.go`、`disk_unix.go`、`disk_windows.go`、`disk_test.go`

**Interfaces:**
- Produces: `type Disk struct { Name string; Free, Total int64 }`，JSON 的名稱是 `name`、`free`、`total`，跟現在一樣，DevDomain 的畫面靠這三個名稱讀
- Produces: `func DiskOf(folder string) (Disk, error)`

- [x] **Step 1: 寫測試。**
  - `TestDiskOf`：`Free` 大於 0，`Total` 不小於 `Free`。`Name` 只有 Windows 有。
  - `TestDiskOfRelative`：換到暫存資料夾再問 `.`，結果跟上面一樣。現在的程式在 Windows 上問 `.`，`Name` 是空白。
  - `TestDiskOfMissing`：`errors.Is(err, fs.ErrNotExist)`。
  - `TestDiskJSON`：轉成 JSON 是 `{"name":"C:","free":1,"total":2}`。
- [x] **Step 2: 跑測試，確認編不過。**
- [x] **Step 3: 實作。** 搬 `internal/storage` 的 `Disk`、`disk_unix.go`、`disk_windows.go`。Windows 先用 `filepath.Abs` 換成完整路徑。
- [x] **Step 4: 照 Task 1 的指令跑 Linux 和 Windows，全部 PASS。**
- [x] **Step 5: Commit：`加入 filesys 的磁碟空間`。**

### Task 4: 說明、例子和自動測試

**Files:**
- Create: `../Gokula/README.md`（繁體中文）、`docs/README.en.md`、`CHANGELOG.md`（`0.1.0`）、`readme_test.go`、`filesys/example_test.go`
- Create: `../Gokula/.github/workflows/ci.yml`、`mac.yml`、`.github/dependabot.yml`

- [x] **Step 1: 寫 `readme_test.go` 的 `TestReadmeExample`。** 從兩份說明各取第一段 `go` 程式碼，放進暫存的空專案，用 `replace` 指到這個 repo，執行 `go run .`。結束代碼是 0，印出來的第一行是 `saved`。兩份說明的程式碼要一模一樣。
- [x] **Step 2: 跑測試，確認失敗，因為還沒有說明檔。**
- [x] **Step 3: 寫兩份說明。** 依序寫：
  1. 第一行寫支援哪些系統、哪幾版 Go，還有 `v0` 的介面可能會變。
  2. 怎麼安裝，和一段照貼就能跑的例子：鎖定、存檔、印出 `saved` 和磁碟剩多少。
  3. 三個功能各一段，用表格寫每種系統的差別。
  4. 做不到的：Windows 上不能保證萬無一失，讀的人可能暫時打不開。剛存完馬上斷電，可能還是舊的內容。存檔位置是捷徑時照 D950。
  5. 發現漏洞時，用 GitHub 的私下回報。
- [x] **Step 4: 寫 `filesys/example_test.go`**，`ExampleWriteFile`、`ExampleTryLock`，會顯示在 Go 的套件網站。
- [x] **Step 5: 寫自動測試。** Actions 的版本和寫法照 DevDomain 的 `ci.yml`、`mac.yml`、`dependabot.yml`：
  - `ci.yml`：Linux 和 Windows，Go 用 `stable` 和 `oldstable` 各跑一次 `go vet ./...`、`go test ./...`。Linux 另外檢查 `gofmt`、跑 `go test -race ./...` 和 `govulncheck`，六種系統和處理器各跑一次 `go vet`。
  - `mac.yml`：自己一個流程。GitHub 的 Mac 常常排不到，排不到時重跑。
  - `dependabot.yml`：只看 GitHub Actions，新版滿 7 天才開 PR。
- [x] **Step 6: 在 Linux 和 Windows 跑全部測試，都 PASS。搜尋 `devdomain`，只有 `CHANGELOG.md` 可以提到是從那裡來的。**
- [x] **Step 7: Commit：`加入說明、例子和自動測試`。**

### Task 5: DevDomain 先用旁邊的資料夾

這一步還沒有發布，改壞了也不會影響別人。

**Files:**
- Modify: 31 個 Go 檔，`internal/fsutil` 換成 `filesys`，`storage.Disk`、`storage.DiskOf` 換成 `filesys.Disk`、`filesys.DiskOf`
- Modify: `internal/storage/storage.go`（拿掉 `Disk`）、`storage_test.go`（拿掉 `TestDiskOf`）、`go.mod`（加 `require github.com/Mukula1221/Gokula v0.1.0`）、`.gitignore`（加 `go.work`、`go.work.sum`）
- Modify: `lang/app/*.json` 17 個檔，拿掉「這個系統不支援鎖定檔案」
- Delete: `internal/fsutil/`、`internal/storage/disk_unix.go`、`disk_windows.go`

**Interfaces:**
- Consumes: Task 1 到 3 的全部函式

- [x] **Step 1: 從 `main` 開 `feature/gokula-filesys`，把規劃檔和這份計畫一起 commit。**
- [x] **Step 2: 換掉引用。** 〔查過〕用複本試過，換完 Linux、Windows、macOS 都編得過，動到的套件在 Linux 上的測試也都過。
- [x] **Step 3: 在 DevDomain 建 `go.work`，列出 `.` 和 `../Gokula`，不提交。** container 只掛這兩個資料夾：

  ```powershell
  podman run --rm -v "${PWD}:/w/DevDomain" -v "${PWD}\..\Gokula:/w/Gokula" -w /w/DevDomain devdomain-dev go test ./...
  ```

- [x] **Step 4: 跑全部檢查。**
  - Linux：`go vet ./...`、`go test ./...`。分成幾組跑，電腦太忙時跟時間有關的測試會失敗，失敗的單獨重跑一次再判斷。
  - Windows：`internal/host` 底下的套件、`internal/edge/...`、`internal/storage` 編成測試執行檔在這台跑，不要在 DevDomain 的資料夾裡執行。
  - `node tools/check.mjs`。
- [x] **Step 5: 確認 `/api/state` 和 `internal/host/view` 的磁碟資料，JSON 名稱跟換之前一樣。**
- [x] **Step 6: Commit：`存檔、鎖定和磁碟空間改用 Gokula`。**

### Task 6: 發布 Gokula v0.1.0（先停下來問使用者）

版本發布之後不能改，只能再出新版。Go 會把第一次看到的內容記在[公開的檢查碼資料庫](https://proxy.golang.org)，標籤刪掉重打，別人會看到檢查碼不符的錯誤。

- [x] **Step 1: 把 Gokula 的全部內容檢查一遍**：沒有這台電腦的路徑、公司名稱、信箱。列出說明檔和對外的函式給使用者看。
- [x] **Step 2: 停下來問。** 一次列清楚：建立公開的 repo `Mukula1221/Gokula`、把 `feature/filesys` 壓成一個 commit 推上 `main`、下面的 repo 設定、測試都過之後打標籤 `v0.1.0`。使用者同意才往下做。
- [x] **Step 3: 建 repo，推 `main`。** 設定照 DevDomain：`main` 不能刪也不能強制覆蓋、打開私下回報漏洞、打開漏洞修補的 PR、關掉 wiki。
- [x] **Step 4: 等 Linux、Windows、macOS 的自動測試全部通過。** 有失敗就修好再推，還不打標籤。
- [x] **Step 5: 在 `main` 上打標籤 `v0.1.0`，推上去。**
- [x] **Step 6: 在全新的 container 確認別人裝得到**：空專案執行 `go get github.com/Mukula1221/Gokula/filesys@v0.1.0`，貼上說明的例子，`go run .` 印出 `saved`。打開 `https://pkg.go.dev/github.com/Mukula1221/Gokula/filesys`，看得到說明和例子。

### Task 7: DevDomain 換成發布的版本

**Files:**
- Create: `go.sum`
- Modify: `Dockerfile:20`、`.dockerignore`、`.github/workflows/ci.yml:72-73`、`.github/workflows/mac.yml:25-26`、`.github/dependabot.yml`、`CONTRIBUTING.md:68`、`README.md`、`docs/README.en.md`、`docs/README.ja.md`

- [x] **Step 1: 拿掉 `go.work`，執行 `go mod tidy`。** `go.mod` 只多 Gokula 一個，`go.sum` 只有 Gokula 的兩行。
- [x] **Step 2: 改建 image 的設定。** `Dockerfile` 改成 `COPY go.mod go.sum ./`，下一行 `RUN go mod download`。`.dockerignore` 加 `!go.sum`。
- [x] **Step 3: 改自動測試。** `ci.yml`、`mac.yml` 拿掉 `./internal/fsutil`。`dependabot.yml` 加 Go，只會提醒 Gokula 的新版，不用等 7 天，註解跟著改。
- [x] **Step 4: 改文件。** `CONTRIBUTING.md` 寫「除了自己的 Gokula，不用第三方的 Go 套件」。三份說明的「開發」加一段：怎麼用 `go.work` 同時改兩邊。
- [x] **Step 5: 重新跑全部檢查**：Task 5 的 Step 4、`node test/e2e.mjs`、`node test/windows.mjs`、`node test/linux.mjs`。一個一個跑，不要同時跑。跑完確認使用者的專案清單沒有多出測試的專案。
- [x] **Step 6: Commit：`改用發布的 Gokula v0.1.0`。**
- [x] **Step 7: 停下來檢討（D936），把 D946 到 D952 寫回規劃檔。** 回報命名、發布、說明哪裡不順，要不要先改再做容器管理。問使用者要不要合併到 `main`。

## 使用者怎麼驗收

1. 打開 `https://github.com/Mukula1221/Gokula`，說明看得懂，Actions 三種系統都是綠的。
2. 打開 `https://pkg.go.dev/github.com/Mukula1221/Gokula/filesys`，看得到三個功能的說明和例子。
3. DevDomain：用測試用的那一套（另外的 port，不動正在用的）新增一個網域、改設定、重新整理，都還在。「設定 → 儲存空間」看得到磁碟還剩多少。
