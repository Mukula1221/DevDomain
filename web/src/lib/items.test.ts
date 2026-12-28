import { describe, expect, it } from 'vitest'
import { action, api, app, copy, project, site, started, web } from './fixtures'
import { isSettling, itemOfHost, itemsOf, itemStarted, launchUrl, lineOf, linesOf, matches, powerOf, projectStatus, steady } from './items'
import type { Project, Site } from './types'

const own = (name: string, over: Partial<Site> = {}) => site(name, { type: 'project', project: 'x', server: 'web', ...over })
const up = project({ copies: [copy('main', { web: [3000], api: [5000] })] })

describe('左邊的清單', () => {
  it('存成自己新增的專案移到上面，下面就不再列', () => {
    const { own: top, auto } = itemsOf(app([own('my-shop')], [up, project({ id: 'y', name: 'blog' })]))
    expect(top.map((i) => [i.key, i.path, i.domain, i.project?.id])).toEqual([['x', '/site/s-my-shop', 'my-shop.localhost', 'x']])
    expect(auto.map((i) => [i.key, i.path, i.domain])).toEqual([['y', '/project/y', 'blog.localhost']])
  })

  it('只接到後端的網域只管後端，專案還是留在下面', () => {
    const front = project({ copies: [copy('main', { web: [3000] })], missing: ['api'] })
    const { own: top, auto } = itemsOf(app([own('shop-api', { server: 'api' })], [front]))
    const [item] = top
    expect([item!.key, item!.text, item!.hint, item!.project!.only]).toEqual(['s-shop-api', '沒有在跑', '', ['api']])
    expect(powerOf(item!.project!)).toBe('start')
    expect(auto.map((i) => [i.key, i.project!.servers.length])).toEqual([['x', 2]])
    expect(itemOfHost([...top, ...auto], 'shop.localhost')!.key).toBe('x')
    expect(itemOfHost([...top, ...auto], 'api.shop.localhost')!.key).toBe('x')
    expect(itemOfHost([...top, ...auto], 'shop-api.localhost')!.key).toBe('s-shop-api')
  })

  it('兩個 server 各有自己的網域時，各管各的', () => {
    const state = app([own('shop'), own('shop-api', { server: 'api' })], [project({ copies: [copy('main', { api: [5000] })], missing: ['web'] })])
    const { own: top, auto } = itemsOf(state)
    expect([top.map((i) => i.text), top.map((i) => i.project!.only), auto.length]).toEqual([['沒有在跑', '在跑'], [['web'], ['api']], 0])
    expect(itemOfHost(top, 'api.shop.localhost')!.key).toBe('s-shop-api')
    expect(linesOf(top[1]!, state).map((l) => [l.from, l.to])).toEqual([['shop-api.localhost', '後端'], ['api.shop.localhost', '後端']])
  })

  it('開好的通知，寫的是使用者取的那個網域', () => {
    const items = Object.values(itemsOf(app([own('my-shop'), own('shop-api', { server: 'api' })], [up]))).flat().filter((i) => 'key' in i)
    expect([['web'], ['api'], ['web', 'api']].map((servers) => itemStarted(items, 'x', servers)!.domain)).toEqual(['my-shop.localhost', 'shop-api.localhost', 'my-shop.localhost'])
  })

  it('只接到後端的網域，前端沒開也算在跑，也只停後端', () => {
    const back = project({ copies: [started(copy('main', { web: [3000], api: [5000] }), 'api')], missing: [] })
    const [item] = itemsOf(app([own('shop-api', { server: 'api' })], [back])).own
    expect([item!.text, item!.hint, powerOf(item!.project!)]).toEqual(['在跑', '3000', 'stop'])
    expect(linesOf(item!, app([own('shop-api', { server: 'api' })], [back])).map((l) => l.from)).toEqual(['shop-api.localhost', 'api.shop.localhost'])
  })

  it('右邊寫 port，用分支時寫是哪個分支', () => {
    const hints = (state: Parameters<typeof itemsOf>[0]) => Object.values(itemsOf(state)).flat().map((i) => ('hint' in i ? i.hint : i.port))
    expect(hints(app([site('a', { targets: ['localhost:8080'] }), site('b', { targets: ['nas:80'] })], [up]))).toEqual(['8080', '', '3000'])
    expect(hints(app([], [project({ now: 'fix-cart', copies: [copy('fix-cart', { web: [3006] })] })]))).toEqual(['fix-cart'])
  })

  it.each([
    ['server 有開', app([site('a')], [], { reach: { 'localhost:5173': 'ok' } }), 'on'],
    ['server 沒開', app([site('a')], [], { reach: { 'localhost:5173': 'refused' } }), 'off'],
    ['https 的目標連不到', app([site('a', { scheme: 'https' })], [], { reach: { 'localhost:5173': 'refused' } }), 'off'],
    ['還沒檢查過', app([site('a')]), 'off'],
    ['別台主機連不到', app([site('a', { targets: ['nas:80'] })], [], { reach: { 'nas:80': 'timeout' } }), 'bad'],
    ['其中一個目標連得到', app([site('a', { targets: ['nas:80', 'nas:81'] })], [], { reach: { 'nas:80': 'timeout', 'nas:81': 'ok' } }), 'on'],
    ['暫停中', app([site('a', { paused: true })], [], { reach: { 'localhost:5173': 'ok' } }), 'paused'],
    ['固定回應不用檢查', app([site('a', { type: 'respond' })]), 'on'],
    ['接到專案', app([own('a')], [up]), 'on'],
    ['接到的專案不見了', app([own('a')]), 'off'],
  ])('%s', (_name, state, tone) => expect(itemsOf(state).own[0]!.tone).toBe(tone))

  it('背景程式沒開時，不會說專案不在清單上', () => {
    const text = (host: object) => itemsOf(app([own('a')], [], { host })).own[0]!.text
    expect(text({ enabled: true, online: false, state: null })).toBe('現在看不到狀態')
    expect(text({ enabled: true, online: true, state: { projects: [], unknown: [] } })).toBe('專案不在清單上')
  })

  it('設定好網域的 server，不再列在還沒有網域的', () => {
    const unknown = [5816, 5817, 5818].map((port) => ({ pid: port, port, command: 'dotnet App.dll' }))
    const left = (...sites: Site[]) => itemsOf(app(sites, [], { host: { enabled: true, online: true, state: { projects: [], unknown } } })).stray.map((s) => s.port)
    expect(left()).toEqual([5816, 5817, 5818])
    expect(left(site('iam', { targets: ['localhost:5816'] }))).toEqual([5817, 5818])
    expect(left(site('iam', { targets: ['localhost:5816'], paused: true, rules: [{ ...action({ targets: ['localhost:5818'] }), path: '/api', stripPrefix: false }] }))).toEqual([5817])
    expect(left(site('nas', { targets: ['nas:5816'] }))).toEqual([5816, 5817, 5818])
  })

  it('專案的狀態先寫正在變的，再寫壞掉的', () => {
    const failure = { job: 'j', copy: 'main', title: '主資料夾', path: 'api', ran: false, code: 1, lines: [], log: true }
    const main = copy('main', { web: [3000] })
    const status = (over: Partial<Project>) => Object.values(projectStatus(project(over))).join(' ')
    expect(status({ copies: [main], failures: [failure] })).toBe('bad 後端沒有啟動成功')
    expect(status({ copies: [started(main, 'web', 'starting')], failures: [failure] })).toBe('moving 前端啟動中')
    expect(status({ copies: [main] })).toBe('on 前端在跑')
    expect(status({ copies: up.copies })).toBe('on 在跑')
    expect(status({ off: true, copies: [main] })).toBe('paused 暫停中')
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

describe('接到哪裡', () => {
  const rules = [{ ...site('r').rules[0], ...site('r'), type: 'project' as const, project: 'x', server: 'api', path: '/api', stripPrefix: false }]
  const state = app([own('my-shop', { rules })], [up])
  const item = itemsOf(state).own[0]!

  it('先列自己新增的網域和路徑規則，再列專案其他 server 的網域', () => {
    expect(linesOf(item, state).map((l) => [l.from, l.url ?? '', l.to, l.detail, l.text])).toEqual([
      ['my-shop.localhost', 'https://my-shop.localhost', '前端', '3000', '在跑'],
      ['/api', '', '後端', '5000', '在跑'],
      ['shop.localhost', 'https://shop.localhost', '前端', '3000', '在跑'],
      ['api.shop.localhost', 'https://api.shop.localhost', '後端', '5000', '在跑'],
    ])
  })

  it('用同一個網域存成自己新增的，不會列兩次', () => {
    const same = app([own('shop')], [up])
    expect(linesOf(itemsOf(same).own[0]!, same).map((l) => l.from)).toEqual(['shop.localhost', 'api.shop.localhost'])
  })

  it('一個請求走哪一條線，比較長的路徑優先', () => {
    const two = { ...item, site: { ...item.site!, rules: [...rules, { ...rules[0]!, path: '/api/v2' }] } }
    const line = (host: string, uri: string) => lineOf(two, { host, uri })
    expect(line('my-shop.localhost', '/')).toBe('s-my-shop')
    expect(line('my-shop.localhost', '/api?x=/api/v2')).toBe('s-my-shop/api')
    expect(line('my-shop.localhost', '/api/v2/users')).toBe('s-my-shop/api/v2')
    expect(line('my-shop.localhost', '/apis')).toBe('s-my-shop')
    expect(line('api.shop.localhost', '/')).toBe('x/api')
    expect(line('nope.localhost', '/')).toBeNull()
  })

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
  })

  it('兩個後端時用網域前面那一段分辨', () => {
    const three = project({ servers: [web, api, { ...api, path: 'jobs', label: 'jobs' }], copies: [copy('main', { web: [3000], jobs: [7000] })] })
    const state = app([], [three])
    expect(linesOf(itemsOf(state).auto[0]!, state).map((l) => [l.to, l.text])).toEqual([['前端', '在跑'], ['api', '沒有在跑'], ['jobs', '在跑']])
  })
})
