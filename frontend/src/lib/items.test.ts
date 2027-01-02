import { describe, expect, it } from 'vitest'
import { app, copy, project, rule, site, started } from './fixtures'
import { isSettling, itemOfHost, itemsOf, itemStarted, launchUrl, matches, powerOf, projectStatus, steady } from './items'
import type { Project, Site } from './types'

const own = (name: string, over: Partial<Site> = {}) => site(name, { type: 'project', project: 'x', server: 'web', ...over })
const up = project({ copies: [copy('main', { web: [3000], api: [5000] })] })

describe('左邊的清單', () => {
  it('有存過網域的專案，不再列自動的網域', () => {
    const { own: top, auto } = itemsOf(app([own('my-shop')], [up, project({ id: 'y', name: 'blog' })]))
    expect(top.map((i) => [i.key, i.path, i.domain, i.project?.id])).toEqual([['x', '/site/s-my-shop', 'my-shop.localhost', 'x']])
    expect(auto.map((i) => [i.key, i.path, i.domain])).toEqual([['y', '/auto/y', 'blog.localhost']])
  })

  it('只接到後端的網域只管後端，專案還是留在下面', () => {
    const front = project({ copies: [copy('main', { web: [3000] })], missing: ['api'] })
    const { own: top, auto } = itemsOf(app([own('shop-api', { server: 'api' })], [front]))
    const [item] = top
    expect([item!.key, item!.text, item!.hint, item!.project!.only]).toEqual(['s-shop-api', '未執行', '', ['api']])
    expect(powerOf(item!.project!)).toBe('start')
    expect(auto.map((i) => [i.key, i.project!.servers.length])).toEqual([['x', 2]])
    expect(itemOfHost([...top, ...auto], 'shop.localhost')!.key).toBe('x')
    expect(itemOfHost([...top, ...auto], 'api.shop.localhost')!.key).toBe('x')
    expect(itemOfHost([...top, ...auto], 'shop-api.localhost')!.key).toBe('s-shop-api')
  })

  it('兩個 server 各有自己的網域時，各管各的', () => {
    const state = app([own('shop'), own('shop-api', { server: 'api' })], [project({ copies: [copy('main', { api: [5000] })], missing: ['web'] })])
    const { own: top, auto } = itemsOf(state)
    expect([top.map((i) => i.text), top.map((i) => i.project!.only), auto.length]).toEqual([['未執行', '執行中'], [['web'], ['api']], 0])
    expect(itemOfHost(top, 'api.shop.localhost')!.key).toBe('s-shop-api')
  })

  it('兩個網域都接到同一個伺服器時，只有第一個代表整個專案', () => {
    const { own: top } = itemsOf(app([own('shop'), own('store')], [up]))
    expect(top.map((i) => [i.key, i.whole, i.project!.servers.length])).toEqual([['x', true, 2], ['s-store', false, 1]])
  })

  it('開好的通知，寫的是使用者取的那個網域', () => {
    const items = Object.values(itemsOf(app([own('my-shop'), own('shop-api', { server: 'api' })], [up]))).flat().filter((i) => 'key' in i)
    expect([['web'], ['api'], ['web', 'api']].map((servers) => itemStarted(items, 'x', servers)!.domain)).toEqual(['my-shop.localhost', 'shop-api.localhost', 'my-shop.localhost'])
  })

  it('只接到後端的網域，前端沒開也算在跑', () => {
    const [item] = itemsOf(app([own('shop-api', { server: 'api' })], [project({ copies: [copy('main', { api: [5000] })] })])).own
    expect([item!.text, item!.hint]).toEqual(['執行中', ':5000'])
  })

  it('右邊一律寫 port，平常的 port 接得過來就寫平常的', () => {
    const hints = (state: Parameters<typeof itemsOf>[0]) => Object.values(itemsOf(state)).flat().map((i) => ('hint' in i ? i.hint : i.port))
    expect(hints(app([site('a', { targets: ['localhost:8080'] }), site('b', { targets: ['nas:80'] })], [up]))).toEqual([':8080', '', ':3000'])
    expect(hints(app([site('a', { targets: ['localhost:8080', 'nas:80', 'localhost:8081'] })]))).toEqual([':8080、:8081']) // 只寫一個的話，看起來像只接到那裡
    const other = { now: 'fix-cart', copies: [copy('fix-cart', { web: [3006] })] }
    expect(hints(app([], [project(other), project({ ...other, id: 'y', picked: true }), project({ id: 'z' })]))).toEqual([':3006', ':3000', ''])
  })

  it.each([
    ['server 有開', app([site('a')], [], { reach: { 'localhost:5173': 'ok' } }), 'on'],
    ['server 沒開', app([site('a')], [], { reach: { 'localhost:5173': 'refused' } }), 'off'],
    ['https 的目標連不到', app([site('a', { scheme: 'https' })], [], { reach: { 'localhost:5173': 'refused' } }), 'off'],
    ['還沒已檢查', app([site('a')]), 'off'],
    ['別台主機連不到', app([site('a', { targets: ['nas:80'] })], [], { reach: { 'nas:80': 'timeout' } }), 'off'],
    ['名稱打錯，找不到主機', app([site('a', { targets: ['nsa:80'] })], [], { reach: { 'nsa:80': 'unresolved' } }), 'bad'],
    ['其中一個目標連得到', app([site('a', { targets: ['nas:80', 'nas:81'] })], [], { reach: { 'nas:80': 'timeout', 'nas:81': 'ok' } }), 'on'],
    ['已暫停', app([site('a', { paused: true })], [], { reach: { 'localhost:5173': 'ok' } }), 'paused'],
    ['固定回應不用檢查', app([site('a', { type: 'respond' })]), 'on'],
    ['接到專案', app([own('a')], [up]), 'on'],
    ['接到的專案不見了', app([own('a')]), 'off'],
  ])('%s', (_name, state, tone) => expect(itemsOf(state).own[0]!.tone).toBe(tone))

  it.each<[string, Partial<Site>, Record<string, string>, string]>([
    ['連得到', {}, { 'localhost:5173': 'ok' }, '執行中'],
    ['還沒已檢查', {}, {}, '檢查中'],
    ['沒有回應的寫出是哪個 port', {}, { 'localhost:5173': 'refused' }, 'localhost:5173 沒有回應'],
    ['好幾個都沒有回應', { targets: ['localhost:1', 'localhost:2'] }, { 'localhost:1': 'refused', 'localhost:2': 'timeout' }, 'localhost:1、localhost:2 都沒有回應'],
    ['只開了一個', { targets: ['localhost:1', 'localhost:2'] }, { 'localhost:1': 'ok', 'localhost:2': 'refused' }, '執行中，localhost:2 沒有回應'],
    ['一個還沒檢查完', { targets: ['localhost:1', 'localhost:2'] }, { 'localhost:1': 'refused' }, '檢查中'],
    ['其他主機', { targets: ['nas:80'] }, { 'nas:80': 'timeout' }, 'nas:80 沒有回應'],
    ['名稱打錯', { targets: ['nsa:80'] }, { 'nsa:80': 'unresolved' }, '找不到主機 nsa'],
    ['好幾台的名稱都打錯', { targets: ['nsa:80', 'nsb:80'] }, { 'nsa:80': 'unresolved', 'nsb:80': 'unresolved' }, '找不到主機 nsa、nsb'],
    ['有開，但是 container 連不到', { scheme: 'https' }, { 'localhost:5173': 'hidden' }, '無法連線到 localhost:5173'],
    ['電腦上的資料夾還在', { type: 'files', folder: 'C:\\work\\docs' }, { 'C:\\work\\docs': 'ok' }, '正常'],
    ['電腦上的資料夾不見了', { type: 'files', folder: 'C:\\work\\docs' }, { 'C:\\work\\docs': 'gone' }, '找不到 C:\\work\\docs'],
    ['電腦上的資料夾還沒檢查', { type: 'files', folder: 'C:\\work\\docs' }, {}, '檢查中'],
    ['sites 裡面的不用檢查', { type: 'files', folder: 'docs' }, {}, '正常'],
    ['每個目標的原因不一樣', { targets: ['localhost:1', 'nsa:80'] }, { 'localhost:1': 'refused', 'nsa:80': 'unresolved' }, '找不到主機 nsa，localhost:1 沒有回應'],
  ])('沒有專案的網域，狀態寫得出是哪個目標：%s', (_name, over, reach, want) => expect(itemsOf(app([site('a', over)], [], { reach })).own[0]!.text).toBe(want))

  it('背景程式沒開時，不會說專案不在清單上', () => {
    const text = (host: object) => itemsOf(app([own('a')], [], { host })).own[0]!.text
    expect(text({ enabled: true, online: false, state: null })).toBe('無法取得狀態')
    expect(text({ enabled: true, online: true, state: { projects: [], unknown: [] } })).toBe('專案不在清單中')
    const files = app([site('docs', { type: 'files', folder: 'C:\\work\\docs' })], [], { host: { enabled: true, online: false, state: null } })
    expect([itemsOf(files).own[0]!.text, isSettling(files)]).toEqual(['無法取得狀態', false]) // 問不到的時候不用一直急著問
  })

  it('設定好網域的 server，不再列在還沒有網域的', () => {
    const unknown = [5816, 5817, 5818].map((port) => ({ pid: port, port, command: 'dotnet App.dll' }))
    const left = (...sites: Site[]) => itemsOf(app(sites, [], { host: { enabled: true, online: true, state: { projects: [], unknown } } })).stray.map((s) => s.port)
    expect(left()).toEqual([5816, 5817, 5818])
    expect(left(site('iam', { targets: ['localhost:5816'] }))).toEqual([5817, 5818])
    expect(left(site('iam', { targets: ['localhost:5816'], paused: true, rules: [rule('/api', { targets: ['localhost:5818'] })] }))).toEqual([5817])
    expect(left(site('nas', { targets: ['nas:5816'] }))).toEqual([5816, 5817, 5818])
  })

  it('專案的狀態先寫正在變的，再寫壞掉的', () => {
    const failure = { job: 'j', copy: 'main', title: '主資料夾', path: 'api', ran: false, code: 1, lines: [], log: true, fix: '' as const }
    const main = copy('main', { web: [3000] })
    const status = (over: Partial<Project>) => Object.values(projectStatus(project(over))).join(' ')
    expect(status({ copies: [main], failures: [failure] })).toBe('bad api 啟動失敗')
    expect(status({ copies: [started(main, 'web', 'starting')], failures: [failure] })).toBe('moving web 啟動中')
    expect(status({ copies: [main] })).toBe('on web 執行中')
    expect(status({ copies: up.copies })).toBe('on 執行中')
    expect(status({ off: true, copies: [main] })).toBe('paused 已暫停')
    expect(status({ gone: true })).toBe('off 找不到資料夾')
  })

  it('用名稱、分支、專案都找得到', () => {
    const [item] = itemsOf(app([own('my-shop', { name: '購物車' })], [up])).own
    expect(['my-shop', '購物車', 'fix/cart', 'nope'].map((w) => matches(item!, w))).toEqual([true, true, true, false])
  })

  it('頁面開著時順序不變，新的排在後面', () => {
    const list = (...names: string[]) => itemsOf(app([], names.map((name) => project({ id: name, name })))).auto
    expect(steady(list('a', 'b', 'c'), list('c', 'd', 'a', 'b')).map((i) => i.key)).toEqual(['a', 'b', 'c', 'd'])
    expect(steady([], list('c', 'a')).map((i) => i.key)).toEqual(['c', 'a'])
  })
})

