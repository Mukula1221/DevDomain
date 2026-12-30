import { expect, it } from 'vitest'
import { bundlesOf, bundlesWith, bundleState, crateMatches, afterFold, domainFor, domainsOf, groupsUsing, groupsWith, locate, noteFor, overlaps, sameNeed } from './bundles'
import { app, container, crate, projectGroup, site, supply } from './fixtures'
import { itemsOf } from './items'

const file = 'C:\\work\\shop\\compose.yaml'
const compose = (name: string, over: Parameters<typeof crate>[1] = {}) => crate(name, { file, project: 'shop', service: name, ...over })

it('一個 compose 專案一塊，同一個檔案用不同的名稱開的要分開，不屬於 compose 的最後', () => {
  const got = bundlesOf([crate('redis'), compose('web'), compose('db'), compose('db-2', { project: 'demo' }), compose('db', { engine: 'docker@Ubuntu', file: '/mnt/c/work/shop/compose.yaml' })])
  expect(got.map((b) => [b.title, b.crates.map((c) => c.name)])).toEqual([
    ['demo', ['db-2']],
    ['shop', ['db', 'web']],
    ['shop · WSL Ubuntu', ['db']],
    ['單獨的 container', ['redis']],
  ])
  expect(got[1]!.whole).toEqual({ engine: 'docker', name: '', file, project: 'shop', service: '' })
  expect(got[3]!.whole).toBeUndefined()
  expect(bundlesOf([crate('x', { project: 'odd' })])[0]!.whole).toBeUndefined() // 不知道檔案在哪裡，不能整組操作
})

it('後來才加上 override 檔的，還是同一塊', () => {
  const both = `${file},C:\\work\\shop\\compose.override.yaml`
  const got = bundlesOf([compose('web'), compose('db', { file: both })])
  expect(got.map((b) => b.crates.length)).toEqual([2])
  expect(sameNeed({ ...got[0]!.whole!, project: '' }, { ...got[0]!.whole!, file: both })).toBe(true)
})

it('搜尋和篩選：一個都沒有的整塊不列', () => {
  const all = bundlesOf([compose('web', { ports: [8080] }), compose('db', { state: 'stopped', image: 'postgres:18' }), crate('redis')])
  const names = (query: string, only: 'all' | 'on' | 'off' = 'all') => bundlesWith(all, query, only).map((b) => b.crates.map((c) => c.name).join())
  expect([names(''), names(' Postgres '), names(':8080'), names('shop'), names('', 'on'), names('', 'off'), names('redis', 'off')]).toEqual([['db,web', 'redis'], ['db'], ['web'], ['db,web'], ['web', 'redis'], ['db'], []])
})

it('收合的記著哪幾塊，已經不在的順便拿掉', () => {
  const [shop, other] = bundlesOf([compose('web'), crate('redis')])
  expect(afterFold([shop!, other!], ['gone', shop!.id], other!.id, true)).toEqual([shop!.id, other!.id])
  expect(afterFold([shop!, other!], [shop!.id], shop!.id, false)).toEqual([])
})

it('網址說的是哪一個：整個 compose 後面有斜線，才不會跟裡面同名的混在一起', () => {
  const all = bundlesOf([compose('shop'), compose('web'), crate('redis')])
  const at = (find: string) => {
    const got = locate(all, find)
    return got && [got.bundle.title, got.crate?.name]
  }
  expect([at('docker-shop/'), at('docker-shop'), at('docker-web'), at('docker-redis'), at('docker-gone')]).toEqual([['shop', undefined], ['shop', 'shop'], ['shop', 'web'], ['單獨的 container', 'redis'], undefined])
  expect(locate(bundlesOf([compose('web')]), 'docker-shop')?.bundle.title).toBe('shop') // 以前的事件沒有斜線
})

it('說明用名稱認，整個 compose 和裡面的各寫各的', () => {
  const [shop] = bundlesOf([compose('web')])
  const notes = [{ ...shop!.whole!, note: '整組' }, { engine: 'docker', name: 'web', file: '', project: '', service: '', note: '網站' }]
  expect([noteFor(notes, shop!.whole), noteFor(notes, shop!.crates[0]), noteFor(notes, crate('redis')), noteFor(undefined, shop!.whole), noteFor(notes, undefined)]).toEqual(['整組', '網站', '', '', ''])
})

it('有 DevDomain 自己的那一塊不能整組操作', () => {
  expect(bundlesOf([compose('web'), compose('devdomain', { own: true })])[0]!.whole).toBeUndefined()
})

