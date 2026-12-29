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
const repo = 'https://github.com/Mukula1221/DevDomain'
const releases = `${repo}/releases`
console.log(`${part.slice(part.indexOf('\n')).trim()}

## 怎麼安裝

先開 Docker Desktop，或執行 \`podman machine start\`，再執行一行指令 / Start Docker Desktop or run \`podman machine start\`, then run one line:

\`\`\`powershell
# Windows (PowerShell)
irm ${releases}/latest/download/install.ps1 | iex
\`\`\`

\`\`\`sh
# macOS, Linux
curl -fsSL ${releases}/latest/download/install.sh | sh
\`\`\`

只用 container 的話 / Or just the container:

\`\`\`sh
docker run -d --name devdomain --restart unless-stopped -p 127.0.0.1:80:80 -p 127.0.0.1:443:443 -p 127.0.0.1:443:443/udp -p 127.0.0.1:8900:8900 -v devdomain_data:/data ghcr.io/mukula1221/devdomain:${version}
\`\`\`

其他裝法寫在 [README](${repo}/blob/main/README.md#開始用)。Other ways to install are in the [English README](${repo}/blob/main/docs/README.en.md).

## 從舊版更新

0.17.0 之後，按畫面上的「更新」就好。0.16.0 以前的，在原本的資料夾打開 PowerShell 執行下面這一行，會直接換成新版。設定、專案清單和憑證都會留著。

**Update:** from 0.17.0 on, click “Update” on the page. For 0.16.0 and earlier, open PowerShell in the folder you already use and run this line. It replaces the old version there. Your settings, projects and certificate are kept.

\`\`\`powershell
$env:DEVDOMAIN_FOLDER = "$PWD"; irm ${releases}/latest/download/install.ps1 | iex
\`\`\`

macOS、Linux：

\`\`\`sh
curl -fsSL ${releases}/latest/download/install.sh | DEVDOMAIN_FOLDER="$PWD" sh
\`\`\`

## 確認檔案沒有被改過

用 \`.sha256\` 核對，或用 [GitHub CLI](https://cli.github.com/) 確認是這個專案打包的 / Verify the download:

\`\`\`
gh attestation verify DevDomain-${version}.zip --repo Mukula1221/DevDomain
gh attestation verify oci://ghcr.io/mukula1221/devdomain:${version} --repo Mukula1221/DevDomain
\`\`\``)
