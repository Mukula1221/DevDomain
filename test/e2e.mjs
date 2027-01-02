// 對真的 container 跑的整體測試。用獨立的 container、volume 和 port，不會動到平常用的那一套。
// 執行：node test/e2e.mjs（要先建好 image：devdomain up --build）
import assert from 'node:assert/strict'
import { execFile, execFileSync, spawn } from 'node:child_process'
import crypto from 'node:crypto'
import fs from 'node:fs'
import http from 'node:http'
import https from 'node:https'
import net from 'node:net'
import os from 'node:os'
import path from 'node:path'
import tls from 'node:tls'
import { fileURLToPath } from 'node:url'
import { promisify } from 'node:util'
import zlib from 'node:zlib'

const root = path.dirname(path.dirname(fileURLToPath(import.meta.url)))
process.env.DEVDOMAIN_LANG = 'zh-TW' // 不管在哪一台電腦跑，訊息都是中文的才比得到
// 測試用的 server 開在這支程式裡。留在 repo 的話，正在用的 DevDomain 會把 repo 當成在跑的專案。
// 找 engine 要一兩秒，所以一開始就離開
process.chdir(os.tmpdir())
const engine = process.env.DEVDOMAIN_ENGINE ?? ['docker', 'podman'].find((e) => {
  try {
    execFileSync(e, ['ps'], { stdio: 'ignore' })
    return true
  } catch {
    return false
  }
})
const name = process.env.DEVDOMAIN_E2E_NAME ?? 'devdomain-e2e' // 同時跑好幾份時，名稱和 port 都要換
const base = Number(process.env.DEVDOMAIN_E2E_PORT ?? 18000)
const ports = { http: base + 80, https: base + 443, ui: base + 900, host: base + 901 }
const windows = process.platform === 'win32'
// Docker 直接裝在 Linux 上時，container 連不到這台電腦的 127.0.0.1。自己新增的網域，server 要開在 Docker 橋接網路的位址
const native = process.platform === 'linux' && engine === 'docker'
const listen = native ? execFileSync('docker', ['network', 'inspect', 'bridge', '-f', '{{(index .IPAM.Config 0).Gateway}}'], { encoding: 'utf8' }).trim() : '127.0.0.1'
// 這個資料夾底下是測試用的專案。devdomain-host 只認這裡，不會碰到正在用的 server。
const work = fs.realpathSync.native(fs.mkdtempSync(path.join(os.tmpdir(), 'devdomain-e2e-')))
const token = crypto.randomBytes(24).toString('hex')
const ui = `http://localhost:${ports.ui}`
const box = `${name}-box` // 測試用的 container
const run = promisify(execFile)
const sleep = (ms) => new Promise((r) => setTimeout(r, ms))

function compose(mode, ...args) {
  const env = { ...process.env, DEVDOMAIN_E2E_NAME: name, DEVDOMAIN_MODE: mode, DEVDOMAIN_HTTP_PORT: `${ports.http}`, DEVDOMAIN_HTTPS_PORT: `${ports.https}`, DEVDOMAIN_UI_PORT: `${ports.ui}`, DEVDOMAIN_HOST_PORT: `${ports.host}`, DEVDOMAIN_HOST_TOKEN: token }
  return run(engine, ['compose', '-p', name, '-f', path.join(root, 'compose.yaml'), '-f', path.join(root, 'test', 'compose.e2e.yaml'), ...args], { env })
}
const cli = async (...args) => (await run(engine, ['exec', name, 'devdomain', ...args])).stdout
const inside = async (script) => (await run(engine, ['exec', name, 'sh', '-c', script])).stdout.trim()

async function until(what, test, ms = 30_000) {
  const end = Date.now() + ms
  let last
  while (Date.now() < end) {
    try {
      const value = await test()
      if (value) return value
    } catch (e) {
      last = e
    }
    await sleep(150)
  }
  throw new Error(`等不到${what}${last ? `：${last.message}` : ''}`)
}

async function api(method, url, body, headers = {}) {
  const res = await fetch(ui + url, { method, headers: { ...(body ? { 'Content-Type': 'application/json' } : {}), ...headers }, body: body && JSON.stringify(body) })
  const text = await res.text()
  let parsed = text
  try {
    parsed = JSON.parse(text)
  } catch {}
  return { status: res.status, body: parsed }
}
const state = async () => (await api('GET', '/api/state')).body
const ready = () => until('服務啟動', async () => (await state()).service?.state === 'running')

let ca
const lookup = (_host, options, done) => (options.all ? done(null, [{ address: '127.0.0.1', family: 4 }]) : done(null, '127.0.0.1', 4))

/** 送請求給網域。https 會真的檢查憑證是不是 DevDomain 的根憑證簽的。 */
function open(url, { headers = {}, method = 'GET', body, onResponse } = {}) {
  return new Promise((resolve, reject) => {
    const mod = url.startsWith('https') ? https : http
    const req = mod.request(url, { ca, lookup, method, headers, agent: false, timeout: 10_000 }, (res) => {
      if (onResponse) return resolve(onResponse(res, req))
      let text = ''
      res.setEncoding('utf8').on('data', (d) => (text += d)).on('end', () => resolve({ status: res.statusCode, headers: res.headers, text }))
    })
    req.on('error', reject).on('timeout', () => req.destroy(new Error(`逾時：${url}`))).end(body)
  })
}
const at = (domain, rest = '/') => `https://${domain}:${ports.https}${rest}`
/** 送一份 JSON，回傳狀態碼。 */
const post = (url, body, headers) =>
  new Promise((resolve, reject) => {
    const req = https.request(url, { ca, lookup, method: 'POST', headers: { 'Content-Type': 'application/json', ...headers }, agent: false, timeout: 10_000 }, (res) => (res.resume(), resolve(res.statusCode)))
    req.on('error', reject).end(JSON.stringify(body))
  })

// 模擬的開發 server：回報收到什麼，也支援 WebSocket 和持續推送。answer 是自己決定怎麼回。
function devServer(label, host = listen, port = 0, answer = undefined) {
  const server = http.createServer((req, res) => {
    if (answer) return answer(req, res)
    if (req.url === '/events') {
      res.writeHead(200, { 'Content-Type': 'text/event-stream' })
      res.write('data: first\n\n')
      return
    }
    res.setHeader('Content-Type', 'application/json')
    res.end(JSON.stringify({ label, url: req.url, host: req.headers.host, proto: req.headers['x-forwarded-proto'] }))
  })
  server.on('upgrade', (req, socket) => {
    const accept = crypto.createHash('sha1').update(`${req.headers['sec-websocket-key']}258EAFA5-E914-47DA-95CA-C5AB0DC85B11`).digest('base64')
    socket.write(`HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: ${accept}\r\n\r\n`)
    socket.on('data', (d) => socket.write(d)).on('error', () => {})
  })
  return new Promise((resolve, reject) => server.on('error', reject).listen(port, host, () => resolve({ port: server.address().port, close: () => (server.close(), server.closeAllConnections()) })))
}
/** 記住收過什麼的 server。每次回的數字都不一樣，看得出來是不是真的問過。 */
async function tapeServer() {
  const got = []
  const server = await devServer('tape', listen, 0, async (req, res) => {
    let body = ''
    for await (const part of req) body += part
    got.push(`${req.method} ${req.url} ${body}`.trim())
    res.setHeader('Content-Type', 'application/json')
    if (req.url.startsWith('/login')) res.setHeader('Set-Cookie', 'sid=new-secret')
    res.end(JSON.stringify({ n: got.length, shop: 'Old Shop', cookie: req.headers.cookie }))
  })
  return { ...server, got }
}
const captured = async () => (await api('GET', '/api/captures')).body.entries
// devdomain-host 從 container 複製出來，用獨立的資料夾和 port。
const program = path.join(work, 'host', windows ? 'devdomain-host.exe' : 'devdomain-host')
const hostEnv = {
  ...process.env, DEVDOMAIN_HOST_DIR: path.dirname(program), DEVDOMAIN_HOST_PORT: `${ports.host}`, DEVDOMAIN_HTTPS_PORT: `${ports.https}`, DEVDOMAIN_HOST_ONLY: work, DEVDOMAIN_HOST_ONLY_CONTAINERS: box, // 使用者自己的 container 都不看
  ...(native ? { DEVDOMAIN_HOST_LISTEN: `127.0.0.1,${listen}` } : {}),
}
const host = async (...args) => (await run(program, args, { env: hostEnv })).stdout
async function installHost() {
  fs.mkdirSync(path.dirname(program), { recursive: true })
  fs.writeFileSync(path.join(path.dirname(program), 'token'), token)
  const system = `${{ win32: 'windows' }[process.platform] ?? process.platform}-${process.arch === 'x64' ? 'amd64' : process.arch}`
  await run(engine, ['logs', '--tail', '1', name]) // 跟 devdomain.ps1 一樣，不然 podman 之後讀不到 log
  await run(engine, ['cp', `${name}:/opt/devdomain/host/${system}.gz`, `${program}.gz`]).catch(() => {
    throw new Error('image 裡沒有這台電腦的 devdomain-host，先執行 devdomain up --build')
  })
  fs.writeFileSync(program, zlib.gunzipSync(fs.readFileSync(`${program}.gz`)))
  if (!windows) fs.chmodSync(program, 0o755)
}

// 測試用的開發 server，放進專案裡用 node 啟動。長連線出錯時整個結束，跟沒有處理錯誤的開發 server 一樣。
const serverCode = `import http from 'node:http'
import crypto from 'node:crypto'
const [label, host, port] = process.argv.slice(2)
const server = http.createServer((req, res) => {
  if (req.url === '/page') return res.setHeader('Content-Type', 'text/html'), res.end('<!doctype html><head><title>x</title></head>')
  if (req.url === '/pid') return res.end(String(process.pid))
  if (req.url.startsWith('/say')) console.log('收到', req.url)
  if (req.url === '/strict' && req.headers.origin !== 'http://localhost:' + process.env.FRONT) return res.writeHead(403), res.end()
  res.end(label)
})
server.on('upgrade', (req, socket) => {
  const accept = crypto.createHash('sha1').update(req.headers['sec-websocket-key'] + '258EAFA5-E914-47DA-95CA-C5AB0DC85B11').digest('base64')
  socket.write('HTTP/1.1 101 Switching Protocols\\r\\nUpgrade: websocket\\r\\nConnection: Upgrade\\r\\nSec-WebSocket-Accept: ' + accept + '\\r\\n\\r\\n')
  socket.on('data', (d) => socket.write(d))
})
server.listen(+port, host, () => console.log('ready', label))
`
const folders = (name) => ({ main: path.join(work, name), branch: path.join(work, `${name}.worktrees`, 'fix-cart') })
const project = folders('cart')
/** 建一個有前端、後端和一個 worktree 的 git 專案。 */
function makeProject({ main, branch }, web = {}) {
  const write = (file, text) => (fs.mkdirSync(path.dirname(file), { recursive: true }), fs.writeFileSync(file, text))
  write(path.join(main, 'web', 'package.json'), JSON.stringify({ type: 'module', devDependencies: { vite: '8' }, ...web }))
  write(path.join(main, 'web', 'server.mjs'), serverCode)
  write(path.join(main, 'api', 'Cart.Api.csproj'), '<Project/>')
  write(path.join(main, 'api', 'server.mjs'), serverCode)
  const git = (...args) => execFileSync('git', ['-C', main, '-c', 'user.name=e2e', '-c', 'user.email=e2e@localhost', ...args], { stdio: 'ignore' })
  git('init', '-b', 'develop')
  git('add', '.')
  git('commit', '-m', 'init')
  git('worktree', 'add', branch, '-b', 'fix/cart')
  for (const folder of [main, branch]) fs.mkdirSync(path.join(folder, 'web', 'node_modules')) // 套件裝好了才能從 DevDomain 啟動
}

const launched = new Set()
let frontPort
async function launch(folder, label, address, port) {
  const child = spawn(process.execPath, ['server.mjs', label, address, `${port}`], { cwd: folder, env: { ...process.env, FRONT: `${frontPort}` }, stdio: ['ignore', 'pipe', 'pipe'] })
  const server = { port, alive: true, errors: '', stop: () => new Promise((r) => (server.alive ? child.once('exit', r).kill('SIGKILL') : r())) }
  child.on('exit', () => ((server.alive = false), launched.delete(server)))
  child.stderr.on('data', (d) => (server.errors += d))
  launched.add(server)
  await Promise.race([new Promise((r) => child.stdout.once('data', r)), new Promise((r) => child.once('exit', r))])
  if (!server.alive) throw new Error(`無法使用 ${label}：${server.errors}`)
  return server
}

/** 直接連平常的 port，跟瀏覽器打開 http://localhost:3000 一樣。 */
const usual = (port, rest = '/', headers = {}) => open(`http://localhost:${port}${rest}`, { headers })
const text = async (url, options) => (await open(url, options)).text

/** 開一條 WebSocket。回的是一般網頁就是沒有連上，不處理的話會永遠等下去。 */
function socketTo(url) {
  return new Promise((resolve, reject) => {
    const req = (url.startsWith('https') ? https : http).request(url, { ca, lookup, agent: false, timeout: 10_000, headers: { Connection: 'Upgrade', Upgrade: 'websocket', 'Sec-WebSocket-Version': '13', 'Sec-WebSocket-Key': 'dGhlIHNhbXBsZSBub25jZQ==' } })
    req.on('upgrade', (_res, socket) => (socket.setTimeout(0), socket.on('error', () => {}), resolve(socket)))
    req.on('response', (res) => (res.resume(), reject(new Error(`沒有連上，${url} 回應 ${res.statusCode} ${res.headers['x-devdomain-page'] ?? ''}`))))
    req.on('timeout', () => req.destroy(new Error(`逾時：${url}`))).on('error', reject).end()
  })
}

/** 收到什麼就送回什麼的 TCP 伺服器，代替資料庫。前面加上名稱，才知道接到哪一個。 */
async function echo(label, address = listen) {
  const sockets = new Set()
  const server = net.createServer({ allowHalfOpen: true }, (s) => {
    sockets.add(s)
    s.on('data', (d) => s.write(`${label}:${d}`)).on('end', () => s.end()).on('error', () => {}).on('close', () => sockets.delete(s))
  })
  await new Promise((r) => server.listen(0, address, r))
  return { port: server.address().port, close: () => (server.close(), sockets.forEach((s) => s.destroy())) }
}

/** 開一條 TCP 連線。say 送一段文字，等到下一段回答。 */
async function dial(port, secure) {
  const socket = secure ? tls.connect({ port, host: '127.0.0.1', ca, ...secure }) : net.connect(port, '127.0.0.1')
  let ended = false
  socket.on('close', () => (ended = true))
  await new Promise((resolve, reject) => socket.once(secure ? 'secureConnect' : 'connect', resolve).once('error', reject))
  socket.on('error', () => {})
  const say = (text) =>
    new Promise((resolve, reject) => {
      const timer = setTimeout(() => reject(new Error('無回應')), 5000)
      socket.once('data', (d) => (clearTimeout(timer), resolve(`${d}`)))
      if (text) socket.write(text)
    })
  return { say, socket, ended: () => ended }
}
const answers = async (port, text = 'hi') => {
  const { say, socket } = await dial(port)
  try {
    return await say(text)
  } finally {
    socket.destroy()
  }
}

