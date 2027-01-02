// 測 Windows 上的指令入口：devdomain.cmd 和 scripts/devdomain.ps1。
// docker、devdomain-host 和 certutil 都換成會記下參數的假程式。不用 Docker，也不會動到正在用的那一套和真的憑證。
// 執行：node test/windows.mjs
import assert from 'node:assert/strict'
import { spawnSync } from 'node:child_process'
import fs from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

if (process.platform !== 'win32') {
  console.log('只有 Windows 要測')
  process.exit(0)
}

const root = path.dirname(path.dirname(fileURLToPath(import.meta.url)))
const work = fs.mkdtempSync(path.join(os.tmpdir(), 'devdomain win-')) // 資料夾名稱有空白也要能用
const app = path.join(work, 'app')
const bin = path.join(work, 'bin')
const entry = path.join(app, 'devdomain.cmd')
const log = path.join(work, 'calls.txt')
const name = 'devdomain-windows-test'
const shortcut = path.join(process.env.APPDATA, 'Microsoft', 'Windows', 'Start Menu', 'Programs', `DevDomain ${name}.lnk`)
const runKey = String.raw`HKCU\Software\Microsoft\Windows\CurrentVersion\Run`
const env = {
  ...process.env, PATH: `${bin};${process.env.PATH}`, DEVDOMAIN_NAME: name, DEVDOMAIN_ENGINE: path.join(bin, 'docker.exe'),
  DEVDOMAIN_LANG: 'zh-TW', // GitHub 的機器是英文的
  FAKE_CALLS: log, FAKE_CERT: path.join(work, 'root.crt'), FAKE_OTHER: '',
}