it('整塊的狀態：有一部分沒開時兩個按鈕都要有，跑完就結束的不算沒開', () => {
  const state = (...crates: ReturnType<typeof crate>[]) => {
    const { tone, text, up, down } = bundleState(crates)
    return [tone, text, up, down]
  }
  const job = crate('migrate', { state: 'stopped', finished: true })
  expect(state(crate('a'), crate('b'))).toEqual(['on', '執行中', true, false])
  expect(state(crate('a'), job)).toEqual(['on', '執行中', true, false])
  expect(state(crate('a'), crate('b', { state: 'stopped' }))).toEqual(['on', '1 個在執行', true, true])
  expect(state(crate('a', { state: 'stopped' }), job)).toEqual(['off', '未執行', false, true])
  expect(state(crate('a'), crate('b', { state: 'starting' }))).toEqual(['moving', '啟動中', true, false])
  expect(state(crate('a'), crate('b', { state: 'unhealthy' }))).toEqual(['bad', '健康檢查未通過', true, false])
})

it('寫出在哪些群組裡，整個 compose 和裡面的其中一個分開算', () => {
  const [bundle] = bundlesOf([compose('web'), compose('db')])
  const whole = { file: 'c:/work/shop/compose.yaml' }
  const groups = [
    projectGroup('網站', {}, { containers: [supply('', 'running', 1, whole)] }),
    projectGroup('後台', {}, { containers: [supply('db', 'running', 1, whole)] }),
    projectGroup('別的', {}, { containers: [supply('', 'running', 1, { ...whole, project: 'demo' })] }),
  ]
  expect([groupsWith(bundle!.whole!, groups), groupsWith(bundle!.crates[0]!, groups)].map((all) => all.map((g) => g.name))).toEqual([['網站'], ['後台']])
  expect(groupsUsing(bundle!.crates[0]!, groups).map((g) => g.name)).toEqual(['網站', '後台']) // 整個在群組裡，裡面的也會用到
  expect([overlaps(bundle!.whole!, bundle!.crates[0]!), overlaps(bundle!.crates[0]!, bundle!.crates[1]!), overlaps(crate('redis'), bundle!.whole!)]).toEqual([true, false, false])
})

it('同一個 compose 檔在 WSL 裡外的寫法不同，加過的不會再加一次', () => {
  const need = (over: object) => ({ engine: 'docker@Ubuntu', name: '', file: 'C:\\work\\shop\\compose.yaml', project: '', service: '', ...over })
  const [bundle] = bundlesOf([compose('db', { engine: 'docker@Ubuntu', file: '/mnt/c/work/shop/compose.yaml' })])
  expect(sameNeed(need({}), bundle!.whole!)).toBe(true)
  expect(sameNeed(need({ project: 'demo' }), bundle!.whole!)).toBe(false)
  expect(sameNeed(need({ engine: 'docker' }), bundle!.whole!)).toBe(false)
  expect(sameNeed(need({ name: 'db', file: '' }), need({ name: 'db' }))).toBe(true) // 有名稱的只看名稱
})

it('列出接到它的網域：自己新增的，和自動有的', () => {
  const state = app([site('mine', { targets: ['localhost:8080'] }), site('far', { targets: ['nas:8080'] })])
  const items = itemsOf({ ...state, host: { ...state.host, state: { ...state.host.state!, containers: [container('blog', { port: 9000, domain: 'blog.localhost' }), container('odd', { port: 0, domain: '' })] } } })
  const domains = (c: ReturnType<typeof crate>) => domainsOf(c, items).map((i) => [i.domain, i.path])
  expect(domains(crate('web', { ports: [8080] }))).toEqual([['mine.localhost', '/site/s-mine']])
  expect(domains(crate('blog', { ports: [9000] }))).toEqual([['blog.localhost', '/container/blog']])
  expect(domains(crate('odd'))).toEqual([])
})

it('搜尋：名稱、image、compose 專案都找得到，左邊已經有的不重複', () => {
  const boxes = itemsOf({ ...app([]), host: { ...app([]).host, state: { ...app([]).host.state!, containers: [container('blog')] } } }).boxes
  const all = [crate('blog'), compose('db', { image: 'postgres:18' }), crate('cache', { image: 'redis:8' })]
  const names = (words: string) => crateMatches(all, boxes, words).map((c) => c.name)
  expect([names('postgres'), names('shop'), names('blog'), names('cache'), names('')]).toEqual([['db'], ['db'], [], ['cache'], []])
})

it('建立網域時的名稱', () => {
  expect(domainFor(compose('Web_App'))).toBe('web-app.shop.localhost')
  expect(domainFor(crate('my.nginx_1'))).toBe('my-nginx-1.localhost')
})