/** 寄一封信，一行一行跟伺服器說話。 */
async function sendMail(port, to, raw) {
  const { say, socket } = await dial(port)
  const steps = [['', 220], ['HELO e2e', 250], ['MAIL FROM:<no-reply@shop.test>', 250], ...to.map((x) => [`RCPT TO:<${x}>`, 250]), ['DATA', 354], [`${raw.replaceAll('\n', '\r\n')}\r\n.`, 250], ['QUIT', 221]]
  for (const [text, code] of steps) assert.match(await say(text && `${text}\r\n`), new RegExp(`^${code}`))
  socket.destroy()
}
const letter = `From: =?UTF-8?B?6LO854mp57ay56uZ?= <no-reply@shop.test>
To: amy@shop.test
Subject: =?UTF-8?B?5q2h6L+O5Yqg5YWl?= shop
Content-Type: multipart/mixed; boundary="x"

--x
Content-Type: text/html; charset=utf-8

<p>Your code is 4721. <a href="https://shop.localhost/verify?token=e2e-secret-1">verify</a></p>
--x
Content-Type: text/plain; name="terms.txt"
Content-Disposition: attachment

the terms
--x--`

async function freePort() {
  const s = net.createServer().listen(0, '127.0.0.1')
  await new Promise((r) => s.on('listening', r))
  const { port } = s.address()
  await new Promise((r) => s.close(r))
  return port
}

let failed = 0
async function step(title, work) {
  const start = Date.now()
  try {
    await work()
    console.log(`  ok  ${title} (${((Date.now() - start) / 1000).toFixed(1)}s)`)
  } catch (e) {
    failed++
    console.log(`FAIL  ${title}\n      ${String(e.stack ?? e).split('\n').slice(0, 6).join('\n      ')}`)
  }
}

let defaults
const site = (domain, target, over = {}) => ({ ...structuredClone(defaults), domains: [domain], targets: target ? [`localhost:${target}`] : [], ...over })
const create = async (s) => {
  const { status, body } = await api('POST', '/api/sites', { site: s })
  assert.equal(status, 200, JSON.stringify(body))
  return body
}

