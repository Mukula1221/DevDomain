// 只用 docker run 把 image 開起來，沒有 compose，也沒有電腦上的背景程式。確認別人一行指令就跑得起來。
// 發版時每一種處理器的 image 都要先過這裡，才會放上去。
// 執行：node test/image.mjs <image> [--all]。--all 是六種電腦的背景程式都要有，自己建立的只有這台電腦的。
import assert from 'node:assert/strict'
import { execFileSync, spawnSync } from 'node:child_process'
import { createHash } from 'node:crypto'
import fs from 'node:fs'
import https from 'node:https'
import os from 'node:os'
import path from 'node:path'
import zlib from 'node:zlib'

const [image, ...rest] = process.argv.slice(2)
if (!image) {
  console.error('要寫 image 的名稱')
  process.exit(2)
}
const engine = process.env.DEVDOMAIN_ENGINE ?? ['docker', 'podman'].find((e) => spawnSync(e, ['ps']).status === 0)
const name = process.env.DEVDOMAIN_IMAGE_TEST_NAME ?? 'devdomain-image-test'
const base = Number(process.env.DEVDOMAIN_IMAGE_TEST_PORT ?? 19000)
const [secure, page] = [base + 443, base + 900]
const ui = `http://localhost:${page}`
const call = (...args) => execFileSync(engine, args, { encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'] }).trim()
const sleep = (ms) => new Promise((r) => setTimeout(r, ms))
const remove = () => {
  spawnSync(engine, ['rm', '-f', name])
  spawnSync(engine, ['volume', 'rm', name])
}
const send = async (method, url, body) => {
  const res = await fetch(ui + url, { method, headers: { 'Content-Type': 'application/json' }, body: body && JSON.stringify(body) })
  assert.ok(res.ok, `${method} ${url} 回應 ${res.status}`)
  return res
}
const state = async () => (await send('GET', '/api/state')).json()
async function ready() {
  let last
  for (let i = 0; i < 120; i++, await sleep(500)) {
    try {
      const now = await state()
      if (now.service.state === 'running') return now
      last = now.service.message
    } catch (e) {
      last = e.message
    }
  }
  throw new Error(`等了一分鐘還沒好：${last}\n${spawnSync(engine, ['logs', '--tail', '20', name], { encoding: 'utf8' }).stderr}`)
}
let ca
const open = (domain) =>
  new Promise((resolve, reject) => {
    const lookup = (_host, options, done) => (options.all ? done(null, [{ address: '127.0.0.1', family: 4 }]) : done(null, '127.0.0.1', 4))
    https.get(`https://${domain}:${secure}/`, { ca, lookup, agent: false, headers: { Host: domain } }, (res) => {
      let text = ''
      res.setEncoding('utf8').on('data', (d) => (text += d)).on('end', () => resolve(text))
    }).on('error', reject)
  })

let failed = 0
async function step(title, work) {
  try {
    await work()
    console.log(`  ok  ${title}`)
  } catch (e) {
    failed++
    console.log(`FAIL  ${title}\n      ${String(e.stack ?? e).split('\n').slice(0, 8).join('\n      ')}`)
  }
}

console.log(`用 ${engine} 測試 ${image}`)
remove()
try {
  await step('一行 docker run 就跑得起來，不用另外給權限', async () => {
    // container 裡照樣開 80、443 和 8900，只是接到這台電腦別的 port，才不會撞到正在用的
    call('run', '-d', '--name', name, '-p', `127.0.0.1:${secure}:443`, '-p', `127.0.0.1:${page}:8900`, '-v', `${name}:/data`, image)
    const now = await ready()
    assert.match(now.app.version, /^\d+\.\d+\.\d+$/)
    assert.equal(now.release.current, now.app.version)
    assert.equal(now.host.enabled, false, '沒有背景程式，畫面才會說明怎麼連接這台電腦')
    ca = await (await send('GET', '/api/cert/root.crt')).text()
  })
  await step('新增的網域用 https 打得開，重開之後還在', async () => {
    const { defaults } = await state()
    await send('POST', '/api/sites', { site: { ...defaults.site, domains: ['hello'], type: 'respond', body: 'hello from the container' } })
    assert.equal(await open('hello.localhost'), 'hello from the container')
    call('restart', '-t', '5', name)
    await ready()
    assert.equal(await open('hello.localhost'), 'hello from the container')
  })
  await step('給的安裝腳本會裝同一版', async () => {
    const { app } = await state()
    assert.ok((await (await send('GET', '/connect.ps1')).text()).includes(`$version = '${app.version}'`))
    assert.ok((await (await send('GET', '/connect.sh')).text()).includes(`version=${app.version} #`))
  })
  await step('裡面有電腦上要跑的背景程式，內容跟檢查碼一樣', () => {
    const system = { win32: 'windows' }[process.platform] ?? process.platform
    const mine = `${system}-${process.arch === 'x64' ? 'amd64' : process.arch}`
    const all = rest.includes('--all') ? ['windows-amd64', 'windows-arm64', 'darwin-amd64', 'darwin-arm64', 'linux-amd64', 'linux-arm64'] : [mine]
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'devdomain-image-'))
    try {
      for (const one of all) {
        const file = path.join(dir, one)
        call('cp', `${name}:/opt/devdomain/host/${one}.gz`, `${file}.gz`)
        const bytes = zlib.gunzipSync(fs.readFileSync(`${file}.gz`))
        assert.equal(createHash('sha256').update(bytes).digest('hex'), call('exec', name, 'cat', `/opt/devdomain/host/${one}.sha256`), one)
        if (one !== mine) continue
        const program = file + (system === 'windows' ? '.exe' : '')
        fs.writeFileSync(program, bytes, { mode: 0o755 })
        assert.equal(execFileSync(program, ['version'], { encoding: 'utf8' }).trim(), call('exec', name, 'devdomain', 'version').match(/DevDomain\s+(\S+)/)[1])
      }
    } finally {
      fs.rmSync(dir, { recursive: true, force: true })
    }
  })
  await step('不是用 root 跑，也沒有多餘的權限', () => {
    assert.equal(call('exec', name, 'id', '-u'), '1000')
    const caps = call('exec', name, 'sh', '-c', 'cat /proc/[0-9]*/status | grep CapEff | cut -f2 | sort -u').split('\n')
    assert.deepEqual(caps.filter((c) => !['0000000000000000', '0000000000000400'].includes(c)), [], '只有開 80 和 443 要用的那一項')
  })
} finally {
  remove()
}
console.log(failed ? `\n${failed} 項失敗` : '\n全部通過')
process.exit(failed ? 1 : 0)