// 記下收到的參數。裝成 docker 時，回答腳本會問的幾件事
const fake = String.raw`
using System;
using System.IO;
class Fake {
  static int Main(string[] args) {
    string me = Path.GetFileNameWithoutExtension(System.Reflection.Assembly.GetExecutingAssembly().Location), all = string.Join(" ", args);
    File.AppendAllText(Environment.GetEnvironmentVariable("FAKE_CALLS"), me + "\u001f" + string.Join("\u001f", args) + (all.StartsWith("compose") ? "\u001fTZ=" + Environment.GetEnvironmentVariable("TZ") : "") + "\u001e");
    if (all.StartsWith("image inspect")) return Environment.GetEnvironmentVariable("FAKE_NO_IMAGE") == "1" ? 1 : 0;
    if (Environment.GetEnvironmentVariable("FAKE_PLAIN") == "1") { // 有一個用 docker run 直接開的
      if (all.StartsWith("ps -a --filter name=") && all.EndsWith("--format {{.Image}}")) Console.Write("ghcr.io/mukula1221/devdomain:0.17.0");
      else if (all.StartsWith("inspect -f {{range .Config.Env}}")) Console.Write("PATH=/bin\nDEVDOMAIN_HTTPS_PORT=8443\nDEVDOMAIN_MODE=ui\n");
      else if (all.StartsWith("inspect -f {{range .Mounts}}")) Console.Write("/srv|files\n/data|abc123\n");
    }
    if (Environment.GetEnvironmentVariable("FAKE_CRASH") == "1") { // container 一開起來就停掉
      if (all.EndsWith("status --quiet")) return 1;
      if (all.StartsWith("inspect -f {{.RestartCount}}")) Console.Write(File.ReadAllText(Environment.GetEnvironmentVariable("FAKE_CALLS")).Split(new[] { "RestartCount" }, StringSplitOptions.None).Length);
      if (all.StartsWith("logs")) Console.Error.WriteLine("reason in the log");
    }
    if (Environment.GetEnvironmentVariable("FAKE_HOST") == "1" && all.Contains(".sha256")) Console.Write("abc"); // image 裡有新的背景程式
    string cert = Environment.GetEnvironmentVariable("FAKE_CERT");
    if (all.EndsWith("devdomain cert") && !File.Exists(cert)) return 1; // 這一套沒有在跑
    if (all.EndsWith("devdomain cert")) Console.Write(File.ReadAllText(cert));
    else if (all.EndsWith("printenv DEVDOMAIN_MODE")) Console.Write("cmd"); // 才不會打開瀏覽器
    else if (all.Contains("devdomain logs export")) { // 有 BOM、中文、不同的換行，最後面沒有換行
      byte[] table = { 0xEF, 0xBB, 0xBF, 0xE6, 0xB8, 0xAC, 0x2C, 0x61, 0x0D, 0x0A, 0x62, 0x0A, 0x00, 0xFF };
      Stream o = Console.OpenStandardOutput();
      o.Write(table, 0, table.Length);
      o.Flush();
      return all.Contains("--format xml") ? 1 : 0;
    }
    else if (all.StartsWith("ps -a --filter label=com.docker.compose.service=devdomain ")) Console.Write(Environment.GetEnvironmentVariable("FAKE_OTHER"));
    return 0;
  }
}`
const prepare = String.raw`
$ErrorActionPreference = 'Stop'
Add-Type -OutputType ConsoleApplication -OutputAssembly "$env:FAKE_BIN\docker.exe" -TypeDefinition ([IO.File]::ReadAllText("$env:FAKE_BIN\fake.cs"))
$key = [Security.Cryptography.RSA]::Create(2048)
$request = New-Object Security.Cryptography.X509Certificates.CertificateRequest 'CN=DevDomain Local CA Test', $key, ([Security.Cryptography.HashAlgorithmName]::SHA256), ([Security.Cryptography.RSASignaturePadding]::Pkcs1)
$cert = $request.CreateSelfSigned([DateTimeOffset]::Now.AddDays(-1), [DateTimeOffset]::Now.AddDays(1))
[IO.File]::WriteAllText($env:FAKE_CERT, "-----BEGIN CERTIFICATE-----${'`'}n" + [Convert]::ToBase64String($cert.RawData, 'InsertLineBreaks') + "${'`'}n-----END CERTIFICATE-----${'`'}n")
(Get-Command certutil.exe).Source`

const encoded = (script) => Buffer.from(script, 'utf16le').toString('base64')
const inPowerShell = (program) => (line, more) => spawnSync(program, ['-NoProfile', '-ExecutionPolicy', 'Bypass', '-EncodedCommand', encoded(line)], { env: { ...env, ...more }, encoding: 'utf8' })
const shells = {
  cmd: (line, more) => spawnSync('cmd.exe', ['/d', '/s', '/c', `"${line}"`], { env: { ...env, ...more }, encoding: 'utf8', windowsVerbatimArguments: true }),
  'Windows PowerShell': inPowerShell('powershell'),
  ...(spawnSync('pwsh', ['-v']).status === 0 ? { 'PowerShell 7': inPowerShell('pwsh') } : {}),
}
const devdomain = (args, more) => {
  fs.rmSync(log, { force: true })
  return shells.cmd(`"${entry}" ${args}`, more)
}
/** 某個假程式收到了哪些參數。 */
const calls = (program) => (fs.existsSync(log) ? fs.readFileSync(log, 'utf8') : '').split('\u001e').filter(Boolean).map((x) => x.split('\u001f')).filter(([who]) => who === program).map(([, ...args]) => args)

let failed = 0
function test(title, body) {
  try {
    body()
    console.log(`  ok  ${title}`)
  } catch (e) {
    failed++
    console.log(`FAIL  ${title}\n${e.message}`)
  }
}

try {
  for (const dir of [bin, path.join(app, 'scripts'), path.join(app, 'host')]) fs.mkdirSync(dir, { recursive: true })
  for (const file of ['devdomain.cmd', 'scripts/devdomain.ps1', 'compose.yaml']) fs.copyFileSync(path.join(root, file), path.join(app, file))
  fs.writeFileSync(path.join(bin, 'fake.cs'), fake)
  // 先放好假的 certutil，才能確認等一下用到的不是真的
  fs.writeFileSync(path.join(bin, 'certutil.exe'), '')
  const ready = shells['Windows PowerShell'](prepare, { FAKE_BIN: bin })
  assert.equal(ready.stdout.trim(), path.join(bin, 'certutil.exe'), `準備不了：${ready.stderr}`)
  for (const file of [path.join(bin, 'certutil.exe'), path.join(app, 'host', 'devdomain-host.exe')]) fs.copyFileSync(path.join(bin, 'docker.exe'), file)

  // 參數裡的雙引號寫成 \"，每一種終端機都一樣
  const whole = 'node -e "console.log(1, 2)"'
  const cases = [
    ['一般的指令', ['run', 'npm', 'run', 'dev'], 'run npm run dev', 'run npm run dev'],
    ['整行用引號包起來，裡面也有引號', ['run', whole], String.raw`run "node -e \"console.log(1, 2)\""`, String.raw`run 'node -e \"console.log(1, 2)\"'`],
    ['特殊符號', ['run', 'npm run a && npm run b'], 'run "npm run a && npm run b"', "run 'npm run a && npm run b'"],
    ['參數裡有空白', ['run', 'python', 'my app.py'], 'run python "my app.py"', "run python 'my app.py'"],
  ]
  for (const [shell, run] of Object.entries(shells)) {
    for (const [title, want, inCmd, inPS] of cases) {
      test(`${shell}：${title}`, () => {
        fs.rmSync(log, { force: true })
        const got = run(shell === 'cmd' ? `"${entry}" ${inCmd}` : `& '${entry}' ${inPS}`)
        assert.deepEqual(calls('devdomain-host'), [want], got.stderr)
      })
    }
  }
  test('空的參數', () => {
    devdomain('run tool "" next')
    assert.deepEqual(calls('devdomain-host'), [['run', 'tool', '', 'next']])
  })
  test('結尾是反斜線的資料夾', () => {
    devdomain(String.raw`run tool "C:\my folder\\" next`)
    assert.deepEqual(calls('devdomain-host'), [['run', 'tool', 'C:\\my folder\\', 'next']])
  })
  test('交給 container 的指令，引號也要留著', () => {
    devdomain(String.raw`edit shop "custom=respond /health \"ok then\""`)
    assert.deepEqual(calls('docker').at(-1), ['exec', '-i', '-e', 'DEVDOMAIN_LANG=zh-TW', name, 'devdomain', 'edit', 'shop', 'custom=respond /health "ok then"'])
  })
  test('中文以外的語言說英文，使用者在畫面上選的優先', () => {
    const passed = () => calls('docker').at(-1).find((x) => x.startsWith('DEVDOMAIN_LANG='))
    const german = devdomain('help', { DEVDOMAIN_LANG: 'de-DE' })
    assert.match(german.stdout, /Commands that run on this computer:/)
    assert.doesNotMatch(german.stdout, /[\u4e00-\u9fff]/)
    assert.equal(passed(), 'DEVDOMAIN_LANG=de-DE')
    const chosen = path.join(app, 'host', 'language')
    fs.writeFileSync(chosen, 'ja\n')
    assert.match(devdomain('help').stdout, /Commands that run on this computer:/)
    assert.equal(passed(), 'DEVDOMAIN_LANG=ja')
    fs.rmSync(chosen)
    assert.match(devdomain('help').stdout, /在本機執行的指令：/)
  })
  test('沒有指定語言時跟著 Windows，不管終端機用哪種編碼', () => {
    const windows = shells['Windows PowerShell'](String.raw`$k = Add-Type -PassThru -Name K -Namespace P -MemberDefinition '[DllImport("kernel32.dll")] public static extern ushort GetUserDefaultUILanguage();'
