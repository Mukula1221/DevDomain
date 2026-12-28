import { describe, expect, it } from 'vitest'
import { api, app, copy, project, site, started, web } from './fixtures'
import { type Group, groupsOf, moved, orderOf, removalOf, serverFolder } from './groups'
import { itemsOf } from './items'
import type { AppState, Project, Site } from './types'

const own = (name: string, over: Partial<Site> = {}) => site(name, { type: 'project', project: 'x', server: 'web', ...over })
const rule = (path: string, server: string) => ({ ...own('r'), path, server, stripPrefix: false })
const lists = (state: AppState) => {
  const items = itemsOf(state)
  return { ...items, ...groupsOf(items, state) }
}
const outline = ({ groups, loose }: { groups: Group[]; loose: { domain: string }[] }) => [...groups.map((g) => `${g.item.project!.name}：${g.domains.map((d) => d.domain.replace('.localhost', '')).join('、')}`), ...loose.map((i) => i.domain.replace('.localhost', ''))]

describe('照專案分組', () => {
  const blog = project({ id: 'y', name: 'blog' })

  it('接到專案的放在專案底下，其他的另外一區', () => {
    const { groups, loose } = lists(app([site('hello', { type: 'respond' }), own('my-shop')], [project(), blog]))
    expect(outline({ groups, loose })).toEqual(['shop：my-shop', 'blog：blog', 'hello'])
    expect(groups.map((g) => [g.item.key, g.item.path, g.item.domain])).toEqual([['p-x', '/project/x', 'my-shop.localhost'], ['p-y', '/project/y', 'blog.localhost']])
    expect(groups[1]!.domains[0]!.path).toBe('/auto/y')
  })

  it('有兩個網域時，代表整個專案的排第一個', () => {
    expect(outline(lists(app([own('shop-api', { server: 'api' }), own('my-shop')], [project()])))).toEqual(['shop：my-shop、shop-api'])
    expect(outline(lists(app([own('shop-api', { server: 'api' })], [project()])))).toEqual(['shop：shop、shop-api'])
  })

  it('專案那一列看得到全部的伺服器，不是只有其中一個網域的', () => {
    const [group] = lists(app([own('my-shop'), own('shop-api', { server: 'api' })], [project({ copies: [copy('main', { api: [5000] })] })])).groups
    expect([group!.item.project!.servers.length, group!.item.text]).toEqual([2, 'api 在跑'])
    expect(group!.domains.map((d) => [d.project!.servers.length, d.text])).toEqual([[1, '沒有在跑'], [1, '在跑']])
  })

  it('每個網域都暫停時，專案才算暫停', () => {
    const tone = (...sites: Site[]) => lists(app(sites, [project()])).groups[0]!.item.tone
    expect(tone(own('a', { paused: true }), own('b', { server: 'api' }))).toBe('off')
    expect(tone(own('a', { paused: true }), own('b', { server: 'api', paused: true }))).toBe('paused')
  })

  it('背景程式沒開時看不到專案，網域都還在', () => {
    const { groups, loose } = lists(app([own('my-shop')], [], { host: { enabled: true, online: false, state: null } }))
    expect([groups.length, loose.map((i) => i.domain)]).toEqual([0, ['my-shop.localhost']])
  })

  it('專案和沒有專案的網域各自調整順序，一個專案的網域一起動', () => {
    const state = app([site('a'), own('one'), own('two', { project: 'y' }), own('one-api', { server: 'api' }), site('b')], [project(), blog, project({ id: 'z', name: 'new' })])
    const order = orderOf(lists(state))
    expect(order).toEqual([['s-one', 's-one-api'], ['s-two'], ['s-a'], ['s-b']]) // new 還沒有存過網域，不能調整
    expect(moved(order, 1, 0)).toEqual(['s-two', 's-one', 's-one-api', 's-a', 's-b'])
    expect(moved(order, 2, 3)).toEqual(['s-one', 's-one-api', 's-two', 's-b', 's-a'])
  })
})

