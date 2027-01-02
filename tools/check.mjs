// 檢查版本號、檔案格式、訊息裡的按鈕名稱和流程檔。CI 每次都會跑。
// 執行：node tools/check.mjs。發版時加 --tag v0.5.0，確認標籤跟版本號一樣。
import { execFileSync } from 'node:child_process'
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { checkWords } from './lang.mjs'
import { missingNames } from './names.mjs'

process.chdir(path.dirname(path.dirname(fileURLToPath(import.meta.url))))
const problems = []
const need = (ok, message) => ok || problems.push(message)
const read = (file) => fs.readFileSync(file, 'utf8')
const files = execFileSync('git', ['ls-files', '-co', '--exclude-standard'], { encoding: 'utf8' }).trim().split('\n').filter((f) => fs.existsSync(f))

// 版本號以 compose.yaml 為準
const compose = read('compose.yaml')
const version = /^\s+VERSION: (\S+)$/m.exec(compose)?.[1] ?? ''
need(/^\d+\.\d+\.\d+$/.test(version), `compose.yaml 的 VERSION 要像 0.5.0，現在是「${version}」`)
need(compose.includes(`image: \${DEVDOMAIN_IMAGE:-ghcr.io/mukula1221/devdomain}:${version}\n`), `compose.yaml 的 image 標籤不是 ${version}`)
const readmes = files.filter((f) => /(^|\/)README(\.\S+)?\.md$/.test(f))
for (const file of readmes) for (const [, found] of read(file).matchAll(/devdomain:(\d+\.\d+\.\d+)/g)) need(found === version, `${file} 寫的 image 是 ${found}，不是 ${version}`)

const log = [...read('CHANGELOG.md').matchAll(/^## (.+)$/gm)].map(([, title]) => title)
need(log[0]?.startsWith(`${version} - `), `CHANGELOG.md 最上面不是 ${version}`)
const numbers = log.map((title) => {
  need(/^\d+\.\d+\.\d+ - \d{4}-\d{2}-\d{2}$/.test(title), `CHANGELOG.md 的「${title}」要像「0.5.0 - 2026-12-27」`)
  return title.split(' ')[0].split('.').map(Number)
})
for (let i = 1; i < numbers.length; i++) {
  const [a, b] = [numbers[i - 1], numbers[i]]
  const at = a.findIndex((n, k) => n !== b[k])
  need(at >= 0 && a[at] > b[at], `CHANGELOG.md 的順序不對：${b.join('.')} 要比 ${a.join('.')} 舊`)
}
const tag = process.argv.indexOf('--tag')
if (tag > 0) need(process.argv[tag + 1] === `v${version}`, `標籤 ${process.argv[tag + 1]} 跟版本號 ${version} 不一樣`)

// 換行和編碼不對時，Windows 或 Linux 會執行不起來
for (const file of files) {
  if (/\.(png|webp|ico|syso|woff2?)$/.test(file)) continue
  const bytes = fs.readFileSync(file)
  const text = bytes.toString('utf8')
  const fromWeb = file === 'scripts/install.ps1' // 直接從網路讀進 PowerShell 執行的，不能有 BOM，也不能有中文
  if (/\.ps1$/.test(file) && !fromWeb) need(bytes.subarray(0, 3).equals(Buffer.from([0xef, 0xbb, 0xbf])), `${file} 少了 BOM，舊版 PowerShell 會把中文讀成亂碼`)
  if (/\.cmd$/.test(file) || fromWeb) need(/^[\x00-\x7f]*$/.test(text), `${file} 不能有中文，會讀成亂碼`)
  if (/\.(cmd|ps1)$/.test(file)) need(!/[^\r]\n/.test(text), `${file} 要用 CRLF 換行`)
  else need(!text.includes('\r'), `${file} 要用 LF 換行`)
  need(!/[A-Za-z]:[\\/]+Users[\\/]+(?!<)[\w.-]+/.test(text), `${file} 裡有這台電腦的資料夾位置`)
}
const modes = execFileSync('git', ['ls-files', '-s', 'devdomain.sh'], { encoding: 'utf8' })
need(modes.startsWith('100755'), 'devdomain.sh 沒有執行權限。執行 git update-index --chmod=+x devdomain.sh')

// 跟 Caddy 有關的都收在 backend/internal/caddy，其他地方只能透過這兩個入口。之後要加別的伺服器軟體時，才知道要改哪裡
need(files.some((f) => f.startsWith('backend/internal/caddy/')), '找不到 backend/internal/caddy，資料夾搬過的話 tools/check.mjs 也要改')
for (const file of files.filter((f) => f.endsWith('.go') && !f.startsWith('backend/internal/caddy/'))) {
  for (const [, inside] of read(file).matchAll(/"devdomain\/(internal\/caddy\/[^"]+)"/g)) need(inside === 'internal/caddy/supervisor', `${file} 不能直接用 ${inside}，要透過 backend/internal/caddy`)
}

problems.push(...missingNames(files, read), ...checkWords(files, read))

// 提示頁讀不到 languages.json，自己寫了一份
const languages = Object.entries(JSON.parse(read('backend/lang/languages.json'))).map(([base, l]) => [base, l.code])
const known = [...(/\$known := dict ([^}]*)\}\}/.exec(read('backend/pages/notice.html'))?.[1] ?? '').matchAll(/"([^"]+)" "([^"]+)"/g)].map(([, base, code]) => [base, code])
need(JSON.stringify(known.sort()) === JSON.stringify(languages.sort()), 'backend/pages/notice.html 的 $known 跟 backend/lang/languages.json 不一樣')

// 標籤可以被改成別的內容，固定在 commit 才不會執行到被換掉的 Action
for (const file of files.filter((f) => f.startsWith('.github/workflows/'))) {
  for (const [line, target] of read(file).matchAll(/^\s*-?\s*uses:\s*(\S+).*$/gm)) {
    need(target.startsWith('./') || (/@[0-9a-f]{40}$/.test(target) && /# v\d/.test(line)), `${file} 的 ${target} 要固定在 commit，後面註明版本`)
  }
}

if (problems.length > 0) {
  console.error(problems.map((p) => `✗ ${p}`).join('\n'))
  process.exit(1)
}
console.log(`${version} 檢查通過，看了 ${files.length} 個檔案`)