[Globalization.CultureInfo]::GetCultureInfo([int]$k::GetUserDefaultUILanguage()).Name`).stdout.trim()
    assert.match(windows, /^[a-z]{2,3}-/)
    for (const page of [437, 65001]) {
      fs.rmSync(log, { force: true })
      // windowsHide 會另外開一個主控台，不會改到執行測試的那個終端機
      spawnSync('cmd.exe', ['/d', '/s', '/c', `"chcp ${page} >nul & "${entry}" help"`], { env: { ...env, DEVDOMAIN_LANG: '' }, encoding: 'utf8', windowsVerbatimArguments: true, windowsHide: true })
      assert.ok(calls('docker').at(-1).includes(`DEVDOMAIN_LANG=${windows}`), `編碼 ${page}：Windows 是 ${windows}，交給 container 的是 ${calls('docker').at(-1).find((x) => x.startsWith('DEVDOMAIN_LANG='))}`)
    }
  })

  const image = /image: \$\{DEVDOMAIN_IMAGE:-([^}]+)\}(\S+)/.exec(fs.readFileSync(path.join(root, 'compose.yaml'), 'utf8')).slice(1).join('')
  /** docker 收到的指令，只留第一個字和會改東西的。 */
  const did = () => calls('docker').map((c) => c.filter((x) => !x.startsWith('TZ='))).filter(([first]) => ['pull', 'stop', 'run', 'rm', 'start', 'compose'].includes(first)).map((c) => (c[0] === 'compose' ? c.slice(3).join(' ') : c.join(' ')))
  test('沒有 image 時先下載，已經有的不用', () => {
    devdomain('up', { FAKE_NO_IMAGE: '1' })
    assert.deepEqual(did(), [`pull ${image}`, 'up -d'])
    devdomain('up')
    assert.deepEqual(did(), ['up -d'])
    devdomain('up --build', { FAKE_NO_IMAGE: '1' })
    assert.deepEqual(did(), ['up -d --build'], '要自己建立的就不用下載')
    devdomain('up', { FAKE_NO_IMAGE: '1', DEVDOMAIN_IMAGE: 'registry.test/tools/devdomain' })
    assert.equal(did()[0], `pull registry.test/tools/devdomain:${image.split(':').at(-1)}`)
  })
  test('複製背景程式之前先讀過一次 log，不然 podman 之後讀不到', () => {
    devdomain('up', { FAKE_HOST: '1' })
    const got = calls('docker').map((c) => c[0])
    assert.deepEqual(got.slice(got.indexOf('cp') - 1, got.indexOf('cp') + 1), ['logs', 'cp'], got.join(' '))
  })
  test('用 docker run 開的會換過來，設定搬到平常的 volume，port 也沿用', () => {
    const got = devdomain('up', { FAKE_PLAIN: '1' })
    assert.deepEqual(did(), [`stop ${name}`, `run --rm --user 0 --entrypoint cp -v abc123:/from -v ${name}_data:/to ${image} -a /from/. /to/`, `rm ${name}`, 'up -d'], got.stdout + got.stderr)
    assert.equal(fs.readFileSync(path.join(app, '.env'), 'utf8'), 'DEVDOMAIN_HTTPS_PORT=8443\n')
    fs.rmSync(path.join(app, '.env'))
  })

  test('container 一開起來就停掉時，馬上說原因，不等一分鐘', () => {
    const start = Date.now()
    const got = devdomain('up', { FAKE_CRASH: '1' })
    assert.equal(got.status, 1)
    assert.match(got.stdout, /reason in the log/)
    assert.match(got.stderr, /啟動後隨即停止/)
    assert.ok(Date.now() - start < 30_000, `等了 ${Date.now() - start} 毫秒`)
  })

  test('匯出的內容存到 -o 指定的檔案，一個 byte 都不能變', () => {
    const want = Buffer.from([0xef, 0xbb, 0xbf, 0xe6, 0xb8, 0xac, 0x2c, 0x61, 0x0d, 0x0a, 0x62, 0x0a, 0x00, 0xff])
    const folder = path.join(work, '匯出 檔案')
    const file = path.join(folder, '連線.csv')
    fs.mkdirSync(folder)
    for (const [shell, run] of Object.entries(shells)) {
      fs.rmSync(log, { force: true })
      fs.writeFileSync(file, '舊的內容')
      const got = run(shell === 'cmd' ? `"${entry}" logs export shop -o "${file}" --search "a \\"b\\"" --raw` : `& '${entry}' logs export shop -o '${file}' --search 'a \\"b\\"' --raw`)
      assert.equal(got.status, 0, `${shell}：${got.stdout}${got.stderr}`)
      assert.deepEqual(fs.readFileSync(file), want, shell)
      assert.match(got.stdout, /已匯出到 .*連線\.csv/, shell)
      assert.deepEqual(calls('docker').at(-1), ['exec', '-e', 'DEVDOMAIN_LANG=zh-TW', name, 'devdomain', 'logs', 'export', 'shop', '--search', 'a "b"', '--raw'], `${shell}：檔案的位置不用交給 container`)
    }
    fs.writeFileSync(file, '舊的內容')
    assert.equal(devdomain(`logs export --format xml -o "${file}"`).status, 1)
    assert.equal(fs.readFileSync(file, 'utf8'), '舊的內容', '失敗時不能蓋掉原本的')
    assert.deepEqual(fs.readdirSync(folder), ['連線.csv'], '不能留下暫存檔')
    const nowhere = devdomain(`logs export -o "${path.join(work, 'nowhere', 'a.csv')}"`)
    assert.equal(nowhere.status, 1)
    assert.match(nowhere.stderr, /找不到資料夾/)
    devdomain(`logs export --search "a b\\\\" -o "${file}"`)
    assert.deepEqual(calls('docker').at(-1).slice(-2), ['--search', 'a b\\'], '結尾是反斜線的也不能跟後面黏在一起')
    devdomain('logs export -o') // 沒寫檔案的，讓 container 裡的說明怎麼寫
    assert.deepEqual(calls('docker').at(-1).slice(-3), ['logs', 'export', '-o'])
    devdomain('logs export')
    assert.equal(calls('docker').at(-1)[1], '-i', '沒有 -o 就跟平常一樣直接印出來')
  })
  test('沒有信任憑證，安裝還是會做完', () => {
    const got = devdomain('install')
    assert.equal(calls('certutil').length, 1, '要試著加一次')
    assert.match(got.stdout, /未信任憑證時仍可使用/)
    assert.match(calls('docker').find((c) => c.includes('up')).at(-1), /^TZ=[A-Z][\w/+-]+$/, '時區要跟這台電腦一樣')
    assert.ok(fs.existsSync(shortcut), `要有開始功能表的捷徑：${got.stdout}${got.stderr}`)
    assert.equal(got.status, 0)
  })
  test('單獨執行 trust 時，沒有加進去要算失敗', () => {
    assert.equal(devdomain('trust').status, 1)
  })
  const others = { FAKE_OTHER: 'devdomain' }
  test('還有別套，又拿不到自己的憑證時，一張都不刪', () => {
    const got = devdomain('untrust', { ...others, FAKE_CERT: path.join(work, 'none') })
    assert.deepEqual(calls('certutil'), [])
    assert.match(got.stdout, /無法取得目前這一套的憑證/)
  })
  test('launch --quiet：登入 Windows 時用的，開好就結束，不等按鍵', () => {
    const got = devdomain('launch --quiet')
    assert.equal(got.status, 0, got.stdout + got.stderr)
    assert.ok(!/按 Enter|Press Enter/.test(got.stdout), got.stdout)
  })
  test('還有別套時，移除只動自己的憑證', () => {
    spawnSync('reg.exe', ['add', runKey, '/v', `DevDomain ${name}`, '/d', 'none', '/f']) // 登入 Windows 時開啟的那一項
    const got = devdomain('uninstall --yes', others)
    assert.notEqual(spawnSync('reg.exe', ['query', runKey, '/v', `DevDomain ${name}`]).status, 0, '登入時開啟的也要拿掉')
    assert.equal(got.status, 0, got.stdout + got.stderr)
    assert.deepEqual(calls('certutil'), [], '別套的憑證不能刪') // 這台電腦信任過 DevDomain 的憑證時才測得到
    assert.deepEqual(calls('docker').filter((c) => c[0] === 'rmi'), [], '別套還在用同一個 image')
    // Windows 的搜尋剛好在讀的話，刪掉之後還會看得到一下子
    for (let i = 0; fs.existsSync(shortcut) && i < 50; i++) Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0, 100)
    assert.ok(!fs.existsSync(shortcut), `捷徑要拿掉：${got.stdout}${got.stderr}`)
  })
} finally {
  fs.rmSync(shortcut, { force: true })
  spawnSync('reg.exe', ['delete', runKey, '/v', `DevDomain ${name}`, '/f'])
  fs.rmSync(work, { recursive: true, force: true })
}
console.log(failed ? `\n${failed} 項失敗` : '\n全部通過')
process.exit(failed ? 1 : 0)
