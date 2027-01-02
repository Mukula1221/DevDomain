import { describe, expect, it } from 'vitest'
import { ApiError } from './api'
import { currentOS } from './browser'
import { errorsFrom, fieldErrors, fixOf, messageOf } from './problems'
import { action, api as back, copy, project, site, started, web } from './fixtures'
import { t } from './lang'
import { missing, narrow, offUsual, ours, serverTitle, startable, whereText } from './projects'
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

  it('新專案的網域用填的名稱，前面有一段的留著', () => {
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
  it('只有一個就叫伺服器，有好幾個時用資料夾名稱分辨', () => {
    const titles = (folder: string, ...paths: string[]) => {
      const p = project({ folder, servers: paths.map((path) => ({ ...web, path })) })
      return p.servers.map((s) => serverTitle(p, s))
    }
    expect(titles('/work/shop', 'src/web')).toEqual(['伺服器'])
    expect(titles('/work/shop', 'src/web', 'src/server/Shop.Api')).toEqual(['web', 'Shop.Api'])
    expect(titles('C:\\work\\shop', '.', 'api')).toEqual(['shop', 'api'])
    expect(titles('/work/shop', 'a/server', 'b/server', 'web')).toEqual(['a/server', 'b/server', 'web'])
    const one = narrow(project({}), ['api']) // 只看其中一個時，名稱跟別的地方一樣
    expect(serverTitle(one, one.servers[0]!)).toBe('api')
  })

  it('英文名稱和中文中間要空一格', () => {
    expect(t('已切換到{title}，請重新整理已開啟的頁面', 'fix-cart')).toBe('已切換到 fix-cart，請重新整理已開啟的頁面')
    expect(t('已切換到{title}，請重新整理已開啟的頁面', '主資料夾')).toBe('已切換到主資料夾，請重新整理已開啟的頁面')
    expect(t('{name}好了', 'fix-cart')).toBe('fix-cart 好了')
    expect(t('{name}好了', '伺服器')).toBe('伺服器好了')
  })

  it('總覽寫得出哪個分支在跑、開在哪裡', () => {
    const away = { ...back, away: true, remote: 'https://test.example.com/shop' }
    const branch = copy('fix-cart', { web: [3006] })
    const say = (over: Parameters<typeof project>[0]) => whereText(project(over))
    expect(say({ copies: [copy('main', { web: [3000], api: [5000] })] })).toBe('web 3000、api 5000')
    expect(say({ servers: [web], copies: [copy('main', { web: [3000] })] })).toBe('localhost:3000')
    expect(say({ servers: [web], copies: [branch] })).toBe('fix-cart　localhost:3006')
    expect(say({ servers: [web], copies: [branch], picked: true })).toBe('fix-cart　localhost:3000') // 平常的 port 接過來了
    expect(say({ copies: [copy('main', { web: [3000] }), branch] })).toBe('2 個分支')
    expect(say({ servers: [web, away], copies: [copy('main', { web: [3000] })] })).toBe('web 3000、api 使用 test.example.com')
    expect([say({ servers: [away] }), say({})]).toEqual(['使用 test.example.com', ''])
  })

  it('找得出哪些 server 不是開在平常的 port', () => {
    const branch = copy('fix-cart', { web: [3006], api: [5000] })
    expect(offUsual(project({ now: 'fix-cart', copies: [branch] }))).toEqual([3000])
    expect(offUsual(project({ now: 'fix-cart', picked: true, copies: [branch] }))).toEqual([])
    expect(offUsual(project({ copies: [copy('main', { web: [3000, 3816] })] }))).toEqual([])
    expect(offUsual(project({}))).toEqual([])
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
    expect(startable(p, 'main')).toEqual([{ path: 'api', title: 'api', together: false }])
    expect(startable(p, 'fix-cart').map((s) => s.title)).toEqual(['web', 'api'])
  })

  it('說得出要轉去哪裡', () => {
    expect(describeAction(action({ scheme: 'https', targets: ['localhost:7001'] }))).toBe('https://localhost:7001')
    expect(describeAction(action({ type: 'files', folder: 'docs' }))).toBe('sites/docs')
    expect(describeAction(action({ type: 'files', folder: 'C:\\work\\docs' }))).toBe('C:\\work\\docs')
    expect(describeAction(action({ type: 'files', folder: '/home/me/docs' }))).toBe('/home/me/docs')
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
    expect(fieldErrors(problems, ['a'])).toEqual({ domains: '1', other: '別筆的' })
    expect(errorsFrom(new ApiError(422, { code: 'invalid', message: '', problems }), ['a'])?.domains).toBe('1')
    expect(errorsFrom(new ApiError(500, { code: 'failed', message: 'x' }))).toBeNull()
  })
  it('沒有欄位可以標的時候，直接說是什麼問題', () => {
    const problems = [{ site: 'a', field: 'options.password', message: '尚未設定密碼' }]
    expect(messageOf(new ApiError(422, { code: 'invalid', message: '有欄位需要修改', problems }))).toBe('尚未設定密碼')
    expect(messageOf(new ApiError(500, { code: 'failed', message: 'x' }))).toBe('x')
    expect(messageOf(new ApiError(409, { code: 'stale', message: '重試' }))).toContain('放棄修改')
  })

  it.each([
    ['no-command', '填寫啟動指令', '/project/x/settings?edit=command'],
    ['nothing-to-start', '開啟設定', '/project/x/settings?edit=start'],
    ['paused', '檢視專案', '/project/x'],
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