describe('刪除時一起移除什麼', () => {
  const remove = (sites: Site[], projects: Project[], pick: (all: ReturnType<typeof lists>) => Parameters<typeof removalOf>[0]) => {
    const state = app(sites, projects)
    const all = lists(state)
    const r = removalOf(pick(all), all)
    return { sites: r.sites.map((s) => s.id), servers: r.servers.map((s) => s.path), whole: r.whole, broken: r.broken, running: r.running, others: r.others }
  }
  const nothing = { sites: [], servers: [], whole: false, broken: [], running: [], others: false }

  it('沒有接到專案的，只刪網域', () => {
    expect(remove([site('hello')], [], (l) => l.loose[0]!)).toEqual({ ...nothing, sites: ['s-hello'] })
  })

  it('專案只有這個網域時，專案也一起移除', () => {
    expect(remove([own('my-shop')], [project()], (l) => l.own[0]!)).toEqual({ ...nothing, sites: ['s-my-shop'], servers: ['web', 'api'], whole: true })
    expect(remove([], [project()], (l) => l.auto[0]!)).toEqual({ ...nothing, servers: ['web', 'api'], whole: true })
  })

  it('別的網域還在用的伺服器不能動', () => {
    const both = [own('my-shop'), own('shop-api', { server: 'api' })]
    expect(remove(both, [project()], (l) => l.own[0]!)).toEqual({ ...nothing, sites: ['s-my-shop'], servers: ['web'] })
    expect(remove(both, [project()], (l) => l.own[1]!)).toEqual({ ...nothing, sites: ['s-shop-api'], servers: ['api'] })
    expect(remove([own('a'), own('b')], [project({ servers: [web] })], (l) => l.own[0]!)).toEqual({ ...nothing, sites: ['s-a'] })
    const ruled = [own('my-shop', { rules: [rule('/api', 'api')] }), own('shop-api', { server: 'api' })]
    expect(remove(ruled, [project()], (l) => l.own[1]!)).toEqual({ ...nothing, sites: ['s-shop-api'] }) // my-shop 的 /api 還要用
  })

  it('刪除專案會一起刪掉它的網域，並說明哪些路徑規則會接不到', () => {
    const sites = [own('my-shop'), own('shop-api', { server: 'api' }), site('portal', { rules: [rule('/shop', 'web')] })]
    expect(remove(sites, [project()], (l) => l.groups[0]!.item)).toEqual({ ...nothing, sites: ['s-my-shop', 's-shop-api'], servers: ['web', 'api'], whole: true, broken: ['portal.localhost/shop'] })
  })

  it('每個分支還在跑的都要先停掉，看得出有沒有別的地方開的', () => {
    const up = project({ copies: [started(copy('main', { api: [5000] }), 'web'), started(copy('fix-cart', {}), 'web')] })
    expect(remove([], [up], (l) => l.auto[0]!)).toMatchObject({ running: [{ copy: 'main', servers: ['api', 'web'] }, { copy: 'fix-cart', servers: ['web'] }], others: true })
    expect(remove([own('my-shop'), own('shop-api', { server: 'api' })], [up], (l) => l.own[0]!)).toMatchObject({ running: [{ copy: 'main', servers: ['web'] }, { copy: 'fix-cart', servers: ['web'] }], others: false })
  })

  it('只移除專案裡的一個伺服器，接到它的網域一起刪', () => {
    const state = app([own('my-shop'), own('shop-api', { server: 'api' }), own('shop-api-2', { server: 'api' })], [project()])
    const all = lists(state)
    const r = removalOf(all.groups[0]!.item, all, [api])
    expect([r.sites.map((s) => s.id), r.servers.map((s) => s.path), r.whole]).toEqual([['s-shop-api', 's-shop-api-2'], ['api'], false])
  })
})

it('伺服器的資料夾寫成那台電腦的寫法', () => {
  expect(serverFolder({ folder: 'C:\\work\\shop' }, { path: 'src/web' })).toBe('C:\\work\\shop\\src\\web')
  expect(serverFolder({ folder: '/work/shop' }, { path: 'src/web' })).toBe('/work/shop/src/web')
  expect(serverFolder({ folder: 'C:\\work\\shop' }, { path: '.' })).toBe('C:\\work\\shop')
})
