import { describe, expect, it } from 'vitest'
import { ApiError } from './api'
import { currentOS } from './browser'
import { errorsFrom, fieldErrors, fixOf, messageOf } from './problems'
import { action, api as back, copy, project, site, started, web } from './fixtures'
import { after, before, missing, offUsual, ours, portsText, serverTitle, startable } from './projects'
import { completeDomain, describeAction, domainsNeedingHosts, keepUp, proposedDomain, siteUrl } from './sites'
import { ago, isZeroTime } from './time'

describe('網域', () => {
  it.each([
    ['shop', 'shop.localhost'],
    ['https://Shop.localhost:8443/a?b', 'shop.localhost'],
    ['*.shop', '*.shop.localhost'],
    ['api.shop.test', 'api.shop.test'],
    ['localhost', 'localhost'],
    ['', ''],
  ])('%s 會變成 %s', (raw, want) => expect(completeDomain(raw)).toBe(want))

  it('只有不是 .localhost 的才要改 hosts 檔', () => {
    expect(domainsNeedingHosts(['shop', 'a.test', '*.b.test', 'localhost', ''])).toEqual(['a.test'])
  })

  it('填到一半按了開關還存得進去，別的地方改過內容就不行', () => {
    const [saved, draft] = [{ site: site('a') }, { site: site('a', { name: '填到一半' }) }]
    expect(keepUp(draft, saved, { site: site('a', { rev: 2, paused: true }) }).site).toMatchObject({ name: '填到一半', rev: 2, paused: true })
    expect(keepUp(draft, saved, { site: site('a', { rev: 2, targets: ['localhost:9'] }) }).site.rev).toBe(1)
  })

  it('新專案的網域用填的名稱，後端前面那一段留著', () => {
    const shop = { name: 'shop', domain: 'shop' }
    expect([proposedDomain(shop, ''), proposedDomain(shop, ' My-Shop.localhost ')]).toEqual(['shop.localhost', 'my-shop.localhost'])
    expect(proposedDomain({ name: 'shop', domain: 'api.shop' }, 'store')).toBe('api.store.localhost')
  })

  it('網址會帶上不是標準的 port', () => {
    const ports = { httpPort: 8080, httpsPort: 443 }
    expect(siteUrl(site('shop'), ports)).toBe('https://shop.localhost')
    expect(siteUrl(site('shop', {}, { https: 'off' }), ports)).toBe('http://shop.localhost:8080')
    expect(siteUrl(site('*.shop'), ports)).toBe('https://www.shop.localhost')
  })
})