describe('連線記錄', () => {
  it('連線記錄對得到是哪一列', () => {
    const { own: top, auto } = itemsOf(app([site('wild', { domains: ['*.wild.localhost'] }), site('exact', { domains: ['a.wild.localhost'] })], [up, project({ id: 'y', name: 'shop-admin' })]))
    const find = (host: string) => itemOfHost([...top, ...auto], host)?.key
    expect(['a.wild.localhost', 'b.wild.localhost', 'wild.localhost'].map(find)).toEqual(['s-exact', 's-wild', undefined])
    expect(['shop.localhost', 'api.shop.localhost', 'shop-fix-cart.localhost', 'api.shop-admin.localhost', 'nope.localhost', 'shop.test'].map(find)).toEqual(['x', 'x', 'x', 'y', undefined, undefined])
  })
})

describe('啟動', () => {
  it('還有沒開的就能啟動，從這裡啟動的才能停', () => {
    expect(powerOf(project({ missing: ['api'] }))).toBe('start')
    expect(powerOf(project({ copies: [started(copy('main', {}), 'web')] }))).toBe('stop')
    expect(powerOf(project({ copies: [copy('main', { web: [3000] }), started(copy('fix-cart', {}), 'web')] }))).toBe('stop') // 別的分支也算
    expect(powerOf(up)).toBeNull()
  })

  it('開好之後，目前使用的打開平常的網址，其他分支打開它自己的', () => {
    const [item] = itemsOf(app([own('my-shop')], [up])).own
    expect(launchUrl(up, 'main', ['web', 'api'], item, 443)).toBe('https://my-shop.localhost')
    expect(launchUrl(up, 'main', ['api'], item, 443)).toBe('https://api.shop.localhost')
    expect(launchUrl(up, 'fix-cart', ['web'], item, 8443)).toBe('https://shop-fix-cart.localhost:8443')
  })

  it('有 server 正在變，或還沒檢查過目標時，要問得快一點', () => {
    expect(isSettling(app([], [up]))).toBe(false)
    expect(isSettling(app([], [project({ copies: [started(copy('main', {}), 'web', 'starting')] })]))).toBe(true)
    expect(isSettling(app([site('a')]))).toBe(true)
    expect(isSettling(app([site('a')], [], { reach: { 'localhost:5173': 'refused' } }))).toBe(false)
    expect(isSettling(app([site('a', { paused: true })]))).toBe(false)
    expect(isSettling(app([site('docs', { type: 'files', folder: 'C:\\work\\docs' })]))).toBe(true)
    expect(isSettling(app([site('docs', { type: 'files', folder: 'C:\\work\\docs' })], [], { reach: { 'C:\\work\\docs': 'gone' } }))).toBe(false)
  })
})
