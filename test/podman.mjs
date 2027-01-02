// 在獨立的 Fedora 裡用 podman 執行 devdomain.sh，系統管理員和一般使用者各一次。
// 一般使用者的 container 只連得到這台電腦對外的位址，要確認網域打得開，而且別台電腦連不進來。
// 執行：node test/podman.mjs <image>，要先建好有 linux-amd64 的 devdomain-host 的 image
import { execFileSync, spawnSync } from 'node:child_process'
import fs from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const image = process.argv[2]
if (!image) {
  console.log('要寫是哪個 image，例如 node test/podman.mjs ghcr.io/mukula1221/devdomain:0.29.0')
  process.exit(2)
}
const root = path.dirname(path.dirname(fileURLToPath(import.meta.url)))
const engine = process.env.DEVDOMAIN_ENGINE ?? ['docker', 'podman'].find((e) => spawnSync(e, ['ps']).status === 0)
const name = 'devdomain-podman-test'
const call = (...args) => execFileSync(engine, args, { encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'] })
const work = fs.realpathSync.native(fs.mkdtempSync(path.join(os.tmpdir(), 'devdomain-podman-')))
fs.chmodSync(work, 0o755) // 裡面的一般使用者也要讀得到

fs.writeFileSync(path.join(work, 'try.sh'), `# try.sh <設定> <網址的 port> <專案平常的 port>
cd && podman load -q -i /work/image.tar > /dev/null
app=$HOME/DevDomain && mkdir -p "$app" demo
tar cf - -C /src --exclude=./host --exclude=./.git --exclude=./frontend/node_modules . 2>/dev/null | tar xf - -C "$app"
printf 'DEVDOMAIN_IMAGE=${image.replace(/:[^:/]+$/, '')}\\nDEVDOMAIN_LANG=zh-TW\\n%b' "$1" > "$app/.env"
"$app/devdomain.sh" up || exit 1
cd demo && git init -q -b main . && echo '{"scripts":{"dev":"node server.mjs"}}' > package.json
echo 'import http from "node:http"; http.createServer((q, s) => s.end("demo")).listen(+process.argv[2], "127.0.0.1")' > server.mjs
"$app/devdomain.sh" server add "$PWD" command='node server.mjs {port}' port=$3 && "$app/devdomain.sh" server start demo
echo "得到 $(curl -sk --max-time 10 "https://demo.localhost$2/")"
`)

let failed = 0
const check = (title, ok, said) => {
  if (!ok) failed++
  console.log(ok ? `  ok  ${title}` : `FAIL  ${title}\n${said.split('\n').slice(-20).join('\n')}`)
}
try {
  spawnSync(engine, ['rm', '-f', name])
  call('save', '-o', path.join(work, 'image.tar'), image)
  fs.chmodSync(path.join(work, 'image.tar'), 0o644)
  call('run', '-d', '--privileged', '--name', name, '-v', `${work}:/work:ro`, '-v', `${root}:/src:ro`, 'quay.io/podman/stable', 'sleep', '3600')
  call('exec', name, 'dnf', 'install', '-yq', 'podman-compose', 'git', 'nodejs', 'iproute', 'procps-ng')
  const at = (user, ...args) => {
    const r = spawnSync(engine, ['exec', '-u', user, name, 'bash', '/work/try.sh', ...args], { encoding: 'utf8' })
    return r.stdout + r.stderr
  }
  const admin = at('root', '', '', '3400')
  check('系統管理員', admin.includes('得到 demo'), admin)
  const normal = at('podman', 'DEVDOMAIN_HTTP_PORT=8480\\nDEVDOMAIN_HTTPS_PORT=8443\\nDEVDOMAIN_UI_PORT=8920\\nDEVDOMAIN_HOST_PORT=8921\\n', ':8443', '3500')
  check('一般使用者', normal.includes('得到 demo'), normal)

  const [address] = call('exec', name, 'ip', '-4', '-o', 'addr', 'show', 'eth0').match(/\d+\.\d+\.\d+\.\d+/)
  const visit = (...where) => spawnSync(engine, [...where, 'curl', '-s', '-o', '/dev/null', '-w', '%{http_code}', '--max-time', '5', `http://${address}:8921/`], { encoding: 'utf8' }).stdout
  check('對外的位址，自己連得到', visit('exec', name) !== '000', visit('exec', name))
  const other = visit('run', '--rm', '--entrypoint', '', 'quay.io/podman/stable')
  check('對外的位址，別台電腦連不進來', other === '000', `得到 ${other}`)
} catch (e) {
  check('準備', false, `${e.message}\n${e.stderr ?? ''}`)
} finally {
  spawnSync(engine, ['rm', '-f', name])
  fs.rmSync(work, { recursive: true, force: true })
}
console.log(failed ? `\n${failed} 項失敗` : '\n全部通過')
process.exit(failed ? 1 : 0)