console.log(`用 ${engine} 測試`)
await compose('ui', 'down', '-v').catch(() => {})
const front = await devServer('front')
const back = await devServer('back')
try {
  await compose('ui', 'up', '-d')
  await step('全新啟動：使用最新穩定版，並偵測到本機位址', async () => {
    await ready()
    const s = await until('版本和本機位址', async () => {
      const now = await state()
      return now.caddy.latest && (now.app.hostDetected || native) && now
    })
    assert.equal(s.caddy.current, s.caddy.latest)
    assert.equal(s.config.sites.length, 0)
    assert.equal(s.app.listenHint, listen, '建議的位址要連得到，而且不能開給整個網路')
    defaults = s.defaults.site
    ca = await (await fetch(`${ui}/api/cert/root.crt`)).text()
    assert.match(ca, /BEGIN CERTIFICATE/)
  })

  let shop
  await step('新增網域後馬上就能用 https 打開', async () => {
    shop = await create(site('shop', front.port, { rules: [{ ...structuredClone(defaults), path: '/api', stripPrefix: true, targets: [`localhost:${back.port}`] }] }))
    const r = JSON.parse((await open(at('shop.localhost', '/a?b=1'))).text)
    assert.deepEqual(r, { label: 'front', url: '/a?b=1', host: `shop.localhost:${ports.https}`, proto: 'https' })
  })

  await Promise.all([
    step('路徑規則轉到另一個 server，並去掉路徑', async () => {
      const r = JSON.parse((await open(at('shop.localhost', '/api/users'))).text)
      assert.equal(r.label, 'back')
      assert.equal(r.url, '/users')
    }),
    step('http 自動轉到 https，port 沒有漏掉', async () => {
      const r = await open(`http://shop.localhost:${ports.http}/x`)
      assert.equal(r.status, 308)
      assert.equal(r.headers.location, at('shop.localhost', '/x'))
    }),
    step('WebSocket 可以來回傳資料（熱更新會用到）', async () => {
      const echoed = await new Promise((resolve, reject) => {
        const req = https.request(at('shop.localhost', '/hmr'), { ca, lookup, agent: false, headers: { Connection: 'Upgrade', Upgrade: 'websocket', 'Sec-WebSocket-Version': '13', 'Sec-WebSocket-Key': 'dGhlIHNhbXBsZSBub25jZQ==' } })
        req.on('upgrade', (_res, socket) => {
          socket.once('data', (d) => (socket.destroy(), resolve(d.toString())))
          socket.write('ping')
        })
        req.on('response', (res) => reject(new Error(`沒有升級，回應 ${res.statusCode}`))).on('error', reject).end()
        setTimeout(() => reject(new Error('逾時')), 5000)
      })
      assert.equal(echoed, 'ping')
    }),
    step('持續推送的資料不會被卡住', async () => {
      const first = await open(at('shop.localhost', '/events'), {
        headers: { 'Accept-Encoding': 'gzip' },
        onResponse: (res, req) => new Promise((resolve, reject) => {
          res.once('data', (d) => (req.destroy(), resolve(d.length)))
          setTimeout(() => reject(new Error('兩秒內沒收到')), 2000)
        }),
      })
      assert.ok(first > 0)
    }),
    step('別的網站不能偷偷操作管理畫面', async () => {
      assert.equal((await api('POST', '/api/service/pause', {}, { Origin: 'https://evil.test' })).status, 403)
      const rebind = await new Promise((resolve, reject) => http.get(`${ui}/api/state`, { headers: { Host: 'evil.test' } }, (res) => (res.resume(), resolve(res.statusCode))).on('error', reject))
      assert.equal(rebind, 403)
      assert.equal((await state()).config.paused, false)
    }),
    step('對外的 port 只開給這台電腦，container 不是 root、檔案唯讀', async () => {
      const { stdout } = await run(engine, ['port', name])
      assert.ok(stdout.trim().split('\n').every((l) => l.includes('127.0.0.1:')), stdout)
      assert.equal(await inside('id -u'), '1000')
      assert.equal(await inside('touch /opt/x 2>/dev/null && echo writable || echo readonly'), 'readonly')
      assert.equal(await inside("grep CapEff /proc/1/status | awk '{print $2}'"), '0000000000000000')
    }),
    step('管理畫面本身也能用 https 打開', async () => {
      const r = await open(at('devdomain.localhost'))
      assert.equal(r.status, 200)
      assert.match(r.text, /<title>DevDomain<\/title>/)
    }),
  ])

  // 這一項會改設定。Caddy 切換設定的瞬間會中斷正在建立的連線，所以不能跟其他項目同時跑。
  await step('改別的網域時，熱更新的連線不會斷', async () => {
    const other = await create(site('other', back.port))
    const socket = await new Promise((resolve, reject) => {
      const req = https.request(at('shop.localhost', '/hmr'), { ca, lookup, agent: false, headers: { Connection: 'Upgrade', Upgrade: 'websocket', 'Sec-WebSocket-Version': '13', 'Sec-WebSocket-Key': 'dGhlIHNhbXBsZSBub25jZQ==' } })
      req.on('upgrade', (_res, s) => resolve(s)).on('error', reject).end()
    })
    let closed = false
    socket.on('close', () => (closed = true)).on('error', () => {})
    assert.equal((await api('DELETE', `/api/sites/${other.id}`)).status, 200)
    await sleep(2500)
    assert.equal(closed, false)
    const echoed = new Promise((r) => socket.once('data', (d) => r(d.toString())))
    socket.write('still here')
    assert.equal(await echoed, 'still here')
    socket.destroy()
  })

  await step('開發 server 沒開時顯示提示頁，開了就恢復', async () => {
    const port = await freePort()
    await create(site('later', port))
    const down = await open(at('later.localhost'), { headers: { Accept: 'text/html' } })
    assert.equal(down.status, 502)
    assert.match(down.text, new RegExp(`localhost:${port} 沒有回應`))
    const late = await devServer('late', listen, port)
    try {
      await until('恢復', async () => (await open(at('later.localhost'))).status === 200, 5000)
    } finally {
      late.close()
    }
    await until('畫面顯示連不到', async () => (await state()).reach[`localhost:${port}`] === 'refused', 10_000)
  })

  await step('Caddy 不接受的設定不會存，原本的網域照常運作', async () => {
    const bad = { ...shop, options: { ...shop.options, custom: 'header X-A 1\nnope' } }
    const { status, body } = await api('PUT', `/api/sites/${shop.id}`, { site: bad })
    assert.equal(status, 422)
    assert.deepEqual([body.problems[0].field, body.problems[0].message], ['options.custom', '第 2 行：Caddy 不認得「nope」'])
    assert.equal((await open(at('shop.localhost'))).status, 200)
  })

  await step('暫停、啟動，單筆和全部', async () => {
    await api('POST', `/api/sites/${shop.id}/pause`)
    const paused = await open(at('shop.localhost'), { headers: { Accept: 'text/html' } })
    assert.equal(paused.status, 503)
    assert.match(paused.text, /shop\.localhost 已暫停/)
    assert.equal((await api('PUT', `/api/sites/${shop.id}`, { site: shop })).status, 409, '別的地方改過了要提醒')
    await api('POST', `/api/sites/${shop.id}/start`)
    await api('POST', '/api/service/pause')
    assert.equal((await open(at('shop.localhost'))).status, 503)
    await api('POST', '/api/service/start')
    assert.equal((await open(at('shop.localhost'))).status, 200)
  })

  await step('選好的顏色和看過的分類會記住，網頁送出來就是那個顏色', async () => {
    const saved = await api('PATCH', '/api/preferences', { color: 'violet', mode: 'dark', view: { logs: 'messages' } })
    assert.equal(saved.status, 200)
    assert.match(await (await fetch(`${ui}/logs`)).text(), /<html data-mode="dark" data-color="violet" data-view="[^"]*messages/)
    assert.equal((await api('PATCH', '/api/preferences', { color: 'plaid' })).status, 422)
  })

  await step('重設之後可以還原，憑證不變', async () => {
    const before = (await state()).cert.sha256
    await api('POST', '/api/reset', { all: true })
    assert.equal((await state()).config.sites.length, 0)
    const history = (await api('GET', '/api/history')).body
    assert.equal(history[0].label, '全部重設')
    await api('POST', `/api/history/${history[1].id}/restore`)
    assert.equal((await open(at('shop.localhost'))).status, 200)
    assert.equal((await state()).cert.sha256, before)
  })

  await step('匯入 nginx 和 Caddy 的設定檔：先看會加進什麼，加進來就打得開，原本的不動', async () => {
    const back = await devServer('moved')
    const send = async (text, ...args) => {
      const job = run(engine, ['exec', '-i', name, 'devdomain', 'import', ...args])
      job.child.stdin.end(text)
      return (await job).stdout
    }
    const before = (await state()).config.sites.map((s) => s.domains[0])
    const nginx = `server { listen 80; server_name moved.example.com;
      location / { proxy_pass http://127.0.0.1:${back.port}; proxy_set_header Host $host; }
      location /api/ { proxy_pass http://127.0.0.1:${back.port}/v2/; } }
      server { server_name shop.example.com; return 204; }`
    try {
      assert.match(await send(nginx, '--from', 'nginx'), /moved\.localhost[^]*\/api → [^]*shop\.localhost/)
      assert.deepEqual((await state()).config.sites.map((s) => s.domains[0]), before, '只是看，無法加入')
      await send(nginx, '--from', 'nginx', '--yes')
      await send(`tidy.example.com {\n\thandle_path /x/* {\n\t\treverse_proxy localhost:${back.port}\n\t}\n\trespond "hi"\n}\n`, '--from', 'caddy', '--yes')
      assert.deepEqual((await state()).config.sites.map((s) => s.domains[0]), [...before, 'moved.localhost', 'tidy.localhost'])
      const got = async (url) => JSON.parse(await text(url)).url
      assert.deepEqual([await got(at('moved.localhost', '/a?b=1')), await got(at('moved.localhost', '/api/a?b=1')), await got(at('tidy.localhost', '/x/y')), await text(at('tidy.localhost'))], ['/a?b=1', '/v2/a?b=1', '/y', 'hi'])
      const read = await api('POST', '/api/import/read', { name: 'nginx.conf', text: nginx })
      assert.deepEqual(read.body.sites.map((s) => s.taken.length), [1, 1])
    } finally {
      for (const s of (await state()).config.sites) if (['moved.localhost', 'tidy.localhost'].includes(s.domains[0])) await api('DELETE', `/api/sites/${s.id}`)
      back.close()
    }
  })

  await step('重新啟動 Caddy 之後網域還在', async () => {
    assert.equal((await api('POST', '/api/service/restart')).status, 200)
    assert.equal((await open(at('shop.localhost'))).status, 200)
  })

  await step('記錄完整內容：標頭、內容和 WebSocket 的訊息都看得到，可以再送一次和匯出，沒打開的網域不記', async () => {
    const tape = await tapeServer()
    const made = await create(site('tape', tape.port))
    const of = [`site:${made.id}`]
    try {
      assert.equal((await api('POST', '/api/captures/watch', { of, on: true })).status, 200)
      assert.ok(Date.parse((await state()).watching[of[0]].until) > Date.now())
      await open(at('tape.localhost', '/login?page=2'), { method: 'POST', headers: { Cookie: 'sid=old-secret' }, body: '{"user":"demo"}' })
      await open(at('shop.localhost', '/not-recorded'))
      const [one, ...more] = await until('記下來', async () => {
        const all = await captured()
        return all[0]?.millis && all
      })
      assert.deepEqual([one.method, one.uri, one.status, more.length], ['POST', '/login?page=2', 200, 0])
      const { body: detail } = await api('GET', `/api/captures/${one.uuid}`)
      assert.deepEqual([detail.requestHeaders.find((h) => h.name === 'Cookie').secret, detail.target], [true, `localhost:${tape.port}`])
      const content = async (part) => (await fetch(`${ui}/api/captures/${one.uuid}/${part}`)).text()
      assert.deepEqual([await content('request'), JSON.parse(await content('response')).cookie], ['{"user":"demo"}', 'sid=old-secret'])
      const logged = await until('跟連線記錄對得起來', async () => (await api('GET', '/api/logs')).body.entries.find((e) => e.uuid === one.uuid))
      assert.equal(logged.target, one.target, '經過中間層也看得到接到哪裡')

      const { body: sent } = await api('POST', `/api/captures/${one.uuid}/replay`, { change: { method: 'PUT', uri: '/again', headers: [], body: '{}' } })
      const again = await until('重送的結果', async () => {
        const { body } = await api('GET', `/api/captures/${sent.uuid}`)
        return typeof body.origin?.same === 'boolean' && body
      })
      assert.deepEqual([tape.got.at(-1), again.origin.uuid, again.origin.same], ['PUT /again {}', one.uuid, false])

      const socket = await socketTo(at('tape.localhost', '/hmr'))
      socket.write(Buffer.from([0x81, 0x84, 0, 0, 0, 0, ...Buffer.from('ping')]))
      const talk = await until('WebSocket 的訊息', async () => (await captured()).find((e) => e.uri === '/hmr' && e.messages === 2))
      const { body: said } = await api('GET', `/api/captures/${talk.uuid}/messages`)
      assert.deepEqual(said.messages.map((m) => [m.sent, atob(m.data)]), [[true, 'ping'], [false, 'ping']])
      socket.destroy()

      const har = async (more = '') => (await fetch(`${ui}/api/logs/export?format=har&host=tape.localhost${more}`)).text()
      const [clean, full] = [await har(), await har('&raw=1')]
      assert.deepEqual([JSON.parse(clean).log.version, /(old|new)-secret/.test(clean), full.includes('old-secret') && full.includes('new-secret')], ['1.2', false, true])
      assert.ok(JSON.parse(full).log.entries.some((e) => e.request.url.endsWith('/again')), '重送的也在裡面')

      await api('POST', '/api/captures/watch', { of, on: false })
      assert.equal((await open(at('tape.localhost', '/after'))).status, 200)
      assert.ok(!(await captured()).some((e) => e.uri === '/after'), '關掉之後就不記')
    } finally {
      await api('POST', '/api/captures/watch', { of, on: false })
      await api('POST', '/api/captures/clear', {})
      await api('DELETE', `/api/sites/${made.id}`)
      tape.close()
    }
  })

  await step('強制結束 container：瀏覽器收到的都錄到了，重開之後接著錄，清除之後檔案裡也沒有', async () => {
    const made = await create({ ...site('probe', 0), type: 'respond', body: 'ok', targets: [] })
    const of = [`site:${made.id}`]
    // 檔案裡不全是文字，沒有加 -F 的話，同一行有別的 byte 就比對不到，會少數很多
    const files = async () => Number((await run(engine, ['exec', name, 'sh', '-c', 'cat /data/devdomain/captures/* 2>/dev/null | grep -cF probe-secret || true'])).stdout)
    try {
      await api('POST', '/api/captures/watch', { of, on: true })
      await until('經過中間層', async () => (await open(at('probe.localhost', '/first'))).status === 200)
      const told = []
      let go = true
      const senders = Array.from({ length: 10 }, async (_, w) => {
        for (let i = 0; go; i++) {
          const mark = `${w}-${i}`
          const got = await open(at('probe.localhost', `/n?${mark}`), { method: 'POST', body: `probe-secret ${mark}` }).catch(() => null)
          if (got?.status === 200) told.push(mark)
          else await sleep(20)
        }
      })
      await sleep(600)
      await run(engine, ['kill', '-s', 'KILL', name])
      go = false
      await Promise.all(senders)
      await run(engine, ['start', name])
      await until('重開', async () => (await open(at('probe.localhost', '/after'))).status === 200)
      const all = await until('讀回來', async () => {
        const list = (await api('GET', '/api/captures?limit=10000&host=probe.localhost')).body.entries
        return list.some((e) => e.uri === '/first') && list.some((e) => e.uri === '/after') && list
      })
      const found = new Map(all.map((e) => [e.uri.slice(3), e]))
      assert.ok(told.length > 20, `只送了 ${told.length} 個，測不出來`)
      assert.deepEqual(told.filter((mark) => found.get(mark)?.status !== 200), [], '瀏覽器收到的一個都不能少')
      const last = told.findLast((mark) => !found.get(mark).broken) // 關掉的那一瞬間還沒收完的會標成未完成，內容可能不完整
      assert.equal(await (await fetch(`${ui}/api/captures/${found.get(last).uuid}/request`)).text(), `probe-secret ${last}`)
      assert.ok((await files()) > told.length / 2, `檔案裡只有 ${await files()} 行，送了 ${told.length} 個`)
      await api('POST', '/api/captures/clear', { of })
      await until('檔案裡也沒有', async () => (await files()) === 0)
    } finally {
      await api('POST', '/api/captures/watch', { of, on: false })
      await api('POST', '/api/captures/clear', { of }) // 中途失敗時也要清掉，不然後面的步驟會跟著失敗
      await api('DELETE', `/api/sites/${made.id}`)
    }
  })

  await step('記錄檔改大小馬上生效，選不刪除時 90 天以前的也還在，儲存空間清得掉', async () => {
    const made = await create({ ...site('probe', 0), type: 'respond', body: 'ok', targets: [] })
    const before = (await state()).config.settings
    const files = async () => (await inside('ls /data/devdomain/logs')).split('\n').filter((f) => f.startsWith('access-'))
    const old = 'access-2020-01-01T00-00-00.000-size.log'
    try {
      await api('PUT', '/api/settings', { ...before, logMaxSize: '1MB', logKeep: 0 })
      await inside(`echo '{"ts":1577836000.5,"request":{"method":"GET","host":"probe.localhost","uri":"/2020"},"status":200}' > /data/devdomain/logs/${old} && gzip /data/devdomain/logs/${old}`)
      const had = (await files()).length
      const long = 'x'.repeat(1500)
      await Promise.all(Array.from({ length: 20 }, async () => {
        for (let i = 0; i < 40; i++) await open(at('probe.localhost', `/big?${long}`))
      }))
      await until('換檔', async () => (await files()).length > had)
      assert.ok((await files()).includes(`${old}.gz`), '90 天以前的也要留著')

      const used = (await api('GET', '/api/storage')).body
      const logs = used.find((x) => x.kind === 'logs')
      assert.ok(logs.bytes > 0 && Date.parse(logs.oldest) === 1_577_836_000_500, `得到 ${JSON.stringify(logs)}`)
      assert.equal(used.some((x) => x.kind === 'servers'), (await state()).host.online, '連到這台電腦時才有伺服器的 log')
      const moment = encodeURIComponent(new Date(Date.now() - 30 * 86_400_000).toISOString())
      const asked = (await api('GET', `/api/storage/logs?before=${moment}`)).body
      assert.ok(asked.bytes > 0 && asked.bytes < 1000, `得到 ${JSON.stringify(asked)}`)
      assert.deepEqual((await api('DELETE', `/api/storage/logs?before=${moment}`)).body, asked)
      const left = await files()
      assert.ok(!left.includes(`${old}.gz`) && left.length >= had, `剩下 ${left}`)
      await api('DELETE', '/api/storage/logs')
      assert.deepEqual(await files(), [])
    } finally {
      await api('PUT', '/api/settings', before)
      await api('DELETE', `/api/sites/${made.id}`)
    }
  })

  await step('假回應、模擬網路、限制次數、快取、複製請求、取代文字：改完馬上有作用', async () => {
    const [tape, copy] = [await tapeServer(), await tapeServer()]
    const made = await create(site('tape', tape.port))
    const set = async (options) => {
      const now = (await state()).config.sites.find((s) => s.id === made.id)
      const r = await api('PUT', `/api/sites/${made.id}`, { site: { ...now, options: { ...structuredClone(defaults.options), ...options } } })
      assert.equal(r.status, 200, JSON.stringify(r.body))
    }
    const get = (rest, options) => open(at('tape.localhost', rest), options)
    try {
      await set({ mocks: [{ off: false, method: 'GET', path: '/api/*', status: 418, headers: [{ name: 'X-Mock', value: '1' }], body: '假的', base64: false, delay: '' }] })
      const mock = await get('/api/cart')
      assert.deepEqual([mock.status, mock.headers['x-mock'], mock.text, tape.got.length], [418, '1', '假的', 0], '不能問到伺服器')

      await set({ network: true, networkDelay: '300ms' })
      const began = Date.now()
      await get('/slow')
      assert.ok(Date.now() - began >= 300)
      await set({ network: true, networkFail: 100 })
      await assert.rejects(get('/'), (e) => !/逾時/.test(e.message), '要馬上斷線')

      await set({ limit: true, limitCount: 2 })
      const three = [await get('/'), await get('/'), await get('/')]
      assert.deepEqual([...three.map((r) => r.status), Number(three[2].headers['retry-after']) > 0], [200, 200, 429, true])

      await set({ cache: true })
      const [first, second] = [await get('/cached'), await get('/cached')]
      assert.deepEqual([second.text, second.headers['x-devdomain-served']], [first.text, 'cache'])
      const kinds = await until('記錄說得出是哪一種', async () => {
        const all = (await api('GET', '/api/logs')).body.entries.filter((e) => e.host === 'tape.localhost').map((e) => e.by).filter(Boolean)
        return all.includes('cache') && all
      })
      assert.deepEqual(kinds, ['mock', 'limit', 'cache'])
      assert.equal((await api('DELETE', `/api/sites/${made.id}/cache`)).status, 200)
      assert.notEqual((await get('/cached')).text, first.text, '清空之後要重新問')

      await set({ mirror: true, mirrorTarget: `localhost:${copy.port}`, replace: [{ off: false, from: 'Old Shop', to: 'New Shop', regex: false }] })
      assert.match((await get('/both', { method: 'POST', body: 'apple' })).text, /"shop":"New Shop"/)
      await until('另一台也收到', () => copy.got.includes('POST /both apple'))
    } finally {
      await api('DELETE', `/api/sites/${made.id}`)
      tape.close()
      copy.close()
    }
  })

  let web, back2, branch, cart
  const refreshCart = async () => (cart = (await state()).host.state.projects.find((p) => p.name === 'cart'))

  await step('開發 server 開起來，網域自動出現', async () => {
    makeProject(project)
    await installHost()
    await host('start')
    await until('連上 devdomain-host', async () => (await state()).host.online)
    assert.equal((await state()).host.state.projects.length, 0, '只能認到測試用的專案')
    frontPort = await freePort()
    web = await launch(path.join(project.main, 'web'), 'main-web', '0.0.0.0', frontPort)
    back2 = await launch(path.join(project.main, 'api'), 'main-api', '127.0.0.1', await freePort())
    await until('網域', async () => (await text(at('cart.localhost'))) === 'main-web' && (await text(at('api.cart.localhost'))) === 'main-api', 8000)
    await refreshCart()
    assert.deepEqual([cart.copies.length, cart.copies[0].branch, cart.servers.map((s) => s.port)], [1, 'develop', [web.port, back2.port]])
    assert.match(await host('server'), /cart\s+● 主資料夾/)
    assert.deepEqual(cart.copies[0].servers.map((s) => s.open), [true, false], '前端開在 0.0.0.0，要看得出同一個網路的人也連得到')
  })

  await step('devdomain-host 開著時，自己新增的網域照樣連得到', async () => {
    const r = await open(at('shop.localhost'))
    assert.equal(r.status, 200, r.text)
    await until('畫面顯示連得到', async () => (await state()).reach[`localhost:${front.port}`] === 'ok', 6000)
  })

  await step('換語言：提示頁、訊息和 devdomain-host 都跟著換，沒有選就看瀏覽器', async () => {
    const lost = async (accept) => (await open(at('nobody.localhost'), { headers: { Accept: 'text/html', ...(accept && { 'Accept-Language': accept }) } })).text
    const chosen = () => (fs.existsSync(path.join(path.dirname(program), 'language')) ? fs.readFileSync(path.join(path.dirname(program), 'language'), 'utf8').trim() : '')
    assert.match(await lost(), /<h1>沒有設定網域 nobody\.localhost<\/h1>/)
    assert.match(await lost('de'), /<h1>Die Domain nobody\.localhost gibt es nicht<\/h1>/)
    assert.equal((await api('PATCH', '/api/preferences', { lang: 'fr' })).status, 200)
    await until('提示頁換成法文', async () => (await lost('de')).includes('<h1>Le domaine nobody.localhost n’existe pas</h1>'))
    await until('devdomain-host 記住法文', async () => (await state(), chosen() === 'fr'))
    assert.equal((await api('GET', '/api/nothing')).body.message, 'Cette fonction n’existe pas')
    assert.match((await run(engine, ['exec', '-e', 'DEVDOMAIN_LANG=fr', name, 'devdomain', 'help'])).stdout, /add <domain> <target>/)
    await api('PATCH', '/api/preferences', { lang: 'auto' })
    await until('改回依瀏覽器設定', async () => (await lost('de')).includes('gibt es nicht') && (await state(), chosen() === ''))
  })
  await step('後端只認平常的網址，從 https 網域呼叫會成功', async () => {
    const page = at('cart.localhost', '')
    const r = await open(at('api.cart.localhost', '/strict'), { headers: { Origin: page } })
    assert.deepEqual([r.status, r.text, r.headers['access-control-allow-origin']], [200, 'main-api', page])
    assert.equal((await open(at('api.cart.localhost', '/strict'), { headers: { Origin: 'https://evil.test' } })).status, 403)
    assert.match(await text(at('cart.localhost', '/page'), { headers: { 'Sec-Fetch-Dest': 'document' } }), /<head><script src="\/\.devdomain\/connect\.js"><\/script><title>/)
    assert.ok((await text(at('cart.localhost', '/.devdomain/connect.js'))).includes(`"localhost:${back2.port}":"api.cart.localhost:${ports.https}"`))
  })

  if (windows) {
    await step('平常的 port：同一個 port 也能用 https，打開自動轉址之後會轉到 https 網域', async () => {
      assert.equal(await text(`https://localhost:${web.port}/`), 'main-web')
      const nav = { 'Sec-Fetch-Mode': 'navigate' }
      assert.equal((await usual(web.port, '/', nav)).status, 200, '預設不轉')
      await refreshCart()
      assert.equal((await api('PUT', '/api/host/project', { ...cart, redirect: true })).status, 200)
      const r = await usual(web.port, '/a?b=1', nav)
      assert.deepEqual([r.status, r.headers.location], [307, at('cart.localhost', '/a?b=1')])
      assert.equal((await usual(web.port)).text, 'main-web', '程式呼叫不能轉')
      await api('PUT', '/api/host/project', { ...cart, redirect: false })
      assert.equal((await usual(web.port, '/', nav)).status, 200, '關掉之後馬上恢復')
    })
  }

  const logged = async (want) => (await api('GET', '/api/logs?limit=2000')).body.entries.find(want)
  const download = async (address) => {
    const res = await fetch(ui + address)
    assert.equal(res.status, 200, address)
    return { file: /filename="([^"]+)"/.exec(res.headers.get('content-disposition'))?.[1], body: Buffer.from(await res.arrayBuffer()).toString() }
  }
  await step('連線記錄：接到哪個目標、多久開始回應、為什麼出錯都有，cookie 和 token 不會寫進檔案', async () => {
    const headers = { 'User-Agent': 'e2e-browser/1', Referer: 'https://from.test/list', Cookie: 'sid=never-in-the-log', Authorization: 'Bearer never-in-the-log' }
    const [direct, project] = [at('shop.localhost', '/seen?x=1'), at('api.cart.localhost', '/seen?x=2')]
    await open(direct, { headers })
    assert.equal((await open(project, { headers })).headers['x-devdomain-served'], `localhost:${back2.port}`, '開發者工具也看得到是誰回的')
    const [one, two] = await until('連線記錄', async () => {
      const both = [await logged((e) => e.uri === '/seen?x=1'), await logged((e) => e.uri === '/seen?x=2')]
      return both.every(Boolean) && both
    })
    assert.deepEqual([one.target, one.proto, one.tls, one.ip, one.agent, one.referer, one.type, one.port], [`localhost:${front.port}`, 'HTTP/1.1', 'tls1.3', '127.0.0.1', 'e2e-browser/1', 'https://from.test/list', 'application/json', ports.https])
    assert.ok(one.wait > 0 && one.wait <= one.millis, `${one.wait} ${one.millis}`)
    assert.deepEqual([two.target, two.branch], [`localhost:${back2.port}`, undefined], '接到專案的，要是伺服器真正開的 port')
    await open(at('later.localhost', '/seen?x=3'), { headers: { Accept: 'text/html' } })
    const broken = await until('出錯的那一筆', () => logged((e) => e.uri === '/seen?x=3'))
    assert.deepEqual([broken.status, broken.page], [502, 'unreachable'])
    assert.ok(!(await inside('cat /data/devdomain/logs/*')).includes('never-in-the-log'))
  })

  await step('匯出：九種格式都下載得到，密碼會遮，條件有效', async () => {
    await open(at('shop.localhost', '/login?token=e2e-export-secret'))
    await until('連線記錄', () => logged((e) => e.uri.startsWith('/login')))
    const shape = {
      common: /^127\.0\.0\.1 - - \[.+\] "GET \/seen\?x=1 HTTP\/1\.1" 200 \d+$/m, combined: /"GET \/seen\?x=1 HTTP\/1\.1" 200 \d+ "https:\/\/from\.test\/list" "e2e-browser\/1"$/m, vcombined: new RegExp(`^shop\\.localhost:${ports.https} 127\\.0\\.0\\.1 - - `, 'm'),
      w3c: /^#Software: DevDomain[^]*^#Fields: date time /m, csv: /^\ufefftime,[^]*\/seen\?x=1/, jsonl: /^\{.*"uri":"\/seen\?x=1"/m, har: /"version":"1\.2"/, ecs: /"ecs\.version":|"ecs":\{"version"/, otlp: /^\{"resourceLogs":/,
    }
    for (const [format, looks] of Object.entries(shape)) {
      const { file, body } = await download(`/api/logs/export?format=${format}&host=shop.localhost&since=1h`)
      assert.match(file, /^devdomain-requests-\d{8}-\d{4}\.\w+$/, format)
      assert.match(body, looks, format)
      assert.ok(!body.includes('e2e-export-secret') && !body.includes('cart.localhost'), `${format} 要遮掉 token，也只能有選的網域`)
      if (['jsonl', 'ecs', 'otlp', 'har'].includes(format)) for (const line of format === 'har' ? [body] : body.trim().split('\n')) JSON.parse(line)
    }
    assert.ok((await download('/api/logs/export?format=jsonl&raw=1')).body.includes('e2e-export-secret'))
    const failures = (await download('/api/logs/export?format=jsonl&status=problems')).body.trim().split('\n').map((l) => JSON.parse(l))
    assert.ok(failures.length > 0 && failures.every((e) => e.status >= 400 || e.status === 0))
    assert.match(await cli('logs', 'export', 'api.cart', '--format', 'common', '--search', '/strict'), /"GET \/strict HTTP\/1\.1" 200 \d+\n/, '自動偵測的網域也可以')
  })

  await step('統計：每個網域、目標和路徑都算到，Prometheus 也讀得到', async () => {
    const report = await until('統計', async () => {
      const { body } = await api('GET', '/api/stats?range=1h&host=shop.localhost')
      return body.total?.count > 0 && body
    }, 15_000)
    assert.deepEqual(report.hosts.map((h) => h.host), ['shop.localhost'])
    const target = report.targets.find((t) => t.target === `localhost:${front.port}`)
    assert.ok(target?.count > 0 && target.p95 > 0, JSON.stringify(report.targets))
    assert.ok(report.cells.length >= 60 && report.cells.reduce((sum, c) => sum + c.count, 0) === report.total.count)
    const { body: metrics } = await download('/metrics')
    assert.match(metrics, /^devdomain_requests_total\{host="shop\.localhost",code="200"\} [1-9]/m)
    assert.match(metrics, /^devdomain_request_duration_seconds_bucket\{host="shop\.localhost",le="\+Inf"\} [1-9]/m)
    assert.match(metrics, /^devdomain_caddy_up 1$/m)
    assert.match((await download('/api/stats/export?range=24h')).body, /^\ufefftime,host,requests,[^]*,shop\.localhost,/)
    assert.match(await cli('stats', 'shop'), /shop\.localhost\/seen/)
  })

  await step('壓力測試：自己新增的和自動偵測的網域都能量，不會算進記錄和統計', async () => {
    const counted = async () => (await api('GET', '/api/stats?range=1h')).body.total.count
    const before = await counted()
    const text = await cli('bench', 'shop', '/bench-here', '-c', '2', '-n', '20')
    assert.match(text, new RegExp(`目標：localhost:${front.port}。[^]*請求數 +20\\n[^]*200 +20\\n`))
    assert.match(await cli('bench', 'shop', '/bench-here', '-c', '2', '-n', '20'), /與上一次/)

    assert.equal((await api('POST', '/api/bench', { host: 'cart.localhost', clients: 2, time: '20s' })).status, 200)
    const seen = async () => (await api('GET', '/api/bench')).body
    const now = await until('進度', async () => (await seen()).running?.progress.sent > 5 && (await seen()).running)
    assert.equal(now.target, `localhost:${web.port}`)
    assert.equal((await api('POST', '/api/bench', { host: 'shop' })).status, 409, '一次只能量一個')
    await api('POST', '/api/bench/stop')
    const { runs } = await until('停下來', async () => !(await seen()).running && seen())
    assert.deepEqual([runs.length, runs[0].host, runs[0].ended, Object.keys(runs[0].codes)], [3, 'cart.localhost', 'stopped', ['200']])

    assert.equal((await api('POST', '/api/bench', { host: 'https://example.com/' })).status, 422, '不能量別人的網站')
    await sleep(2000) // 統計每秒讀一次記錄
    assert.equal(await counted(), before)
    assert.doesNotMatch(await cli('logs', 'shop', '-n', '50'), /bench-here/)
  })

  await step('切換分支，網址和平常的 port 都不變', async () => {
    branch = await launch(path.join(project.branch, 'web'), 'branch-web', '0.0.0.0', await freePort())
    await until('分支網域', async () => (await text(at('cart-fix-cart.localhost'))) === 'branch-web', 8000)
    assert.equal(await text(at('cart.localhost')), 'main-web', '不能自己切過去')
    await refreshCart()
    assert.equal((await api('POST', '/api/host/use', { project: cart.id, copy: 'fix-cart' })).status, 200)
    assert.equal(await text(at('cart.localhost')), 'branch-web')
    assert.equal(await text(at('api.cart.localhost')), 'main-api', '分支沒開後端，用主資料夾的')
    assert.equal(await text(at('cart-main.localhost')), 'main-web')
    if (windows) assert.equal((await usual(web.port)).text, 'branch-web')
    await branch.stop()
    await until('回到主資料夾', async () => (await text(at('cart.localhost'))) === 'main-web', 1500)
    if (windows) assert.equal((await usual(web.port)).text, 'main-web')
    await host('server', 'use', 'cart')
  })

  await step('在專案打開「記錄完整內容」：每個分支的網址都記，別的網域不記', async () => {
    const of = [`project:${cart.id}`]
    assert.equal((await api('POST', '/api/captures/watch', { of, on: true })).status, 200)
    for (const domain of ['cart.localhost', 'cart-main.localhost', 'api.cart.localhost', 'shop.localhost']) assert.equal((await open(at(domain))).status, 200)
    const hosts = await until('都記下來', async () => {
      const all = (await captured()).map((e) => e.host.split(':')[0])
      return all.length >= 3 && all.toSorted()
    })
    assert.deepEqual(hosts, ['api.cart.localhost', 'cart-main.localhost', 'cart.localhost'])
    await api('POST', '/api/captures/watch', { of, on: false })
    await api('POST', '/api/captures/clear', { of })
    assert.deepEqual([await captured(), await text(at('cart.localhost'))], [[], 'main-web'])
  })

  await step('把專案的網域存起來：路徑規則接得到另一個伺服器，切換分支跟著換，刪掉就回到自動的', async () => {
    const to = (server, over) => ({ ...structuredClone(defaults), type: 'project', project: cart.id, server, ...over })
    const own = await create(to('web', { domains: ['cart', 'my-cart'], rules: [to('api', { path: '/backend', stripPrefix: true })] }))
    const both = async (domain) => [await text(at(domain)), await text(at(domain, '/backend/x'))]
    assert.deepEqual([await both('cart.localhost'), await both('my-cart.localhost')], [['main-web', 'main-api'], ['main-web', 'main-api']])
    assert.equal(await text(at('api.cart.localhost')), 'main-api', '其他 server 的網域照舊')
    const page = at('my-cart.localhost', '')
    const r = await open(at('api.cart.localhost', '/strict'), { headers: { Origin: page } })
    assert.deepEqual([r.status, r.headers['access-control-allow-origin']], [200, page], '換了網域，從頁面呼叫後端也要會通')

    branch = await launch(path.join(project.branch, 'web'), 'branch-web', '0.0.0.0', await freePort())
    await until('分支', async () => (await text(at('cart-fix-cart.localhost'))) === 'branch-web', 8000)
    assert.equal((await api('POST', '/api/host/use', { project: cart.id, copy: 'fix-cart' })).status, 200)
    assert.deepEqual(await both('my-cart.localhost'), ['branch-web', 'main-api'])
    assert.equal((await api('DELETE', `/api/sites/${own.id}`)).status, 200)
    assert.equal(await text(at('cart.localhost')), 'branch-web', '刪掉之後，專案的設定還在')
    await branch.stop()
    await host('server', 'use', 'cart')
    await until('回到主資料夾', async () => (await text(at('cart.localhost'))) === 'main-web', 1500)
  })

  await step('只開在 IPv6 的 server 也連得到。別人不能借 devdomain-host 連其他 port', async () => {
    const six = await devServer('six', '::1')
    try {
      await create(site('six', six.port))
      assert.equal(JSON.parse(await text(at('six.localhost'))).label, 'six')
      await until('畫面顯示連得到', async () => (await state()).reach[`localhost:${six.port}`] === 'ok', 5000)
      const direct = await open(`http://evil.test:${ports.host}/`, { headers: { 'X-DevDomain-To': `port/${six.port}` } })
      assert.ok(!direct.text.includes('six'), direct.text)
    } finally {
      six.close()
      const { config } = await state()
      await api('DELETE', `/api/sites/${config.sites.find((s) => s.domains[0] === 'six.localhost').id}`)
    }
  })

  await step('好幾個目標：照比重分，停掉的馬上跳過，可以先不用、照條件接、等伺服器重開', async () => {
    let a = await devServer('a', '::1') // 只開在 ::1 的也要分得到
    const b = await devServer('b', '127.0.0.1')
    const [one, two] = [`localhost:${a.port}`, `localhost:${b.port}`]
    const label = async (options) => {
      const got = await text(at('pair.localhost', '/x'), options)
      return /^{.*"label":"(\w+)"/.exec(got)?.[1] ?? got.trim() // 提示頁也照實寫出來，失敗時才知道回了什麼
    }
    const tally = async (n, options) => {
      const seen = {}
      for (let i = 0; i < n; i++) {
        const who = await label(options)
        seen[who] = (seen[who] ?? 0) + 1
      }
      return seen
    }
    const always = (who, options) => until(`都由 ${who} 回答`, async () => (await tally(4, options))[who] === 4)
    try {
      const made = await create(site('pair', 0, { targets: [one, two], shares: { [one]: { weight: 3, off: false } }, options: { ...structuredClone(defaults.options), balance: 'round_robin' } }))
      assert.deepEqual(await tally(8), { a: 6, b: 2 })
      await until('畫面看得到每個目標', async () => {
        const now = await state()
        return now.reach[one] === 'ok' && now.reach[two] === 'ok' && now.targets[made.id]?.[one]?.skipped === false
      })
      assert.match(await cli('target', 'pair'), new RegExp(`● .*${one} +3`))

      a.close()
      await always('b', { method: 'POST' })
      assert.deepEqual(await tally(12, { method: 'POST' }), { b: 12 }, '停掉的那一個不能再收到請求')
      a = await devServer('a', '::1', a.port)
      await until('重開之後又分得到', async () => (await tally(8)).a > 0)

      await cli('target', 'pair', `${b.port}`, 'off')
      await always('a')
      await cli('rule', 'pair', '/', `${b.port}`, '--when', 'header X-To is b', '--rewrite', '/v2')
      const sent = await until('照條件接到另一個', async () => {
        const r = JSON.parse(await text(at('pair.localhost', '/x'), { headers: { 'X-To': 'b' } }))
        return r.label === 'b' && r
      })
      assert.equal(sent.url, '/v2/x')
      assert.equal(await label(), 'a')

      await cli('edit', 'pair', 'waitFor=15s')
      a.close()
      await until('發現已停止', async () => (await state()).reach[one] === 'refused')
      const waiting = label()
      setTimeout(async () => (a = await devServer('back', '::1', a.port)), 1500)
      assert.equal(await waiting, 'back', '要等伺服器重開，不能直接出錯')
    } finally {
      a.close()
      b.close()
      await cli('rm', 'pair').catch(() => {})
    }
  })

  await step('接到電腦上的資料夾：列出檔案，點開頭的不給看，移走會說找不到，放回來就好', async () => {
    const docs = path.join(work, '我的 文件')
    fs.mkdirSync(path.join(docs, 'guide'), { recursive: true })
    for (const [file, body] of [['a b.txt', '內容'], ['guide/index.html', '<h1>說明書</h1>'], ['.env', 'SECRET=1']]) fs.writeFileSync(path.join(docs, file), body)
    const typo = await api('POST', '/api/sites', { site: site('docs', 0, { type: 'files', folder: path.join(work, 'nope') }) })
    assert.deepEqual([typo.status, typo.body.problems?.[0].message], [422, '找不到這個資料夾'])
    const made = await create(site('docs', 0, { type: 'files', folder: docs }))
    const list = await text(at('docs.localhost'))
    assert.match(list, /href="\.\/a%20b\.txt"/)
    assert.doesNotMatch(list, /\.env/)
    assert.equal(await text(at('docs.localhost', '/a%20b.txt')), '內容')
    assert.equal(await text(at('docs.localhost', '/guide/')), '<h1>說明書</h1>')
    assert.equal((await open(at('docs.localhost', '/.env'))).status, 404)
    const borrowed = await usual(ports.host, '/a%20b.txt', { 'X-DevDomain-To': `folder/-b/${encodeURIComponent(docs)}` })
    assert.notEqual(borrowed.text, '內容', '沒有 token 的不能借 devdomain-host 讀檔案')

    fs.renameSync(docs, `${docs} 2`)
    const gone = await open(at('docs.localhost'), { headers: { Accept: 'text/html' } })
    assert.equal(gone.status, 404)
    assert.match(gone.text, /<h1>找不到這個資料夾<\/h1>/)
    await until('畫面顯示找不到', async () => (await state()).reach[docs] === 'gone', 10_000)
    fs.renameSync(`${docs} 2`, docs)
    await until('放回來就好', async () => (await open(at('docs.localhost'))).status === 200, 5000)
    assert.ok(!(await (await fetch(`${ui}/api/export`)).text()).includes('我的 文件'), '匯出檔不能寫資料夾的位置')
    await api('DELETE', `/api/sites/${made.id}`)
  })

  await step('開發 server 停掉馬上重開，port 不會被佔住', async () => {
    for (const [folder, label, address, old] of [['web', 'main-web', '0.0.0.0', web], ['api', 'main-api', '127.0.0.1', back2]]) {
      await old.stop()
      const again = await launch(path.join(project.main, folder), label, address, old.port)
      if (folder === 'web') web = again
      else back2 = again
    }
    await until('恢復', async () => (await text(at('cart.localhost'))) === 'main-web' && (await text(at('api.cart.localhost'))) === 'main-api', 8000)
  })

  await step('停掉 devdomain-host 和 container，開發 server 不會跟著掛掉', async () => {
    // 前一步剛重開過。DevDomain 發現舊的結束時，會有一瞬間說沒有在執行，瀏覽器的熱更新也是再連一次
    const sockets = []
    for (const domain of ['cart.localhost', 'api.cart.localhost']) sockets.push(await until('長連線', () => socketTo(at(domain, '/hmr')), 8000))
    if (windows) sockets.push(await socketTo(`http://localhost:${web.port}/hmr`))
    await host('stop')
    await sleep(500)
    assert.deepEqual([web.alive, back2.alive, web.errors + back2.errors], [true, true, ''])
    const r = await open(at('cart.localhost'), { headers: { Accept: 'text/html' } })
    assert.deepEqual([r.status, r.headers['x-devdomain-page']], [502, 'nohost'])
    assert.equal((await state()).host.online, false)
    assert.equal(JSON.parse(await text(at('shop.localhost'))).label, 'front', '自己新增的網域改成直接連')
    assert.equal((await usual(web.port)).text, 'main-web', '固定 port 要還給開發 server')

    await host('start')
    await until('恢復', async () => (await text(at('cart.localhost'))) === 'main-web', 8000)
    sockets.push(await socketTo(at('cart.localhost', '/hmr')))
    await run(engine, ['restart', '-t', '3', name])
    await ready()
    assert.deepEqual([web.alive, web.errors], [true, ''])
    for (const s of sockets) s.destroy()
    await until('恢復', async () => (await text(at('cart.localhost'))) === 'main-web', 8000)
  })

  // 從 DevDomain 啟動的 server。用另一個專案，跟上面自己開的分開
  const desk = folders('desk')
  let deskPorts
  const deskNow = async () => (await state()).host.state.projects.find((p) => p.name === 'desk')
  const states = async () => (await deskNow()).copies.flatMap((c) => c.servers.map((s) => `${c.key}/${s.path}=${s.state}`)).join(' ')
  const started = (label) => `"${process.execPath}" server.mjs ${label} 127.0.0.1 {port}`
  const act = async (action, body) => {
    const r = await api('POST', `/api/host/${action}`, { project: (await deskNow()).id, ...body })
    assert.equal(r.status, 200, JSON.stringify(r.body))
    return r.body
  }
  const change = async (edit) => {
    const p = await deskNow()
    edit(p.servers)
    assert.equal((await api('PUT', '/api/host/project', p)).status, 200)
  }
  // Linux 上，已經結束、系統還沒回收的程式還查得到，大約一毫秒後才不見。那種也算停了
  const running = (pid) => {
    try {
      process.kill(pid, 0)
      return process.platform !== 'linux' || !/\) [ZX] /.test(fs.readFileSync(`/proc/${pid}/stat`, 'utf8'))
    } catch {
      return false
    }
  }

  await step('devdomain run：在自己的終端機啟動，用空的 port，並加入專案', async () => {
    deskPorts = [await freePort(), await freePort()]
    // 平常的 port 寫在檔案裡，不然會用 3000，可能影響到正在開發的 server
    makeProject(desk, { scripts: { dev: `node server.mjs -p ${deskPorts[0]}` } })
    const runHere = (folder, label) => {
      const child = spawn(program, ['run', process.execPath, 'server.mjs', label, '127.0.0.1', '{port}'], { cwd: path.join(desk.main, folder), env: hostEnv, stdio: ['ignore', 'pipe', 'pipe'] })
      const run = { said: '', stop: () => child.kill(), code: new Promise((r) => child.once('exit', (code) => r(code))) }
      child.stderr.on('data', (d) => (run.said += d))
      return run
    }
    const [front, back] = [runHere('web', 'terminal'), runHere('api', 'terminal-api')]
    await until('網域', async () => (await text(at('desk.localhost'))) === 'terminal' && (await text(at('api.desk.localhost'))) === 'terminal-api', 8000)
    await until('固定 port', async () => (await usual(deskPorts[0])).text === 'terminal', 3000)
    assert.deepEqual([front.said.includes(at('desk.localhost', '')), back.said.includes(at('api.desk.localhost', ''))], [true, true], front.said + back.said)
    const [web, api] = await Promise.all(['desk.localhost', 'api.desk.localhost'].map(async (d) => Number(await text(at(d, '/pid')))))
    process.kill(api, 'SIGKILL')
    assert.notEqual(await back.code, 0, 'server 結束，指令也要跟著結束')
    if (windows) process.kill(web, 'SIGKILL') // Windows 的停止通知只能從終端機送
    else front.stop()
    assert.equal(await front.code, windows ? 1 : 143, '停掉指令，server 也要跟著結束')
    assert.equal(running(web), false)
    await until('都停掉', async () => (await deskNow()).copies.length === 0, 5000)
    assert.equal((await deskNow()).servers.length, 2, '自己用 run 開的要馬上記住')
  })

  await step('從網頁啟動：網域、平常的 port 都會通，看得到 log，停止之後都不在', async () => {
    await change(([web, back]) => {
      web.command = started('desk-web')
      Object.assign(back, { command: started('desk-api'), port: deskPorts[1] })
    })
    const got = await act('start', { copy: 'main' })
    assert.deepEqual(got.started, ['web', 'api'])
    await until('都開好', async () => (await states()) === 'main/web=running main/api=running', 10_000)
    assert.deepEqual([await text(at('desk.localhost')), await text(at('api.desk.localhost'))], ['desk-web', 'desk-api'])
    assert.deepEqual([(await usual(deskPorts[0])).text, (await usual(deskPorts[1])).text], ['desk-web', 'desk-api'])
    assert.equal(await text(`https://localhost:${deskPorts[0]}/`), 'desk-web', '同一個 port 也能用 https')
    const { body: log } = await api('GET', `/api/host/log?project=${(await deskNow()).id}&server=web&copy=main`)
    assert.match(log.text, /ready desk-web/)
    assert.equal(log.runs[0].active, true)
    const pids = await Promise.all(['desk.localhost', 'api.desk.localhost'].map(async (d) => Number(await text(at(d, '/pid')))))
    await act('stop', { copy: 'main', ours: true })
    assert.deepEqual([await states(), ...pids.map(running)], ['', false, false])
    assert.equal(web.alive && back2.alive, true, '自己開的不能受影響')
    await act('start', { copy: 'main' })
    await until('都開好', async () => (await states()) === 'main/web=running main/api=running', 10_000)
    assert.match(await host('server', 'stop', '--all'), /已停止 2 個伺服器/)
    assert.deepEqual([await states(), web.alive && back2.alive], ['', true], '全部停掉也只停從 DevDomain 啟動的')
  })

  await step('事件：container 和電腦這邊的排在一起，寫得出是誰做的', async () => {
    const { entries } = (await api('GET', '/api/events?limit=2000')).body
    const has = (text, by) => assert.ok(entries.some((e) => text.test(e.text) && (e.by ?? '') === by), `${text} ${by}：\n${entries.map((e) => `${e.by ?? ''} ${e.text}`).join('\n')}`)
    has(/^新增 shop\.localhost$/, 'web')
    has(/^全部重設$|^重設/, 'web')
    has(/^Caddy v[\d.]+ 已啟動$/, '')
    if (windows) has(/^修改專案 cart$/, 'web') // 上面打開自動轉址的那一段，只有 Windows 會跑
    has(/^cart 改用 fix-cart$/, 'web')
    has(/^啟動 desk 的 web$/, 'web')
    has(/^desk 的 web 已就緒，耗時 [\d.]+ 秒$/, '')
    has(/^停止 desk 的 web$/, 'command')
    const times = entries.map((e) => Date.parse(e.at))
    assert.deepEqual(times, times.toSorted((a, b) => a - b), '兩邊的照時間排')
    assert.match(await cli('events', '-n', '3'), /^(\d\d\/\d\d \d\d:\d\d:\d\d {2}.+\n){3}$/)
    assert.match((await download('/api/events/export?format=syslog')).body, /^<134>1 \S+ - devdomain - add - \ufeff新增 shop\.localhost（網頁）$/m)
  })

  await step('container 自動有網域：打得開，停掉會說，重新建立之後恢復，存成自己的網域', async () => {
    const image = (await run(engine, ['inspect', '-f', '{{.Config.Image}}', name])).stdout.trim()
    const labels = ['devdomain.enable=true', 'com.docker.compose.project=e2e', 'com.docker.compose.service=box', 'com.docker.compose.oneoff=False'].flatMap((l) => ['--label', l])
    const open1 = () => run(engine, ['run', '-d', '--rm', '--name', box, ...labels, '-p', `127.0.0.1:${base + 700}:8080`, '--entrypoint', '/opt/devdomain/caddy', image, 'respond', '--listen', ':8080', 'from the box'])
    const [settings, seen] = [async (over) => api('PUT', '/api/host/settings', { ...(await state()).host.state.settings, ...over }), async () => (await state()).host.state.containers]
    await run(engine, ['rm', '-f', box]).catch(() => {})
    try {
      await open1()
      await sleep(1500)
      assert.deepEqual(await seen(), [], '預設不打開')
      assert.equal((await settings({ containers: true, containerEvery: '2s' })).status, 200)
      await until('網域', async () => (await text(at('box.e2e.localhost'))) === 'from the box', 15_000)
      const [found] = await seen()
      assert.deepEqual([found.name, found.domain, found.port, found.inside, found.running], [box, 'box.e2e.localhost', base + 700, 8080, true])
      assert.match(await host('server'), new RegExp(`${box}\\s+● 執行中\\s+${base + 700}\\s+${at('box.e2e.localhost', '')}`))
      await run(engine, ['rm', '-f', box])
      const down = await until('停止', async () => {
        const page = await open(at('box.e2e.localhost'), { headers: { Accept: 'text/html' } })
        return page.headers['x-devdomain-page'] === 'container' && page
      }, 10_000)
      assert.match(down.text, /<h1>box\.e2e\.localhost 未執行<\/h1>[^]*啟動 container 後/)
      await open1()
      await until('重新建立之後恢復', async () => (await text(at('box.e2e.localhost'))) === 'from the box', 15_000)
      const saved = await create(site('box.e2e', base + 700))
      assert.equal(await text(at('box.e2e.localhost')), 'from the box', '存成自己的網域')
      await api('DELETE', `/api/sites/${saved.id}`)
    } finally {
      await settings({ containers: false })
      await run(engine, ['rm', '-f', box]).catch(() => {})
    }
    assert.deepEqual(await seen(), [])
  })

  await step('異常通知：伺服器自己停掉、目標壞掉和恢復都收得到，網址不會外流', async () => {
    const got = []
    const inbox = http.createServer((req, res) => {
      let body = ''
      req.on('data', (d) => (body += d)).on('end', () => (got.push({ url: req.url, type: req.headers['ce-type'], ...JSON.parse(body) }), res.end()))
    })
    await new Promise((r) => inbox.listen(0, '127.0.0.1', r)) // 只開在這台電腦，container 自己連不到
    const alertUrl = `http://localhost:${inbox.address().port}/hook-secret`
    const [a, b] = [await devServer('a', '127.0.0.1'), await devServer('b', '127.0.0.1')]
    const before = (await state()).config.settings
    const heard = (text, within) => until(`通知 ${text}`, async () => got.some((m) => text.test(m.text)), within)
    let again
    try {
      assert.equal((await api('POST', '/api/alerts/test', { to: 'slack', url: alertUrl })).status, 200)
      assert.match(got.shift().text, /^\*DevDomain\*\n這是測試/)
      assert.equal((await api('PUT', '/api/settings', { ...before, alertTo: 'json', alertUrl, alertOn: ['crash', 'down', 'up'] })).status, 200)
      const pair = await create(site('pair', 0, { targets: [`localhost:${a.port}`, `localhost:${b.port}`] }))
      await until('兩個目標都看得到', async () => Object.keys((await state()).targets[pair.id] ?? {}).length === 2)
      await sleep(6000) // 等管理程式看過設定，之後發生的才會送
      await act('start', { copy: 'main', servers: ['web'] })
      await until('開好', async () => /main\/web=running/.test(await states()), 10_000)
      process.kill(Number(await text(at('desk.localhost', '/pid'))), 'SIGKILL')
      await heard(/^desk 的 web 異常停止/, 12_000)
      const [crash] = got
      assert.deepEqual([crash.url, crash.type, crash.events[0].kind, crash.events[0].count], ['/hook-secret', 'devdomain.alert', 'crash', 1])
      await act('start', { copy: 'main', servers: ['web'] }) // 停掉的原因還留著的話，後面會看到
      await act('stop', { copy: 'main', ours: true })

      await sleep(5000) // 要先看過好的樣子
      b.close()
      const target = `localhost:${b.port}`
      await heard(new RegExp(`^pair\\.localhost 的目標 ${target} 無法連線$`), 50_000)
      again = await devServer('b', '127.0.0.1', b.port)
      await heard(new RegExp(`^pair\\.localhost 的目標 ${target} 已恢復$`), 40_000)
      assert.equal(got.length, 3, JSON.stringify(got.map((m) => m.text)))
      const seen = [JSON.stringify(await state()), JSON.stringify((await api('GET', '/api/events?limit=2000')).body), await cli('settings'), (await run(engine, ['logs', name])).stdout]
      for (const [i, text] of seen.entries()) assert.ok(!text.includes('hook-secret'), `第 ${i + 1} 個地方看得到網址`)
    } finally {
      await api('PUT', '/api/settings', before)
      await cli('rm', 'pair').catch(() => {})
      for (const x of [a, b, again]) x?.close()
      inbox.close()
      inbox.closeAllConnections()
    }
  })

  await step('手動新增專案：有網域的 server 補上資料夾，網域不中斷，兩個伺服器各自啟動、各自移除', async () => {
    const post = async (action, body) => {
      const { status, body: answer } = await api('POST', `/api/host/${action}`, body)
      assert.equal(status, 200, JSON.stringify(answer))
      return answer
    }
    const [depot, elsewhere] = [path.join(work, 'depot'), path.join(work, 'elsewhere')]
    const folder = (name) => path.join(depot, 'src', name)
    for (const name of ['Depot.Api', 'Depot.Jobs']) {
      fs.mkdirSync(folder(name), { recursive: true })
      fs.writeFileSync(path.join(folder(name), `${name}.csproj`), '<Project Sdk="Microsoft.NET.Sdk.Web"/>')
      fs.writeFileSync(path.join(folder(name), 'server.mjs'), serverCode)
    }
    execFileSync('git', ['init', '-b', 'main', depot], { stdio: 'ignore' })
    assert.deepEqual((await post('inspect', { folder: depot })).inside, [folder('Depot.Api'), folder('Depot.Jobs')], '選到最上層時列出裡面可以啟動的')

    // 在專案外面開的，認不出是哪個專案
    fs.mkdirSync(elsewhere)
    fs.writeFileSync(path.join(elsewhere, 'server.mjs'), serverCode)
    const old = await launch(elsewhere, 'old-api', '127.0.0.1', await freePort())
    await until('列在認不出專案的', async () => (await state()).host.state.unknown.some((u) => u.port === old.port), 15_000)
    const own = await create(site('depot-api', old.port))
    const first = await post('project', { folder: folder('Depot.Api'), command: started('new-api'), port: old.port })
    const linked = (domain, { project, server }) => ({ ...structuredClone(defaults), domains: [domain], type: 'project', project, server })
    assert.equal((await api('PUT', `/api/sites/${own.id}`, { site: { ...own, type: 'project', project: first.project, server: first.server } })).status, 200)
    assert.equal(await text(at('depot-api.localhost')), 'old-api', '儲存之後網域不能中斷')

    const second = await post('project', { folder: folder('Depot.Jobs'), command: started('new-jobs'), port: 0 })
    assert.deepEqual([second.project, second.new], [first.project, false], '加進同一個專案')
    const jobs = await create(linked('depot-jobs', second))
    await old.stop()
    await post('start', { project: second.project, copy: 'main', servers: [second.server] })
    await until('那一個好了', async () => (await text(at('depot-jobs.localhost'))) === 'new-jobs', 15_000)
    assert.equal((await open(at('depot-api.localhost'))).status, 502, '沒有按啟動的那一個不能跟著開')
    await post('start', { project: first.project, copy: 'main', servers: [first.server] })
    await until('另一個也好了', async () => (await text(at('depot-api.localhost'))) === 'new-api', 15_000)
    await until('固定 port 也接到從 DevDomain 啟動的', async () => (await usual(old.port)).text === 'new-api', 5000)

    await post('stop', { project: first.project, copy: 'main', servers: [second.server] })
    const only = await api('DELETE', `/api/host/project/${first.project}?${new URLSearchParams({ server: second.server })}`)
    assert.deepEqual(only.body.projects.find((p) => p.id === first.project).servers.map((s) => s.path), [first.server], '只移除其中一個')
    assert.equal(await text(at('depot-api.localhost')), 'new-api', '另一個照跑')
    await post('stop', { project: first.project, copy: 'main' })
    for (const { id } of [own, jobs]) assert.equal((await api('DELETE', `/api/sites/${id}`)).status, 200)
    await until('都停掉', async () => (await api('DELETE', `/api/host/project/${first.project}`)).status === 200, 10_000)
  })

  await step('打開網址就自動啟動，網頁的錯誤寫進 log，在角落顯示分支名稱', async () => {
    const page = { headers: { Accept: 'text/html', 'Sec-Fetch-Dest': 'document' } }
    await host('server', 'edit', 'desk', 'wake=on', 'idle=30m', 'console=on', 'badge=on')
    await host('server', 'stop', 'desk').catch(() => {})
    await until('都停了', async () => (await open(at('desk.localhost'), { headers: { Accept: 'text/html' } })).status === 502)
    assert.match((await open(at('desk.localhost'), page)).text, /正在啟動/)
    await until('自己開好', async () => (await text(at('desk.localhost'))) === 'desk-web')
    const script = await text(at('desk.localhost', '/.devdomain/connect.js'))
    assert.match(script, /devdomain-badge/)
    assert.match(script, /\/\.devdomain\/console/)
    const said = await post(at('desk.localhost', '/.devdomain/console'), [{ kind: 'error', text: 'TypeError: 測試的錯誤', times: 1 }], { 'Sec-Fetch-Site': 'same-origin' })
    assert.equal(said, 204)
    assert.equal(await post(at('desk.localhost', '/.devdomain/console'), [{ kind: 'error', text: '別的網站', times: 1 }], { 'Sec-Fetch-Site': 'cross-site' }), 403)
    const log = await host('server', 'logs', 'desk', '--only', 'web')
    assert.match(log, /\[瀏覽器\] TypeError: 測試的錯誤/)
    assert.doesNotMatch(log, /別的網站/)
    await host('server', 'stop', 'desk')
    await host('server', 'edit', 'desk', 'wake=off', 'idle=', 'console=off', 'badge=off')
  })

  await step('新的分支：啟動前先從主資料夾複製 .env，已經有的不蓋掉', async () => {
    const env = (folder) => path.join(folder, 'web', '.env')
    fs.mkdirSync(path.join(desk.main, '.git', 'info'), { recursive: true })
    fs.appendFileSync(path.join(desk.main, '.git', 'info', 'exclude'), '\n.env\n')
    fs.writeFileSync(env(desk.main), 'A=main')
    await host('server', 'edit', 'desk', 'files=.env')
    for (const wanted of ['A=main', 'A=branch']) {
      if (wanted === 'A=branch') fs.writeFileSync(env(desk.branch), wanted)
      assert.match(await host('server', 'start', 'desk', 'fix-cart', '--only', 'web'), /web 已就緒/)
      assert.equal(fs.readFileSync(env(desk.branch), 'utf8'), wanted)
      if (wanted === 'A=main') assert.match(await host('server', 'logs', 'desk', 'fix-cart', '--only', 'web'), /從主資料夾複製：web\/\.env/)
      await host('server', 'stop', 'desk', 'fix-cart')
    }
    await host('server', 'edit', 'desk', 'files=')
  })

  await step('群組：照排好的順序啟動，前一步失敗時後面的等著，修好之後自己接下去', async () => {
    const broken = path.join(desk.main, 'api', 'broken')
    fs.writeFileSync(path.join(desk.main, 'api', 'slow.mjs'), "import fs from 'node:fs'\nif (fs.existsSync('broken')) console.log('db is down'), process.exit(4)\nsetTimeout(() => import('./server.mjs'), 1500)\n")
    await change(([, back]) => (back.command = started('desk-api').replace('server.mjs', 'slow.mjs')))
    assert.match(await host('group', 'set', 'e2e', 'api.desk', 'desk'), /已儲存群組 e2e/)
    fs.writeFileSync(broken, '')
    const failed = await host('group', 'start', 'e2e').then(() => null, (e) => e)
    assert.equal(failed?.code, 1)
    assert.match(failed.stderr, /結束代碼 4[^]*db is down/)
    const web = async () => (await deskNow()).copies.flatMap((c) => c.servers).find((s) => s.path === 'web')
    assert.deepEqual([(await web()).state, (await web()).waiting, (await web()).stuck], ['starting', true, true], '前面的失敗了，還沒開始')
    fs.rmSync(broken)
    await host('server', 'start', 'desk', '--only', 'api')
    await until('自己接下去', async () => (await states()) === 'main/web=running main/api=running', 10_000)
    assert.match(await host('group', 'stop', 'e2e'), /已停止群組 e2e/)
    assert.equal(await states(), '')

    const starting = host('group', 'start', 'e2e')
    await until('在等後端', async () => (await web())?.waiting && !(await web()).stuck, 5000)
    await starting
    assert.equal(await states(), 'main/web=running main/api=running', '兩步都好了指令才結束')
    await host('group', 'stop', 'e2e')
    await host('group', 'rm', 'e2e')
    await change(([, back]) => (back.command = started('desk-api')))
  })

  await step('群組裡的 container：用 compose 建立，好了才開伺服器，停掉專案時留著，停止群組時一起停', async () => {
    const image = (await run(engine, ['inspect', '-f', '{{.Config.Image}}', name])).stdout.trim()
    const file = path.join(desk.main, 'compose.yaml')
    fs.writeFileSync(file, JSON.stringify({ services: { box: { image, pull_policy: 'never', container_name: box, entrypoint: ['/opt/devdomain/caddy', 'respond', '--listen', ':8080', 'from the box'], ports: [`127.0.0.1:${base + 700}:8080`] } } }))
    const status = async () => (await run(engine, ['inspect', '-f', '{{.State.Status}}', box])).stdout.trim()
    const down = () => run(engine, ['compose', '-p', box, '-f', file, 'down'])
    const listed = async () => (await api('GET', '/api/host/containers')).body
    try {
      assert.match(await host('container', 'add', file, `name=${box}`), /已啟動/)
      assert.equal(await status(), 'running')
      await down()
      assert.match(await host('group', 'set', 'e2e-box', `container:${box}`, 'desk'), /已儲存群組 e2e-box/)
      const said = await host('group', 'start', 'e2e-box')
      assert.match(said, /已啟動 ?container/)
      assert.match(said, /web 已就緒/)
      assert.equal(await status(), 'running', '刪掉的要重新建立')
      assert.match(await host('server', 'logs', 'desk', '--only', 'web'), /等待 ?container（[^）]+）就緒/)
      await host('server', 'stop', 'desk')
      assert.equal(await status(), 'running', '別的專案可能還在用')

      assert.match(await host('container', 'stop', box), /已停止/)
      assert.equal(await status(), 'exited')
      const found = (await listed()).containers.find((c) => c.name === box)
      assert.deepEqual([found?.state, found?.service], ['stopped', 'box'])
      const { engine: by, file: from, project, service } = found
      const done = await api('POST', '/api/host/container/start', { engine: by, name: box, file: from, project, service })
      assert.equal(done.status, 200, JSON.stringify(done.body))
      assert.equal(await status(), 'running')

      await host('server', 'start', 'desk')
      assert.match(await host('group', 'stop', 'e2e-box'), /已停止群組 e2e-box/)
      assert.deepEqual([await states(), await status()], ['', 'exited'])
    } finally {
      await host('group', 'stop', 'e2e-box').catch(() => {})
      await host('group', 'rm', 'e2e-box').catch(() => {})
      const stack = (await listed()).stacks.find((x) => x.name === box)
      if (stack) await api('DELETE', `/api/host/stack/${stack.id}`)
      await down().catch(() => {})
      fs.rmSync(file)
    }
  })

  await step('用指令啟動分支：不會自己切換，加 --use 才會；失敗時說明原因', async () => {
    assert.match(await host('server', 'start', 'desk'), /web 已就緒/)
    fs.writeFileSync(path.join(desk.branch, 'web', 'server.mjs'), serverCode.replace("res.end(label)", "res.end('branch of ' + label)"))
    assert.match(await host('server', 'start', 'desk', 'fix-cart', '--only', 'web'), /desk-fix-cart\.localhost/)
    assert.equal(await text(at('desk.localhost')), 'desk-web')
    await host('server', 'use', 'desk', 'fix-cart')
    assert.deepEqual([await text(at('desk.localhost')), (await usual(deskPorts[0])).text, await text(at('api.desk.localhost'))], ['branch of desk-web', 'branch of desk-web', 'desk-api'])
    assert.match(await host('server', 'logs', 'desk', 'fix-cart', '--only', 'web'), /ready desk-web/)
    await host('server', 'stop', 'desk', 'fix-cart')
    await host('server', 'stop', 'desk', '--only', 'api')
    await change(([, back]) => (back.command = 'echo cannot compile&& exit 3'))
    const failed = await host('server', 'start', 'desk', '--only', 'api').then(() => null, (e) => e)
    assert.equal(failed?.code, 1)
    assert.match(failed.stderr, /結束代碼 3[^]*cannot compile/)
    const [failure] = (await deskNow()).failures
    assert.deepEqual([failure.path, failure.code, failure.lines], ['api', 3, ['cannot compile']])
    assert.equal((await api('DELETE', `/api/host/failure/${failure.job}`)).status, 200)
    assert.equal((await deskNow()).failures.length, 0)
  })

  await step('改用其他主機：平常的 port 和網域都轉過去，關掉就恢復', async () => {
    const strict = http.createServer((req, res) => res.end(`${req.headers.host} ${req.url} ${req.headers['x-forwarded-host'] ?? ''}`))
    await new Promise((r) => strict.listen(0, '127.0.0.1', r))
    try {
      const there = `127.0.0.1:${strict.address().port}`
      await change(([, back]) => Object.assign(back, { command: started('desk-api'), remote: `http://${there}/far`, away: true }))
      assert.equal((await usual(deskPorts[1], '/a?b=1')).text, `${there} /far/a?b=1 `)
      const page = at('desk.localhost', '')
      const r = await open(at('api.desk.localhost', '/a'), { headers: { Origin: page } })
      assert.deepEqual([r.text, r.headers['access-control-allow-origin']], [`${there} /far/a `, page])
      strict.close()
      strict.closeAllConnections()
      const down = await open(at('api.desk.localhost'), { headers: { Accept: 'text/html' } })
      assert.equal(down.status, 502)
      assert.match(down.text, new RegExp(`無法連線到 ${there}`))
      await change(([, back]) => (back.away = false))
      assert.match(await host('server', 'start', 'desk', '--only', 'api'), /api 已就緒/)
      assert.equal((await usual(deskPorts[1])).text, 'desk-api')
    } finally {
      strict.close()
    }
  })

  /** 跟 AI 工具一樣，透過 MCP 呼叫功能。舊協定不會每次說自己是誰，從 User-Agent 看。 */
  const assistant = (version) => {
    const modern = version >= '2026-07-28'
    const meta = { 'io.modelcontextprotocol/protocolVersion': version, 'io.modelcontextprotocol/clientInfo': { name: 'e2e-agent', version: '1' }, 'io.modelcontextprotocol/clientCapabilities': {} }
    const ask = async (method, params = {}) => {
      const headers = { 'Content-Type': 'application/json', Accept: 'application/json, text/event-stream', 'User-Agent': 'e2e-agent/1', 'MCP-Protocol-Version': version, ...(modern && { 'Mcp-Method': method, ...(params.name && { 'Mcp-Name': params.name }) }) }
      const res = await fetch(`${ui}/mcp`, { method: 'POST', headers, body: JSON.stringify({ jsonrpc: '2.0', id: 1, method, params: modern ? { ...params, _meta: meta } : params }) })
      const body = await res.text()
      const { result, error } = JSON.parse(res.headers.get('content-type').startsWith('text/event-stream') ? body.trim().split('data: ').at(-1) : body)
      assert.equal(error, undefined, body)
      return result
    }
    return { ask, use: async (name, args = {}) => { const r = await ask('tools/call', { name, arguments: args }); return { text: r.content[0].text, failed: r.isError } } }
  }

  for (const version of ['2026-07-28', '2025-11-25']) {
    await step(`AI 工具（${version}）：用資料夾啟動分支、看 log、切換、停止，碰不到自己開的`, async () => {
      const { ask, use } = assistant(version)
      const good = async (name, args) => {
        const r = await use(name, args)
        assert.equal(r.failed, false, `${name}：${r.text}`)
        return r.text
      }
      await host('server', 'use', 'desk', 'main') // 前面切換過，停掉 30 秒內重開會接回去
      assert.equal((await ask('tools/list')).tools.length, 10)
      const before = await states()
      const list = JSON.parse(await good('list_projects', { folder: path.join(desk.branch, 'web') }))
      assert.deepEqual([list.projects.map((p) => p.name), list.projects[0].startable.map((c) => c.name)], [['desk'], ['main', 'fix-cart']])

      const home = at('desk-fix-cart.localhost', '')
      const answers = await Promise.all([1, 2].map(() => good('start_server', { folder: path.join(desk.branch, 'web') }))) // 兩個對話同時啟動
      for (const said of answers) assert.ok(said.includes(home) && /http:\/\/localhost:\d+/.test(said), said)
      const own = answers[0].match(/web：.*?(http:\/\/localhost:\d+)/)[1]
      assert.deepEqual([await text(home), await text(own), await text(at('desk.localhost'))], ['branch of desk-web', 'branch of desk-web', 'desk-web'], '使用者正在看的那一份不能換掉')

      const secret = `e2e-${version.replaceAll('-', '')}-secret`
      await open(`${home}/say?id=7&access_token=${secret}`)
      const log = await until('log', async () => {
        const said = await good('read_server_log', { folder: desk.branch, server: 'web' })
        return said.includes('收到') && said
      })
      assert.match(log, /（e2e-agent 啟動的）/)
      const requests = await until('連線記錄', async () => {
        const said = await good('read_requests', { folder: desk.branch, search: '/say' })
        return said.includes('id=7') && said
      })
      for (const said of [log, requests]) assert.ok(said.includes('access_token=<已遮蔽:密鑰>') && !said.includes(secret), said)
      assert.ok(requests.includes(`→ ${own.replace('http://', '')} fix-cart`), `要寫接到哪個目標：${requests}`)
      assert.match(await good('read_requests', { folder: desk.branch, slower_than: 600_000 }), /沒有符合的連線記錄/)
      assert.match(await good('read_events', { folder: desk.branch }), /啟動 desk 的 web（fix-cart）（e2e-agent）/)

      const off = await use('read_captures', { folder: desk.branch })
      assert.ok(off.failed && off.text.includes('「記錄完整內容」'), off.text) // 只能請使用者打開
      const of = [`project:${(await deskNow()).id}`]
      await api('POST', '/api/captures/watch', { of, on: true })
      await open(`${home}/say?id=8&access_token=${secret}`, { headers: { Cookie: `sid=${secret}` } })
      const kept = await until('記下的內容', async () => {
        const { text, failed } = await use('read_captures', { folder: desk.branch, search: '/say' })
        return !failed && text
      })
      const whole = await good('read_captures', { id: kept.match(/id=([0-9a-f]{8})/)[1] })
      assert.ok(whole.includes('branch of desk-web') && !(kept + whole).includes(secret), whole)
      await api('POST', '/api/captures/watch', { of, on: false })
      await api('POST', '/api/captures/clear', { of })

      assert.match(await good('switch_copy', { project: 'desk', copy: 'fix/cart' }), /現在接到 fix-cart/)
      assert.equal(await text(at('desk.localhost')), 'branch of desk-web')
      await good('switch_copy', { project: 'desk', copy: 'main' })
      assert.match(await good('stop_server', { folder: desk.branch }), /停掉了 desk 的 fix-cart/)
      assert.equal(await states(), before)

      const refused = await use('stop_server', { folder: project.main })
      assert.ok(refused.failed && refused.text.includes('不是從 DevDomain 啟動的'), refused.text)
      assert.equal(web.alive && back2.alive, true, '自己開的不能受影響')
      const unknown = await use('start_server', { folder: work })
      assert.ok(unknown.failed && unknown.text.includes('不在 git 專案中'), unknown.text)
      const fresh = folders(`fresh-${version}`)
      makeProject(fresh)
      const first = await use('start_server', { folder: path.join(fresh.main, 'web') })
      assert.ok(first.failed && first.text.includes('不在清單中') && first.text.includes('devdomain run npm run dev'), first.text)
      assert.equal((await api('POST', '/mcp', { jsonrpc: '2.0', id: 1, method: 'tools/list' }, { Origin: 'https://evil.test' })).status, 403)
    })
  }

  const forwarding = async (method, url, body, status = 200) => {
    const r = await api(method, `/api/forwards${url}`, body)
    assert.equal(r.status, status, JSON.stringify(r.body))
    return r.body
  }
  const forward = (port, ...targets) => ({ port, targets: targets.map((t) => `localhost:${t}`) })

  await step('port 轉送：存好就連得到，改設定不斷線，背景程式重開會自己恢復，暫停就斷', async () => {
    const [one, two] = [await echo('one'), await echo('two')]
    const port = await freePort()
    try {
      let f = await forwarding('POST', '', { ...forward(port, one.port), name: '測試資料庫' })
      assert.equal(await answers(port), 'one:hi')
      const held = await dial(port)
      assert.equal(await held.say('a'), 'one:a')
      f = await forwarding('PUT', `/${f.id}`, { ...f, targets: [`localhost:${two.port}`] })
      assert.deepEqual([await answers(port), await held.say('b')], ['two:hi', 'one:b'], '新的連線照新的設定，舊的不能斷')

      const { edge } = await state()
      assert.deepEqual([edge.by, edge.online, edge.state.forwards[f.id].state, edge.state.forwards[f.id].conns], ['host', true, 'listening', 1])
      const { total, recent } = await forwarding('GET', `/${f.id}`)
      assert.deepEqual([total, recent.length, recent.at(-1).to], [3, 3, `localhost:${one.port}`])
      assert.match(await cli('port'), new RegExp(`● 正常.*localhost:${port}.*測試資料庫`))
      const twice = await forwarding('POST', '', forward(port, two.port), 422)
      assert.match(twice.problems[0].message, /^\d+ 已由「測試資料庫」使用/)
      const own = await forwarding('POST', '', forward(ports.host, two.port), 422)
      assert.equal(own.problems[0].field, 'port', 'DevDomain 自己的 port 不能用')

      await host('stop')
      assert.equal(held.ended(), true)
      await assert.rejects(answers(port))
      await host('start')
      await until('自己恢復', async () => (await answers(port)) === 'two:hi', 5000)
      await until('連上', async () => (await state()).host.online)
      await act('start', { copy: 'main' }) // 從這裡啟動的也跟著停了，後面還要用
      await until('都開好', async () => (await states()) === 'main/web=running main/api=running', 10_000)
      await forwarding('POST', `/${f.id}/pause`)
      await assert.rejects(answers(port))
      await forwarding('DELETE', `/${f.id}`)
      const { entries } = (await api('GET', '/api/events?limit=2000')).body
      assert.deepEqual(entries.filter((e) => e.site === f.id).map((e) => [e.kind, e.text, e.by]), [['add', '新增'], ['change', '修改'], ['pause', '暫停'], ['remove', '刪除']].map(([kind, what]) => [kind, `${what} port 轉送「測試資料庫」`, 'web']))
    } finally {
      one.close()
      two.close()
    }
  })

  await step('port 轉送收 TLS：用 DevDomain 的憑證，localhost 和填的網域都通過檢查', async () => {
    const plain = await echo('plain')
    const [port, busy] = [await freePort(), await echo('busy', '127.0.0.1')] // 轉送開在這裡，要撞在一起
    try {
      const f = await forwarding('POST', '', { ...forward(port, plain.port), options: { tls: 'on', certDomain: 'cache' } })
      for (const servername of ['localhost', 'cache.localhost']) {
        const { say, socket } = await dial(port, { servername })
        assert.equal(await say('x'), 'plain:x')
        socket.destroy()
      }
      await assert.rejects(dial(port, { servername: 'bank.example.com' }), /altnames|Hostname/i)
      const taken = await forwarding('POST', '', forward(busy.port, plain.port))
      const { state: is, why } = (await state()).edge.state.forwards[taken.id]
      assert.equal(is, 'busy')
      assert.match(why, new RegExp(`${busy.port} 被 node 佔用`), '要說是哪個程式')
      busy.close()
      await until('對方放掉就接上', async () => (await state()).edge.state.forwards[taken.id].state === 'listening', 6000)
      for (const { id } of [f, taken]) await forwarding('DELETE', `/${id}`)
    } finally {
      plain.close()
      busy.close()
    }
  })

  await step('信件：程式寄出的信留在這台電腦，看得到內容和附件，AI 也查得到', async () => {
    const port = await freePort()
    const { settings } = (await state()).config
    assert.equal((await api('PUT', '/api/settings', { ...settings, mailPort: port })).status, 200)
    await assert.rejects(sendMail(port, ['amy@shop.test'], letter), '預設不收信')
    assert.equal((await api('POST', '/api/mail/start')).status, 200)
    await sendMail(port, ['amy@shop.test', 'audit@shop.test'], letter)
    if (!native) assert.match(await inside(`(sleep 0.3; printf 'QUIT\\r\\n'; sleep 0.3) | nc ${(await state()).app.hostAddress} ${port}`), /^220 [^]*221 /, 'container 裡的程式也要寄得出來')

    const { letters, unread } = (await api('GET', '/api/mail')).body
    const [{ id, subject, to, files }] = letters
    assert.deepEqual([letters.length, unread, subject, to, files], [1, 1, '歡迎加入 shop', ['amy@shop.test', 'audit@shop.test'], 1])
    const page = await fetch(`${ui}/api/mail/${id}/html`)
    assert.match(await page.text(), /Your code is 4721/)
    assert.match(page.headers.get('content-security-policy'), /^sandbox allow-popups allow-popups-to-escape-sandbox; default-src 'none'/)
    const { parts } = (await api('GET', `/api/mail/${id}`)).body
    const file = await fetch(`${ui}/api/mail/${id}/part/${parts[0].n}`)
    assert.deepEqual([await file.text(), file.headers.get('content-disposition')], ['the terms', 'attachment; filename=terms.txt'])
    assert.equal(fs.readFileSync(path.join(path.dirname(program), 'mail', `${id}.eml`), 'utf8'), `${letter}\n`.replaceAll('\n', '\r\n'), '要跟寄出來的一模一樣')

    assert.match(await cli('mail', 'show', `${id}`), /歡迎加入 shop[^]*audit@shop\.test[^]*Your code is 4721/)
    const { use } = assistant('2026-07-28')
    const listed = await use('read_mail', { to: 'amy@shop.test' })
    assert.ok(!listed.failed && listed.text.includes('歡迎加入 shop'), listed.text)
    const said = (await use('read_mail', { id })).text
    assert.ok(said.includes('4721') && said.includes('token=<已遮蔽:密鑰>') && !/e2e-secret|@shop\.test/.test(said), said)

    assert.equal((await api('DELETE', '/api/mail')).status, 200)
    assert.equal((await api('POST', '/api/mail/stop')).status, 200)
    await assert.rejects(sendMail(port, ['amy@shop.test'], letter))
    const happened = (await api('GET', '/api/events?limit=2000')).body.entries.map((e) => e.text)
    assert.deepEqual(happened.slice(happened.indexOf('修改收信的設定')), ['修改收信的設定', '開始收信', '刪除全部信件', '停止收信'])
  })

  await step('只有 container 的時候，由它自己轉送和收信，說得出不能用 SSH', async () => {
    const other = `${name}-alone`
    const [page, open1, mail] = [await freePort(), await freePort(), await freePort()]
    const { stdout: image } = await run(engine, ['inspect', name, '--format', '{{.Config.Image}}'])
    const back = await echo('back')
    const there = `http://localhost:${page}`
    const ask = async (method, url, body) => {
      const r = await fetch(there + url, { method, headers: { 'Content-Type': 'application/json' }, body: body && JSON.stringify(body) })
      return { status: r.status, body: await r.json() }
    }
    try {
      await run(engine, ['run', '-d', '--name', other, '--add-host', 'host.docker.internal:host-gateway', '-e', `DEVDOMAIN_UI_PORT=${page}`, '-e', 'DEVDOMAIN_HTTP_PORT=8080', '-e', 'DEVDOMAIN_HTTPS_PORT=8443', '-e', 'DEVDOMAIN_LANG=zh-TW',
        ...[page, open1, mail].flatMap((p) => ['-p', `127.0.0.1:${p}:${p}`]), image.trim()])
      const now = await until('啟動', async () => {
        const { body } = await ask('GET', '/api/state')
        return body.service?.state === 'running' && (body.app.hostDetected || native) && body
      })
      assert.deepEqual([now.edge.by, now.edge.online], ['container', true])
      const made = await ask('POST', '/api/forwards', native ? { port: open1, targets: [`${listen}:${back.port}`] } : forward(open1, back.port))
      assert.equal(made.status, 200, JSON.stringify(made.body))
      await until('接得到這台電腦', async () => (await answers(open1)) === 'back:hi', 5000)
      const ssh = await ask('POST', '/api/forwards', { ...forward(await freePort(), back.port), options: { ssh: 'me@bastion' } })
      assert.deepEqual([ssh.status, ssh.body.problems[0].field], [422, 'options.ssh'])
      assert.equal((await ask('PUT', '/api/settings', { ...now.config.settings, mailPort: mail, mailOn: true })).status, 200)
      await until('收信', async () => (await sendMail(mail, ['amy@shop.test'], letter), true), 5000)
      const { stdout } = await run(engine, ['exec', other, 'devdomain', 'mail'])
      assert.match(stdout, /● 1 .*歡迎加入 shop/)

      await run(engine, ['restart', '-t', '3', other]) // 重開之後照著恢復
      await until('轉送恢復', async () => (await answers(open1)) === 'back:hi')
      await until('信還在', async () => (await ask('GET', '/api/mail')).body.total === 1)
    } finally {
      back.close()
      if (!process.env.KEEP) await run(engine, ['rm', '-f', '-v', other]).catch((e) => console.log(e.message))
    }
  })

  await step('手機預覽：有連結才看得到，前端和後端一起分享，停止就馬上斷線', async () => {
    const id = (await state()).host.state.projects.find((p) => p.name === 'cart').id
    const { status, body: link } = await api('POST', '/api/share', { of: [`project:${id}`], for: '10m' })
    assert.equal(status, 200, JSON.stringify(link))
    const { origin, pathname } = new URL(link.url)
    assert.match(origin, /^http:\/\/127\.0\.0\.1:/, '測試時不能真的開給區域網路')
    assert.deepEqual(link.hosts, ['cart.localhost', 'api.cart.localhost'])
    for (const rest of ['/', '/.devdomain/connect.js', '/.devdomain/open/guess']) {
      const res = await fetch(origin + rest)
      assert.equal(res.status, 403)
      assert.doesNotMatch(await res.text(), /cart/, '看不出是哪個專案')
    }
    const first = await fetch(link.url, { redirect: 'manual' })
    assert.deepEqual([first.status, first.headers.get('location')], [303, '/'])
    const cookie = first.headers.get('set-cookie').split(';')[0]
    assert.equal(await (await fetch(origin, { headers: { cookie } })).text(), 'main-web')
    const page = await (await fetch(`${origin}/page`, { headers: { cookie, accept: 'text/html' } })).text()
    assert.match(page, /share\.js.*connect\.js/, '頁面要加上改網址的程式')
    const table = JSON.parse((await (await fetch(`${origin}/.devdomain/share.js`, { headers: { cookie } })).text()).match(/const table = (\{.*\})/)[1])
    const back = table[`localhost:${back2.port}`]
    assert.equal(back, table['api.cart.localhost'])
    assert.equal(await (await fetch(`http://${back}/`, { headers: { cookie, origin } })).text(), await text(at('api.cart.localhost')))
    const live = await new Promise((resolve, reject) => {
      const req = http.request(origin, { agent: false, headers: { cookie, Connection: 'Upgrade', Upgrade: 'websocket', 'Sec-WebSocket-Version': '13', 'Sec-WebSocket-Key': 'dGhlIHNhbXBsZSBub25jZQ==' } })
      req.on('upgrade', (_res, socket) => resolve(socket.on('error', () => {}))).on('error', reject).end()
    })
    assert.deepEqual((await state()).host.state.shares.map((s) => [s.host, s.seen]), [['cart.localhost', 1]])
    assert.match(await cli('share'), new RegExp(pathname))
    assert.match(await cli('share', 'off', 'cart'), /已停止分享/)
    await until('熱更新的連線斷掉', () => live.destroyed || live.readableEnded, 5000)
    await assert.rejects(fetch(origin))
    const list = JSON.stringify((await api('GET', '/api/events?limit=200')).body)
    assert.match(list, /開始分享 cart\.localhost.*停止分享 cart\.localhost/)
    assert.ok(!list.includes(pathname.split('/').at(-1)), '事件裡不能有網址')
  })

  await step('管理畫面的密碼：沒登入什麼都看不到，程式用 token，背景程式照樣能更新，忘記了用指令重設', async () => {
    const [plain, bearer] = ['correct horse 電池', (token) => ({ Authorization: `Bearer ${token}` })]
    try {
      assert.equal((await api('PUT', '/api/password', { password: plain })).status, 200)
      for (const url of ['/api/state', '/api/export', '/api/logs', '/metrics', '/mcp', '/api/host/state']) assert.equal((await api('GET', url)).status, 401, url)
      assert.equal((await fetch(ui)).status, 200, '登入的畫面要打得開')
      assert.equal((await api('GET', '/api/state', null, { 'X-DevDomain-Token': token })).status, 200, '背景程式更新時要看得到')
      assert.equal((await api('GET', '/api/export', null, { 'X-DevDomain-Token': token })).status, 401)
      assert.equal((await api('POST', '/api/login', { password: 'wrong password' })).status, 422)
      const res = await fetch(`${ui}/api/login`, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ password: plain }) })
      const cookie = res.headers.get('set-cookie')
      assert.match(cookie, /HttpOnly; SameSite=Strict/)
      const signed = { cookie: cookie.split(';')[0] }
      assert.equal((await api('GET', '/api/state', null, signed)).body.login.on, true)
      const given = (await cli('password', 'token')).match(/dd_\w+/)[0]
      assert.equal((await api('GET', '/metrics', null, bearer(given))).status, 200)
      assert.equal((await api('GET', '/api/state', null, bearer(given))).status, 401, 'token 不能拿來看設定')
      const again = (await cli('password')).match(/^ {2}(\S+)$/m)[1]
      assert.equal((await api('GET', '/api/state', null, signed)).status, 401, '重設之後要重新登入')
      assert.equal((await api('POST', '/api/login', { password: again })).status, 200)
      const files = await inside('cat /data/devdomain/*.json /data/devdomain/events.jsonl')
      for (const secret of [plain, again, given, signed.cookie.split('=')[1]]) assert.ok(!files.includes(secret), '檔案裡不能有原文')
    } finally {
      await cli('password', 'off')
    }
    assert.equal((await api('GET', '/api/state')).status, 200)
  })

  await step('登入服務：沒登入到不了目標，登入之後目標知道是誰，自己帶的身分不算', async () => {
    const app = await devServer('app', listen, 0, (req, res) => res.end(JSON.stringify(req.headers)))
    const keeper = await devServer('keeper', listen, 0, (req, res) => {
      if (!`${req.headers.cookie}`.includes('sid=amy')) return res.writeHead(302, { Location: 'https://auth.shop.test/' }), res.end()
      res.setHeader('Remote-User', 'amy')
      res.end()
    })
    const site = { ...(await state()).defaults.site, domains: ['guarded'], targets: [`localhost:${app.port}`] }
    Object.assign(site.options, { authURL: `http://localhost:${keeper.port}/verify`, authHeaders: ['Remote-User'] })
    const { status, body: saved } = await api('POST', '/api/sites', { site })
    assert.equal(status, 200, JSON.stringify(saved))
    try {
      const out = await open(at('guarded.localhost'), { headers: { 'Remote-User': 'admin' } })
      assert.deepEqual([out.status, out.headers.location, out.text], [302, 'https://auth.shop.test/', ''])
      const seen = JSON.parse(await text(at('guarded.localhost'), { headers: { Cookie: 'sid=amy', 'Remote-User': 'admin' } }))
      assert.equal(seen['remote-user'], 'amy')
      keeper.close()
      const down = await open(at('guarded.localhost'), { headers: { Cookie: 'sid=amy', Accept: 'text/html' } })
      assert.equal(down.status, 502, '登入服務沒開時不能放行')
      assert.match(down.text, /登入服務沒有回應/)
    } finally {
      await api('DELETE', `/api/sites/${saved.id}`)
      app.close()
      keeper.close()
    }
  })

  await step('憑證：簽一張給別的程式用，網域也能改用自己的，匯出檔裡沒有', async () => {
    const pem = await cli('cert', 'new', 'own.localhost', '127.0.0.1', '--for', '48h')
    const server = https.createServer({ cert: pem, key: pem }, (_req, res) => res.end('secure'))
    await new Promise((r) => server.listen(0, '127.0.0.1', r))
    assert.equal(await text(`https://127.0.0.1:${server.address().port}/`), 'secure', '信任根憑證就信任這張')
    server.close()
    await assert.rejects(cli('cert', 'new', 'google.com'), /僅支援/)

    const { status, body: cert } = await api('POST', '/api/certs', { cert: pem, key: '' })
    assert.equal(status, 200, JSON.stringify(cert))
    const site = { ...(await state()).defaults.site, domains: ['own'], type: 'respond', body: 'hi' }
    site.options.cert = cert.id
    const { body: saved } = await api('POST', '/api/sites', { site })
    const used = () => new Promise((resolve, reject) => {
      const s = tls.connect({ port: ports.https, host: '127.0.0.1', servername: 'own.localhost', ca }, () => (resolve(s.getPeerX509Certificate().fingerprint256), s.destroy())).on('error', reject)
    })
    const mine = new crypto.X509Certificate(pem).fingerprint256
    await until('換成自己的憑證', async () => (await used()) === mine, 10_000)
    assert.equal((await state()).certs[cert.id].broken, false)
    const exported = JSON.stringify((await api('GET', '/api/export')).body)
    assert.ok(!exported.includes(cert.id) && !exported.includes('PRIVATE KEY'))
    await api('DELETE', `/api/sites/${saved.id}`)
  })

  /** 強制結束 devdomain-host，跟電腦突然關機一樣。 */
  const kill = () => {
    const listening = windows ? execFileSync('netstat', ['-ano', '-p', 'tcp'], { encoding: 'utf8' }) : execFileSync('sh', ['-c', `ss -ltnp 2>/dev/null || lsof -nP -iTCP:${ports.host} -sTCP:LISTEN`], { encoding: 'utf8' })
    const row = listening.split('\n').find((l) => l.includes(`127.0.0.1:${ports.host} `) && /LISTEN/i.test(l))
    process.kill(Number(windows ? row.trim().split(/\s+/).at(-1) : (row.match(/pid=(\d+)/)?.[1] ?? row.trim().split(/\s+/)[1])), 'SIGKILL')
  }

  await step('強制結束 devdomain-host：從它啟動的 server 跟著收掉，重開之後可以再啟動', async () => {
    const pids = await Promise.all(['desk.localhost', 'api.desk.localhost'].map(async (d) => Number(await text(at(d, '/pid')))))
    assert.deepEqual(pids.map(running), [true, true])
    kill()
    await until('server 收掉', () => !pids.some(running), 8000)
    await host('start')
    await until('連上', async () => (await state()).host.online)
    await act('start', { copy: 'main' })
    await until('都開好', async () => (await states()) === 'main/web=running main/api=running', 10_000)
    const again = Number(await text(at('desk.localhost', '/pid')))
    assert.match(await host('stop'), /2 個伺服器/)
    assert.equal(running(again), false, '正常關閉也要一起停')
    await host('start')
    await until('連上', async () => (await state()).host.online)
  })

  await step('恢復：突然關機或正常關閉，再打開都會自己開回來，自己停掉的不會', async () => {
    const set = async (reopen) => assert.equal((await api('PUT', '/api/host/settings', { ...(await state()).host.state.settings, reopen })).status, 200)
    const open1 = async () => {
      await host('start')
      await until('連上', async () => (await state()).host.online)
    }
    await set(true)
    await act('start', { copy: 'main' })
    await until('都開好', async () => (await states()) === 'main/web=running main/api=running', 10_000)
    const pid = Number(await text(at('desk.localhost', '/pid')))
    kill()
    await until('server 收掉', () => !running(pid), 8000)
    await open1()
    await until('自己開回來', async () => (await states()) === 'main/web=running main/api=running', 20_000)
    await host('server', 'stop', 'desk', '--only', 'api')
    await host('stop')
    await open1()
    await until('網頁開回來', async () => (await states()) === 'main/web=running', 20_000)
    await sleep(1500)
    assert.equal(await states(), 'main/web=running', '自己停掉的不恢復')
    await set(false)
    await host('stop')
    await open1()
    await sleep(1500)
    assert.equal(await states(), '', '關掉設定就不恢復')
  })

  if (windows)
    await step('登入 Windows 時開啟：不跳出視窗，背景程式自己開起來，登入的那一支結束後還在', async () => {
      const run1 = String.raw`HKCU\Software\Microsoft\Windows\CurrentVersion\Run`
      const entry = `DevDomain ${name}`
      fs.mkdirSync(path.join(work, 'scripts'), { recursive: true })
      for (const file of ['devdomain.cmd', 'scripts/devdomain.ps1', 'compose.yaml']) fs.copyFileSync(path.join(root, file), path.join(work, file))
      const online = async () => (await state()).host.online
      // 跟 Windows 登入時一樣用 ShellExecute 開。直接 spawn 的話沒有輸入輸出，conhost 會馬上結束
      const signIn = () => run('powershell', ['-NoProfile', '-Command', `Start-Process conhost.exe -ArgumentList '--headless','"${program}"','login','${name}'`], { env: hostEnv })
      await host('stop')
      await until('停了', async () => !(await online()))
      await signIn()
      await sleep(6000)
      assert.equal(await online(), false, '沒有打開這個設定時不能開')
      await run('reg.exe', ['add', run1, '/v', entry, '/d', 'e2e', '/f'])
      try {
        await signIn()
        await until('自己開起來', online)
        await sleep(1500)
        assert.equal(await online(), true)
      } finally {
        await run('reg.exe', ['delete', run1, '/v', entry, '/f'])
        await host('stop')
        await host('start') // 換回測試用的環境
        await until('連上', online)
      }
    })

  await step('更新到最新版，再換回上一版（真的從 GitHub 下載）', async () => {
    const latest = (await state()).caddy.latest
    const old = process.env.DEVDOMAIN_OLD_CADDY ?? 'v2.11.8'
    assert.notEqual(old, latest)
    const arch = (await inside('uname -m')) === 'aarch64' ? 'arm64' : 'amd64'
    await inside(`cd /data/devdomain/bin && mkdir ${old} && wget -q -O - https://github.com/caddyserver/caddy/releases/download/${old}/caddy_${old.slice(1)}_linux_${arch}.tar.gz | tar xz -C ${old} caddy && sed -i 's/"active": "[^"]*"/"active": "${old}"/' ../versions.json && rm -rf ${latest}`)
    await api('POST', '/api/service/restart')
    await until(`換成 ${old}`, async () => {
      const s = await state()
      return s.caddy.current === old && s.caddy.newer && s.service.state === 'running'
    })
    const change = async (version) => {
      assert.equal((await api('POST', '/api/update/apply', { version })).status, 202)
      const done = await until('更新結束', async () => {
        const { update } = await state()
        return ['done', 'failed'].includes(update?.step) && update
      }, 120_000)
      assert.equal(done.step, 'done', done.error)
      assert.equal((await state()).caddy.current, version)
      assert.match(await inside(`$(ls -d /proc/[0-9]*/exe | while read e; do readlink $e; done | grep /caddy$) version`), new RegExp(`^${version.replaceAll('.', '\\.')}`))
      assert.equal((await open(at('shop.localhost'))).status, 200)
    }
    await change(latest)
    assert.equal((await state()).caddy.previous, old)
    await change(old)
    await change(latest)
  })

  let counted = 0
  await step('換成 cmd 版：設定都在，管理畫面關閉，只剩 Caddy 一個程式', async () => {
    counted = (await api('GET', '/api/stats?range=24h&host=shop.localhost')).body.total.count
    await compose('cmd', 'up', '-d')
    await until('cmd 版啟動', async () => (await open(at('shop.localhost'))).status === 200)
    await assert.rejects(fetch(ui))
    assert.equal(await inside('cat /proc/1/comm'), 'caddy')
    assert.equal(await text(at('cart.localhost')), 'main-web', '自動偵測的專案也要能用')
    assert.match(await cli('status'), /cmd 版/)
    assert.match(await host('server', 'start', 'desk', '--only', 'api'), /api 已就緒/)
    assert.equal(await text(at('api.desk.localhost')), 'desk-api', '沒有網頁也能啟動')
    assert.match(await cli('logs', 'export', 'shop', '--format', 'common'), /"GET \//)
    assert.match(await cli('stats', 'shop'), /shop\.localhost/)
    assert.match(await cli('events', '-n', '200'), /啟動 desk 的 api（指令）/)
    assert.match(await cli('save', 'cart', 'my-cart'), /已儲存 cart 的網域/)
    assert.equal(await text(at('my-cart.localhost')), 'main-web')
    await cli('rm', 'my-cart')

    const [db, port] = [await echo('db'), `${await freePort()}`]
    try {
      assert.match(await cli('port', 'add', port, `localhost:${db.port}`), /已新增/)
      assert.equal(await answers(Number(port)), 'db:hi', '沒有常駐的管理程式，指令也要馬上送過去')
      await cli('port', 'rm', port)
    } finally {
      db.close()
    }
  })

  await step('cmd 版的指令：新增、暫停、啟動、重新啟動', async () => {
    assert.match(await cli('add', 'tool', `${back.port}`), /已新增/)
    assert.equal(JSON.parse((await open(at('tool.localhost'))).text).label, 'back')
    await cli('pause', 'tool')
    const paused = await open(at('tool.localhost'), { headers: { Accept: 'text/html' } })
    assert.match(paused.text, /devdomain start tool\.localhost/)
    await cli('start', 'tool')
    const boot = await inside('stat -c %Y /proc/1')
    assert.match(await cli('restart'), /重新啟動/)
    await until('container 重新啟動', async () => (await inside('stat -c %Y /proc/1')) !== boot)
    await until('網域恢復', async () => (await open(at('tool.localhost'))).status === 200)
  })

  await step('移除 container 再建立，設定和憑證都還在', async () => {
    await compose('ui', 'down')
    await compose('ui', 'up', '-d')
    await ready()
    const s = await state()
    assert.deepEqual(s.config.sites.map((x) => x.domains[0]).sort(), ['later.localhost', 'shop.localhost', 'tool.localhost'])
    assert.equal((await open(at('tool.localhost'))).status, 200, '根憑證沒變，才會通過檢查')
    assert.deepEqual([s.preferences.color, s.preferences.view.logs], ['violet', 'messages'], '重設和重新建立都不能影響偏好')
    assert.ok((await api('GET', '/api/stats?range=24h&host=shop.localhost')).body.total.count > counted, '統計還在，cmd 版那段時間的也補算進去')
    assert.ok((await api('GET', '/api/events?limit=2000')).body.entries.some((e) => e.text === '新增 shop.localhost' && e.by === 'web'), '事件也還在')
  })
} finally {
  if (failed) console.log((await run(engine, ['logs', '--tail', '30', name]).catch((e) => e)).stderr)
  if (!process.env.KEEP) {
    await host('stop').catch(() => {}) // 前面就失敗時，可能還沒有這支程式
    for (const s of launched) await s.stop()
    fs.rmSync(work, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 })
    await compose('ui', 'down', '-v').catch((e) => console.log(e.message))
  }
  front.close()
  back.close()
}
console.log(failed ? `\n${failed} 項失敗` : '\n全部通過')
process.exit(failed ? 1 : 0)
