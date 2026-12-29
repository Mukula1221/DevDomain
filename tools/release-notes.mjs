// 印出 GitHub Release 的說明：這一版改了什麼，還有怎麼安裝。
// 執行：node tools/release-notes.mjs v0.5.0
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const root = path.dirname(path.dirname(fileURLToPath(import.meta.url)))
const version = (process.argv[2] ?? '').replace(/^v/, '')
const part = fs.readFileSync(path.join(root, 'CHANGELOG.md'), 'utf8').split(/^## /m).find((p) => p.startsWith(`${version} - `))
if (!version || !part) {
  console.error(`CHANGELOG.md 裡沒有「${version}」這一版`)
  process.exit(1)
}
console.log(`${part.slice(part.indexOf('\n')).trim()}

## 怎麼安裝

1. 先開 Docker Desktop，或執行 \`podman machine start\`。
2. 下載 \`DevDomain-${version}.zip\`，解壓縮到固定的資料夾。
3. Windows 雙擊 \`install.cmd\`，macOS 和 Linux 執行 \`./devdomain.sh install\`。第一次要建立 image，大約幾分鐘。

**Install:** start Docker Desktop or run \`podman machine start\`. Download \`DevDomain-${version}.zip\` and extract it to a folder you won't move. On Windows, double-click \`install.cmd\`. On macOS and Linux, run \`./devdomain.sh install\`. More in the [English README](https://github.com/Mukula1221/DevDomain/blob/main/docs/README.en.md).

## 從舊版更新

把舊資料夾裡的 \`host\` 和 \`.env\` 複製到新的資料夾，再執行一次安裝。設定和憑證都會留著。

**Update:** copy \`host\` and \`.env\` from the old folder to the new one, then install again. Your settings and certificate are kept.

## 確認檔案沒有被改過

用 \`.sha256\` 核對，或用 [GitHub CLI](https://cli.github.com/) 確認是這個專案打包的 / Verify the download:

\`\`\`
gh attestation verify DevDomain-${version}.zip --repo Mukula1221/DevDomain
\`\`\``)
