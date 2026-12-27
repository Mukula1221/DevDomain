// 把目前的 commit 打包成 zip，附上檢查碼，放在 dist。還沒提交的修改不會進去。
// 執行：node tools/pack.mjs
import { execFileSync } from 'node:child_process'
import { createHash } from 'node:crypto'
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

process.chdir(path.dirname(path.dirname(fileURLToPath(import.meta.url))))
const version = /^\s+VERSION: (\S+)$/m.exec(fs.readFileSync('compose.yaml', 'utf8'))[1]
const name = `DevDomain-${version}`
fs.mkdirSync('dist', { recursive: true })
const file = path.join('dist', `${name}.zip`)
execFileSync('git', ['archive', '--format=zip', `--prefix=${name}/`, '-o', file, 'HEAD'], { stdio: 'inherit' })
fs.writeFileSync(`${file}.sha256`, `${createHash('sha256').update(fs.readFileSync(file)).digest('hex')}  ${name}.zip\n`)
console.log(`${file}，${(fs.statSync(file).size / 1024).toFixed(0)} KB`)
