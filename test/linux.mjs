// 在獨立的 Linux 裡實際執行 devdomain.sh，再跑一次整體測試。在 Windows 和 macOS 上也能確認 Linux 沒有壞掉。
// 會開一個有特權的 container，裡面裝自己的 Docker，碰不到這台電腦的其他 container。測完全部刪掉。
// 執行：node test/linux.mjs。加 --keep 會留著下次用，不用重新下載和建立 image。
import { execFileSync, spawnSync } from 'node:child_process'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const root = path.dirname(path.dirname(fileURLToPath(import.meta.url)))
const name = 'devdomain-linux'
const engine = process.env.DEVDOMAIN_ENGINE ?? ['docker', 'podman'].find((e) => spawnSync(e, ['ps']).status === 0)
const call = (...args) => execFileSync(engine, args, { encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'] })
const sleep = (ms) => new Promise((r) => setTimeout(r, ms))
const remove = () => {
  spawnSync(engine, ['rm', '-f', name])
  if (!process.argv.includes('--keep')) for (const what of [['volume', 'rm', name], ['rmi', name]]) spawnSync(engine, what)
}

/** 在那台 Linux 裡執行，回傳結束代碼和印出來的內容。 */
function sh(script) {
  const r = spawnSync(engine, ['exec', '-e', 'DEVDOMAIN_LANG=zh-TW', name, 'bash', '-c', `cd /root/DevDomain && ${script}`], { encoding: 'utf8' })
  return { code: r.status, text: r.stdout + r.stderr }
}

let failed = 0
function step(title, script, ok) {
  const start = Date.now()
  const got = sh(script)
  const good = got.code === 0 && ok.test(got.text)
  if (!good) failed++
  console.log(good ? `  ok  ${title} (${((Date.now() - start) / 1000).toFixed(1)}s)` : `FAIL  ${title}（結束代碼 ${got.code}）\n${got.text.split('\n').slice(-30).join('\n')}`)
}

const page = "curl -s -o /dev/null -w '%{http_code}' https://devdomain.localhost"
const demo = `rm -rf /tmp/demo && mkdir -p /tmp/demo/web && cd /tmp/demo && git init -q && cd web && echo '{"scripts":{"dev":"node server.mjs"}}' > package.json
echo 'import http from "node:http"; http.createServer((q, s) => s.end("demo")).listen(+process.argv[2], "127.0.0.1")' > server.mjs
/root/DevDomain/devdomain.sh run node server.mjs {port} & pid=$!
for i in $(seq 40); do [ "$(curl -sk https://demo.localhost)" = demo ] && break; sleep 0.25; done
curl -sk https://demo.localhost; kill $pid; wait $pid; echo " 結束代碼 $?，還有 $(pgrep -f '^node server.mjs' | wc -l) 個執行中"`
// 同一台電腦上的第二套，放在別的資料夾，名稱和 port 都換掉
const second = 'cd /root/second && export DEVDOMAIN_NAME=second DEVDOMAIN_HTTP_PORT=8180 DEVDOMAIN_HTTPS_PORT=8543 DEVDOMAIN_UI_PORT=8910 DEVDOMAIN_HOST_PORT=8911'
// 沒有 Mac 可以測，用假的 uname 和 security 看會刪掉哪一張憑證。第一張是第一套的，第二張是第二套的
const mac = `mkdir -p /tmp/mac && cd /tmp/mac && printf '#!/bin/sh\\necho Darwin\\n' > uname && cat > security <<'X' && chmod +x uname security
#!/bin/sh
case $1 in find-certificate) sed 's/^/SHA-1 hash: /' /tmp/mac/keys ;; delete-certificate) echo "刪掉第 $(grep -n "$3" /tmp/mac/keys | cut -d: -f1) 張" ;; esac
X
for n in devdomain second; do docker exec $n devdomain cert | openssl x509 -noout -fingerprint -sha1 | sed 's/.*=//; s/://g'; done > keys`
const local = 'mkdir -p ~/.local/bin && export PATH="$HOME/.local/bin:$PATH"'

try {
  spawnSync(engine, ['rm', '-f', name])
  call('build', '-q', '-t', name, '-f', path.join(root, 'test', 'linux.Dockerfile'), path.join(root, 'test'))
  call('run', '-d', '--privileged', '--name', name, '-v', `${root}:/src:ro`, '-v', `${name}:/var/lib/docker`, name)
  for (let i = 0; spawnSync(engine, ['exec', name, 'docker', 'info']).status !== 0; i++) {
    if (i === 60) throw new Error(`無法使用那台 Linux 的 Docker：\n${call('logs', '--tail', '20', name)}`)
    await sleep(500)
  }
  // 加了 --keep 時會留著以前版本的 image，下面數有幾個 image 時會多算
  call('exec', name, 'sh', '-c', 'docker images -q ghcr.io/mukula1221/devdomain | sort -u | xargs -r docker rmi -f')
  call('exec', name, 'sh', '-c', 'mkdir -p /root/DevDomain && tar cf - -C /src --exclude=./host --exclude=./.git --exclude=./frontend/node_modules . | tar xf - -C /root/DevDomain')
  step('devdomain.sh doctor：還沒啟動時說明要做什麼', './devdomain.sh doctor; true', /DevDomain 未執行\n +請執行 .\/devdomain.sh up/)
  step('devdomain.sh doctor：中文以外的語言說英文', 'DEVDOMAIN_LANG= LANG=de_DE.UTF-8 ./devdomain.sh doctor; true', /DevDomain isn't running\n +Run .\/devdomain.sh up/)
  // 加了 --keep 時會留著上次的 image，版本號沒變就不會自己重建
  step('devdomain.sh up：建立 image 並啟動', "./devdomain.sh up --build && curl -s -o /dev/null -w '管理畫面 %{http_code}' http://localhost:8900", /管理畫面 200/)
  step('trust 之後不會有憑證警告，untrust 之後恢復', `${page}; ./devdomain.sh trust && ${page} && ./devdomain.sh untrust && ! ${page}`, /^000[^]*200[^]*000(?!\d)/) // Ubuntu 最後還會印警告
  step('devdomain.sh run：接上專案，停掉指令 server 也會停', demo, /^[^]*demo 結束代碼 143，還有 0 個執行中/)
  step('devdomain.sh doctor：一切正常', './devdomain.sh trust >/dev/null 2>&1; ./devdomain.sh doctor', /信任憑證[^]*自動偵測專案正常/)
  step('再放一套，兩套的憑證都信任', `cp -r /root/DevDomain /root/second && rm -rf /root/second/host && ${second} && ./devdomain.sh up && ./devdomain.sh trust && ${page}:8543 && ${page}`, /200200/)
  step('macOS 的 untrust：還有別套時只刪自己的憑證', `${mac}; ${second} && PATH="/tmp/mac:$PATH" ./devdomain.sh untrust`, /^刪掉第 2 張\s+已移除。\s*$/)
  step('移除第二套，第一套不受影響', `(${second} && ./devdomain.sh uninstall --yes) && ${page} && echo "，還有 $(docker images -q ghcr.io/mukula1221/devdomain | wc -l) 個 image"`, /200，還有 1 個 image/)
  step('devdomain.sh down：全部停掉', './devdomain.sh down; echo "剩下 $(docker ps -q | wc -l) 個 container、$(pgrep -f "^/root/DevDomain/host/devdomain-host" | wc -l) 個程式"', /剩下 0 個 container、0 個程式/)
  step('用 docker run 直接開的會換過來，設定和 port 都留著', `image=$(docker compose config --images) && docker run -d --name devdomain -p 127.0.0.1:8443:8443 -p 127.0.0.1:8900:8900 -e DEVDOMAIN_HTTPS_PORT=8443 "$image" >/dev/null && until docker exec devdomain devdomain status --quiet; do sleep 0.5; done && docker exec devdomain devdomain add hello type=respond body=kept && ./devdomain.sh up && curl -sk https://hello.localhost:8443 && cat .env && rm .env && ./devdomain.sh down && docker volume rm devdomain_data`, /移轉[^]*kept[^]*DEVDOMAIN_HTTPS_PORT=8443/)
  step('container 一開起來就停掉時，馬上說原因，不等一分鐘', `image=$(docker compose config --images) && broken=broken:\${image##*:} && printf 'FROM %s\\nENTRYPOINT ["sh", "-c", "echo 壞掉了; exit 1"]\\n' "$image" | docker build -q -t "$broken" - >/dev/null && ! DEVDOMAIN_IMAGE=broken timeout 40 ./devdomain.sh up && ./devdomain.sh down && docker rmi "$broken"`, /壞掉了[^]*啟動後隨即停止/)
  step('devdomain.sh install：憑證沒有加進去，後面還是照做', `${local}; mkdir -p /tmp/no && printf '#!/bin/sh\\nexit 1\\n' > /tmp/no/update-ca-certificates && chmod +x /tmp/no/update-ca-certificates; PATH="/tmp/no:$PATH" ./devdomain.sh install; devdomain server --json`, /未信任憑證時仍可使用[^]*\[/)
  step('devdomain.sh install 再 uninstall：什麼都不留', `${local}; ./devdomain.sh install >/dev/null 2>&1; (cd /tmp && devdomain server --json) || exit 1; ./devdomain.sh uninstall --yes && [ ! -e ~/.local/bin/devdomain ] && echo "剩下 $(docker ps -aq | wc -l) 個 container、$(docker volume ls -q | grep -c devdomain) 個 volume、$(docker images -q ghcr.io/mukula1221/devdomain | wc -l) 個 image，$(ls -d host 2>/dev/null | wc -l) 個 host"`, /剩下 0 個 container、0 個 volume、0 個 image，0 個 host/)
  step('再建立一次 image，給下面的整體測試用', './devdomain.sh up && ./devdomain.sh down', /Removed/)
  if (spawnSync(engine, ['exec', '-w', '/root/DevDomain', name, 'node', 'test/e2e.mjs'], { stdio: 'inherit' }).status !== 0) failed++
} finally {
  remove()
}
console.log(failed ? `Linux 上有 ${failed} 項失敗` : 'Linux 上全部通過')
process.exit(failed ? 1 : 0)