describe('專案', () => {
  it('說得出每個 server 是什麼', () => {
    const runtime = { ...back, path: 'src/Shop.Runtime', label: 'runtime' }
    expect([web, back].map((s) => serverTitle(project({}), s))).toEqual(['前端', '後端'])
    expect([back, runtime].map((s) => serverTitle(project({ servers: [web, back, runtime] }), s))).toEqual(['api', 'runtime'])
    expect(serverTitle(project({ servers: [{ ...back, label: '' }, runtime] }), { ...back, path: 'src/Shop.Control', label: '' })).toBe('Shop.Control')
  })

  it('英文名稱和中文中間要空一格', () => {
    expect(`現在用${after('fix-cart')}`).toBe('現在用 fix-cart')
    expect(`現在用${after('主資料夾')}`).toBe('現在用主資料夾')
    expect(`${before('fix-cart')}沒有啟動成功`).toBe('fix-cart 沒有啟動成功')
    expect(`${before('後端')}沒有啟動成功`).toBe('後端沒有啟動成功')
  })

  it('列出開在哪些 port', () => {
    expect(portsText(project({}), copy('main', { web: [3000], api: [5000] }))).toBe('前端 3000、後端 5000')
    expect(portsText(project({}), copy('main', { web: [3000, 3816] }))).toBe('前端 3000、3816')
    expect(portsText(project({ servers: [web] }), copy('main', { web: [3000] }))).toBe('3000')
  })

  it('找得出哪些 server 不是開在平常的 port', () => {
    const branch = copy('fix-cart', { web: [3006], api: [5000] })
    expect(offUsual(project({ now: 'fix-cart', copies: [branch] }))).toEqual([3000])
    expect(offUsual(project({ now: 'fix-cart', picked: true, copies: [branch] }))).toEqual([])
    expect(offUsual(project({ copies: [copy('main', { web: [3000, 3816] })] }))).toEqual([])
    expect(offUsual(project({}))).toEqual([])
  })

  it('說得出還在啟動、停止中，或改用別台主機', () => {
    const away = { ...back, away: true, remote: 'https://test.example.com/shop' }
    expect(portsText(project({}), started(copy('main', { api: [5000] }), 'web', 'starting'))).toBe('前端 啟動中、後端 5000')
    expect(portsText(project({}), started(copy('main', {}), 'web', 'stopping'))).toBe('前端 停止中')
    expect(portsText(project({ servers: [web, away] }), copy('main', { web: [3000], api: [5000] }))).toBe('前端 3000、後端用 test.example.com')
    expect(portsText(project({ servers: [away] }), undefined)).toBe('用 test.example.com')
    expect(portsText(project({}), undefined)).toBe('')
  })

  it('找得出目前這一份還缺哪些 server', () => {
    expect(missing(project({ missing: ['api'] }))).toEqual([back])
    expect(missing(project({}))).toEqual([])
  })

  it('只列出從這裡啟動的', () => {
    const p = project({ copies: [started(copy('main', { api: [5000] }), 'web')] })
    expect(ours(p).map((s) => s.path)).toEqual(['web'])
    expect(ours(project({}))).toEqual([])
  })

  it('每一份可以啟動哪些 server', () => {
    const p = project({ servers: [web, { ...back, skip: true }], copies: [copy('main', { web: [3000] })] })
    expect(startable(p, 'main')).toEqual([{ path: 'api', title: '後端', together: false }])
    expect(startable(p, 'fix-cart').map((s) => s.title)).toEqual(['前端', '後端'])
  })

  it('說得出要轉去哪裡', () => {
    expect(describeAction(action({ scheme: 'https', targets: ['localhost:7001'] }))).toBe('https://localhost:7001')
    expect(describeAction(action({ type: 'files', folder: 'docs' }))).toBe('sites/docs')
    expect(describeAction(action({ type: 'redirect', redirectTo: 'https://a.localhost' }))).toBe('a.localhost')
  })
})

describe('錯誤', () => {
  it('對到欄位，每個欄位只留第一句', () => {
    const problems = [
      { site: 'a', field: 'domains', message: '1' },
      { site: 'a', field: 'domains', message: '2' },
      { site: 'b', field: 'targets', message: '別筆的' },
    ]
    expect(fieldErrors(problems, 'a')).toEqual({ domains: '1', other: '別筆的' })
    expect(errorsFrom(new ApiError(422, { code: 'invalid', message: '', problems }), 'a')?.domains).toBe('1')
    expect(errorsFrom(new ApiError(500, { code: 'failed', message: 'x' }))).toBeNull()
  })
  it('沒有欄位可以標的時候，直接說是什麼問題', () => {
    const problems = [{ site: 'a', field: 'options.password', message: '還沒設定密碼' }]
    expect(messageOf(new ApiError(422, { code: 'invalid', message: '有欄位要修改', problems }))).toBe('還沒設定密碼')
    expect(messageOf(new ApiError(500, { code: 'failed', message: 'x' }))).toBe('x')
    expect(messageOf(new ApiError(409, { code: 'stale', message: '再試一次' }))).toContain('放棄修改')
  })

  it.each([
    ['no-command', '填啟動指令', '/project/x/settings?edit=command'],
    ['nothing-to-start', '打開設定', '/project/x/settings?edit=start'],
    ['paused', '看專案', '/project/x'],
  ])('改專案的設定就會好的，附上直接過去的按鈕：%s', (code, label, to) => {
    expect(fixOf({ code, message: '', project: 'x' })).toEqual({ label, to })
    expect(fixOf({ code, message: '' })).toBeUndefined()
  })
})

describe('時間和系統', () => {
  it('說成人話', () => {
    const now = Date.parse('2026-12-26T09:00:00Z')
    expect(ago('2026-12-26T08:59:40Z', now)).toBe('剛剛')
    expect(ago('2026-12-26T08:30:00Z', now)).toBe('30 分鐘前')
    expect(ago('2026-12-26T06:00:00Z', now)).toBe('3 小時前')
    expect(isZeroTime('0001-01-01T00:00:00Z')).toBe(true)
  })
  it('認得作業系統', () => {
    expect(currentOS('Mozilla/5.0 (Windows NT 10.0; Win64; x64)')).toBe('windows')
    expect(currentOS('Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7)')).toBe('mac')
    expect(currentOS('Mozilla/5.0 (X11; Linux x86_64)')).toBe('linux')
  })
})
