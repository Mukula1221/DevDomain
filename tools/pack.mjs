// 把目前的 commit 打包成 zip 和 tar.gz，附上檢查碼和說明檔，放在 dist。還沒提交的修改不會進去。
// 執行：node tools/pack.mjs。發版時加 --image ghcr.io/…@sha256:…，說明檔才會寫上建好的 image。
//
// 說明檔 devdomain.json 給更新和一行指令的安裝用：最新是哪一版、檔案的檢查碼、image 的雜湊、最近幾版改了什麼。
import { execFileSync } from 'node:child_process'
import { createHash } from 'node:crypto'
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const NOTES = 15 // 說明檔放最近幾版。跳過好幾版才更新的人，也看得到中間改了什麼

process.chdir(path.dirname(path.dirname(fileURLToPath(import.meta.url))))
const version = /^\s+VERSION: (\S+)$/m.exec(fs.readFileSync('compose.yaml', 'utf8'))[1]
const option = process.argv.indexOf('--image')
const [, image, digest] = option > 0 ? (/^([a-z0-9][a-z0-9./_-]*)@(sha256:[0-9a-f]{64})$/.exec(process.argv[option + 1]) ?? []) : [null, '', '']
if (image === undefined) {
  console.error('--image 要寫成 ghcr.io/…@sha256:…')
  process.exit(2)
}
const name = `DevDomain-${version}`
fs.mkdirSync('dist', { recursive: true })

// 更新時要知道舊版有哪些檔案，才能把新版不要的刪掉
const files = execFileSync('git', ['ls-tree', '-r', '--name-only', '-z', 'HEAD'], { encoding: 'utf8' }).split('\0').filter(Boolean)
const list = path.join('dist', 'files.txt') // 寫在指令裡的話，Windows 會嫌太長
fs.writeFileSync(list, `${[...files, 'files.txt'].sort().join('\n')}\n`)
const pack = (format, ending) => {
  const file = path.join('dist', `${name}.${ending}`)
  execFileSync('git', ['archive', `--format=${format}`, `--prefix=${name}/`, `--add-file=${list}`, '-o', file, 'HEAD'], { stdio: 'inherit' })
  const bytes = fs.readFileSync(file)
  const sha256 = createHash('sha256').update(bytes).digest('hex')
  fs.writeFileSync(`${file}.sha256`, `${sha256}  ${path.basename(file)}\n`)
  console.log(`${file}，${(bytes.length / 1024).toFixed(0)} KB`)
  return { name: path.basename(file), sha256, size: bytes.length }
}
const zip = pack('zip', 'zip')
pack('tar.gz', 'tar.gz')
fs.rmSync(list) // dist 裡的檔案都會放上 Release

const log = execFileSync('git', ['show', 'HEAD:CHANGELOG.md'], { encoding: 'utf8' }).split(/^## /m).slice(1)
const notes = log.slice(0, NOTES).map((part) => {
  const [, number, date] = /^(\S+) - (\S+)/.exec(part)
  return { version: number, date, text: part.slice(part.indexOf('\n')).trim() }
})
const manifest = { version, date: notes[0].date, zip, image: image ? { name: image, digest } : { name: '', digest: '' }, notes }
fs.writeFileSync('dist/devdomain.json', `${JSON.stringify(manifest, null, 2)}\n`)
// 用固定的名稱放在 Release，網址才能寫 latest
for (const ending of ['ps1', 'sh']) fs.copyFileSync(`scripts/install.${ending}`, `dist/install.${ending}`)
