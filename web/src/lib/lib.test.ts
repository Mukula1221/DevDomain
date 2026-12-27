import { describe, expect, it } from 'vitest'
import { ApiError } from './api'
import { currentOS } from './browser'
import { errorsFrom, fieldErrors, messageOf } from './problems'
import { after, isMoving, missing, offUsual, ours, portsText, projectOfHost, serverTitle, startable } from './projects'
import { completeDomain, describeAction, domainsNeedingHosts, hasUnchecked, lineState, siteOfHost, siteUrl } from './sites'
import { ago, isZeroTime } from './time'
import type { Action, Config, Project, ProjectCopy, ProjectServer, Site } from './types'

const action = (over: Partial<Action> = {}): Action => ({
  type: 'proxy', targets: ['localhost:5173'], scheme: 'http', folder: '', spa: false, browse: false,
  redirectTo: '', redirectCode: 302, keepPath: true, body: '', status: 200, contentType: '', ...over,
})
const site = (domains: string[], https = 'redirect') => ({ ...action(), id: domains[0], domains, options: { https } }) as unknown as Site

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

  it('網址會帶上不是標準的 port', () => {
    const ports = { httpPort: 8080, httpsPort: 443 }
    expect(siteUrl(site(['shop.localhost']), ports)).toBe('https://shop.localhost')
    expect(siteUrl(site(['shop.localhost'], 'off'), ports)).toBe('http://shop.localhost:8080')
    expect(siteUrl(site(['*.shop.localhost']), ports)).toBe('https://www.shop.localhost')
  })

  it('連線記錄對得到是哪一筆網域', () => {
    const sites = [site(['*.shop.localhost']), site(['api.shop.localhost'])]
    expect(siteOfHost(sites, 'api.shop.localhost')).toBe(sites[1])
    expect(siteOfHost(sites, 'x.shop.localhost')).toBe(sites[0])
    expect(siteOfHost(sites, 'shop.localhost')).toBeUndefined()
  })
})

describe('專案', () => {
  const web: ProjectServer = { path: 'web', label: '', front: true, port: 3000, sure: true, command: '', env: '', skip: false, remote: '', away: false, anyCert: false }
  const back: ProjectServer = { ...web, path: 'api', label: 'api', front: false, port: 5000 }
  const copy = (key: string, ports: Record<string, number[]>): ProjectCopy => ({ key, title: key, branch: '', domain: '', servers: Object.entries(ports).map(([path, list]) => ({ path, ports: list, state: 'running', ours: false, open: false })) })
  const project = (over: Partial<Project>): Project => ({ id: 'x', folder: '', name: 'shop', title: '', redirect: false, off: false, with: [], servers: [web, back], now: 'main', picked: false, copies: [], conflicts: [], failures: [], folders: [{ key: 'main', title: '主資料夾', branch: 'develop' }, { key: 'fix-cart', title: 'fix-cart', branch: 'fix/cart' }], guesses: { web: 'npm run dev', api: 'dotnet run' }, missing: [], gone: false, ...over })
  const started = (c: ProjectCopy, path: string, state: 'running' | 'starting' | 'stopping' = 'running'): ProjectCopy => ({ ...c, servers: [...c.servers.filter((s) => s.path !== path), { path, ports: state === 'starting' ? [] : [3000], state, ours: true, open: false }] })

  it('說得出每個 server 是什麼', () => {
    const runtime = { ...back, path: 'src/Shop.Runtime', label: 'runtime' }
    expect([web, back].map((s) => serverTitle(project({}), s))).toEqual(['前端', '後端'])
    expect([back, runtime].map((s) => serverTitle(project({ servers: [web, back, runtime] }), s))).toEqual(['api', 'runtime'])
    expect(serverTitle(project({ servers: [{ ...back, label: '' }, runtime] }), { ...back, path: 'src/Shop.Control', label: '' })).toBe('Shop.Control')
  })

  it('接在中文後面時，英文名稱前面要空一格', () => {
    expect(`現在用${after('fix-cart')}`).toBe('現在用 fix-cart')
    expect(`現在用${after('主資料夾')}`).toBe('現在用主資料夾')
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
    const p = project({ servers: [web, { ...back, skip: true, command: 'dotnet watch' }], copies: [copy('main', { web: [3000] })] })
    expect(startable(p, 'main')).toEqual([{ path: 'api', title: '後端', command: 'dotnet watch', together: false }])
    expect(startable(p, 'fix-cart').map((s) => s.command)).toEqual(['npm run dev', 'dotnet watch'])
  })

  it('有 server 正在啟動或停止時要更新得快一點', () => {
    expect(isMoving(project({ copies: [copy('main', { web: [3000] })] }))).toBe(false)
    expect(isMoving(project({ copies: [started(copy('main', {}), 'web', 'starting')] }))).toBe(true)
  })

  it('連線記錄對得到是哪個專案', () => {
    const all = [project({}), project({ id: 'y', name: 'shop-admin' })]
    const find = (host: string) => projectOfHost(all, host)?.project.id
    expect(['shop.localhost', 'api.shop.localhost', 'shop-fix-cart.localhost', 'api.shop-admin.localhost', 'nope.localhost', 'shop.test'].map(find)).toEqual(['x', 'x', 'x', 'y', undefined, undefined])
    expect(projectOfHost(all, 'api.shop.localhost')?.current).toBe(true)
    expect(projectOfHost(all, 'shop-fix-cart.localhost')?.current).toBe(false)
  })
})

describe('線的狀態', () => {
  it('暫停優先，其次看目標連不連得到', () => {
    expect(lineState(action(), true, { 'localhost:5173': 'ok' })).toBe('paused')
    expect(lineState(action(), false, {})).toBe('checking')
    expect(lineState(action(), false, { 'localhost:5173': 'refused' })).toBe('down')
    expect(lineState(action({ targets: ['a:1', 'b:2'] }), false, { 'a:1': 'refused', 'b:2': 'ok' })).toBe('ok')
    expect(lineState(action({ targets: ['a:1', 'b:2'] }), false, { 'a:1': 'refused' })).toBe('checking')
    expect(lineState(action({ type: 'respond' }), false, {})).toBe('ok')
  })

  it('只有還沒檢查過的目標才算在檢查中', () => {
    const config = (sites: Partial<Site>[], paused = false) => ({ paused, sites: sites.map((s) => ({ ...action(), rules: [], paused: false, ...s })) }) as unknown as Config
    expect(hasUnchecked(config([{ type: 'respond' }]), {})).toBe(false)
    expect(hasUnchecked(config([{}]), {})).toBe(true)
    expect(hasUnchecked(config([{}]), { 'localhost:5173': 'refused' })).toBe(false)
    expect(hasUnchecked(config([{ paused: true }]), {})).toBe(false)
    expect(hasUnchecked(config([{}], true), {})).toBe(false)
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
