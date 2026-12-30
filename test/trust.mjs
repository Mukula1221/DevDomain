// 在好幾種 Linux 裡實際執行 devdomain.sh 的 trust 和 untrust，看系統的憑證清單有沒有跟著變。
// docker 換成假的，只負責交出根憑證，不會動到正在用的那一套，也不會動到這台電腦的憑證。
// 執行：node test/trust.mjs
import { execFile, spawnSync } from 'node:child_process'
import fs from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { promisify } from 'node:util'

const root = path.dirname(path.dirname(fileURLToPath(import.meta.url)))
const engine = process.env.DEVDOMAIN_ENGINE ?? ['docker', 'podman'].find((e) => spawnSync(e, ['ps']).status === 0)
const run = promisify(execFile)
const work = fs.realpathSync.native(fs.mkdtempSync(path.join(os.tmpdir(), 'devdomain-trust-')))
const write = (name, text) => fs.writeFileSync(path.join(work, name), text, { mode: 0o755 })

// 裡面有哪些指令，每一種 Linux 不一樣。最小的 image 沒有憑證清單，先裝起來
const systems = {
  Debian: ['docker.io/library/debian:stable-slim', 'apt-get update -q && apt-get install -yq ca-certificates libnss3-tools'],
  Alpine: ['docker.io/library/alpine:3', 'apk add -q ca-certificates nss-tools'],
  Fedora: ['docker.io/library/fedora:latest', 'dnf install -yq nss-tools'],
  Arch: ['docker.io/library/archlinux:latest', 'pacman -Sy --noconfirm --needed nss ca-certificates'],
  openSUSE: ['docker.io/opensuse/leap:15.6', 'zypper -nq install ca-certificates mozilla-nss-tools'],
}

write('docker', `#!/bin/sh
case "$*" in ps*) ;; *' cert') cat /work/ca.pem ;; *) exit 1 ;; esac
`)
// 假的 Windows 程式，記下收到什麼
write('certutil.exe', '#!/bin/sh\necho "certutil $*" >> /tmp/windows\n')
write('explorer.exe', '#!/bin/sh\necho "explorer $*" >> /tmp/windows\nexit 1\n') // 真的也一律回傳 1
write('wslpath', '#!/bin/sh\necho "W:$2"\n')
write('test.sh', `#!/bin/sh
export DEVDOMAIN_LANG=zh-TW PATH="/fake:$PATH" HOME=/root
mkdir -p /fake /root/.config/mozilla/firefox/a.default "/root/.var/app/org.mozilla.firefox/.mozilla/firefox/b.default" && cp /work/docker /fake/
for db in /root/.config/mozilla/firefox/a.default "/root/.var/app/org.mozilla.firefox/.mozilla/firefox/b.default"; do certutil -d "sql:$db" -N --empty-password; done
line=$(sed -n 5p /work/ca.pem)
# 系統整理好、給程式讀的那幾個檔案。自己放進去的那一份不算
listed() { grep -rlF "$line" /etc/ssl/certs/ca-certificates.crt /etc/pki/ca-trust/extracted /etc/ca-certificates/extracted /var/lib/ca-certificates 2>/dev/null | grep -q .; }
browsers() { for db in /root/.config/mozilla/firefox/a.default "/root/.var/app/org.mozilla.firefox/.mozilla/firefox/b.default"; do certutil -d "sql:$db" -L 2>/dev/null | grep -c DevDomain; done | paste -sd,; }
fail() { echo "FAIL $*"; exit 1; }
sh /src/devdomain.sh trust > /tmp/out 2>&1 || fail "trust：$(cat /tmp/out)"
listed || fail "trust 之後系統的清單裡沒有：$(cat /tmp/out)"
[ "$(browsers)" = 1,1 ] || fail "Firefox 的清單是 $(browsers)：$(cat /tmp/out)"
sh /src/devdomain.sh untrust > /tmp/out 2>&1 || fail "untrust：$(cat /tmp/out)"
listed && fail "untrust 之後系統的清單裡還有"
[ "$(browsers)" = 0,0 ] || fail "untrust 之後 Firefox 的清單是 $(browsers)"
[ ! -e /tmp/windows ] || fail "不是 WSL 不能執行 Windows 的程式"

cp /work/*.exe /work/wslpath /fake/
export WSL_DISTRO_NAME=Test
sh /src/devdomain.sh trust > /tmp/out 2>&1 || fail "WSL 的 trust：$(cat /tmp/out)"
grep -q '^certutil -user -addstore Root W:/' /tmp/windows || fail "瀏覽器在 Windows 上，也要加進 Windows 的清單：$(cat /tmp/windows /tmp/out)"
sh /src/devdomain.sh open > /tmp/out 2>&1 || fail "WSL 的 open：$(cat /tmp/out)"
grep -q '^explorer http://localhost:8900$' /tmp/windows || fail "要用 Windows 的瀏覽器打開：$(cat /tmp/windows /tmp/out)"
sh /src/devdomain.sh untrust > /tmp/out 2>&1 || fail "WSL 的 untrust：$(cat /tmp/out)"
grep -q "^certutil -user -delstore Root $(cat /work/sha1)$" /tmp/windows || fail "Windows 的也要移除：$(cat /tmp/windows)"
echo ok
`)

let failed = 0
try {
  // 測試用的根憑證，用完就丟
  await run(engine, ['run', '--rm', '-v', `${work}:/work`, systems.Alpine[0], 'sh', '-c', 'apk add -q openssl && openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 2 -subj "/CN=DevDomain Local CA - test" -keyout /dev/null -out /work/ca.pem 2>/dev/null && openssl x509 -in /work/ca.pem -noout -fingerprint -sha1 | sed "s/.*=//; s/://g" | tr A-F a-f > /work/sha1'])
  await Promise.all(Object.entries(systems).map(async ([name, [image, prepare]]) => {
    const { stdout, stderr } = await run(engine, ['run', '--rm', '-v', `${work}:/work:ro`, '-v', `${root}:/src:ro`, image, 'sh', '-c', `(${prepare}) >/tmp/prepare 2>&1 || { tail -5 /tmp/prepare; exit 1; }; sh /work/test.sh`]).catch((e) => e)
    const good = stdout?.trimEnd().endsWith('ok')
    if (!good) failed++
    console.log(good ? `  ok  ${name}` : `FAIL  ${name}\n${`${stdout ?? ''}${stderr ?? ''}`.trim().split('\n').slice(-12).join('\n')}`)
  }))
} finally {
  fs.rmSync(work, { recursive: true, force: true })
}
console.log(failed ? `\n${failed} 種失敗` : '\n全部通過')
process.exit(failed ? 1 : 0)
