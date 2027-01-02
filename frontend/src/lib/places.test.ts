import { describe, expect, it } from 'vitest'
import { app, project, site } from './fixtures'
import { itemsOf } from './items'
import { itemAt, movedTo, parsePlace, type Tab, tabPath } from './places'

const { own, auto } = itemsOf(app([site('my-shop', { type: 'project', project: 'x', server: 'web' }), site('nas')], [project(), project({ id: 'y', name: 'blog' })]))
const items = [...own, ...auto]

describe('現在在哪一頁', () => {
  it.each([
    ['/', { page: 'home' }],
    ['/overview', { page: 'overview' }],
    ['/site/a1', { page: 'site', id: 'a1', tab: 'settings' }],
    ['/site/a1/requests', { page: 'site', id: 'a1', tab: 'requests' }],
    ['/site/a1/log', { page: 'site', id: 'a1', tab: 'settings' }],
    ['/site/a1/try', { page: 'site', id: 'a1', tab: 'try' }],
    ['/project/x/try', { page: 'project', id: 'x', tab: 'status' }],
    ['/help', { page: 'help', topic: 'check' }],
    ['/help/uses', { page: 'help', topic: 'uses' }],
    ['/project/x/log', { page: 'project', id: 'x', tab: 'log' }],
    ['/auto/x/settings', { page: 'auto', id: 'x', tab: 'settings' }],
    ['/projects', { page: 'home' }],
    ['/project/x/nope', { page: 'project', id: 'x', tab: 'status' }],
    ['/project', { page: 'home' }],
    ['/server/9000', { page: 'server', port: 9000 }],
    ['/logs', { page: 'logs', view: null }],
    ['/logs/stats', { page: 'logs', view: 'stats' }],
    ['/logs/nope', { page: 'logs', view: null }],
    ['/settings', { page: 'settings', section: 'look' }],
    ['/settings/cert', { page: 'settings', section: 'cert' }],
    ['/settings/start', { page: 'settings', section: 'start' }],
    ['/containers', { page: 'containers', id: '' }],
    ['/containers/abc', { page: 'containers', id: 'abc' }],
    ['/ports', { page: 'ports', id: '', tab: 'status' }],
    ['/ports/new', { page: 'ports', id: 'new', tab: 'status' }],
    ['/ports/a1', { page: 'ports', id: 'a1', tab: 'status' }],
    ['/ports/a1/settings', { page: 'ports', id: 'a1', tab: 'settings' }],
    ['/mail', { page: 'mail', id: '' }],
    ['/mail/12', { page: 'mail', id: '12' }],
    ['/mail/settings', { page: 'mail', id: 'settings' }],
    ['/whatever', { page: 'home' }],
  ])('%s', (path, place) => expect(parsePlace(path)).toEqual(place))

  it('打開就看到的分頁用最短的網址', () => {
    expect(['settings', 'requests'].map((t) => tabPath(own[0]!, t as Tab))).toEqual(['/site/s-my-shop', '/site/s-my-shop/requests'])
    expect(['status', 'settings'].map((t) => tabPath({ path: '/project/x' }, t as Tab))).toEqual(['/project/x', '/project/x/settings'])
  })
})

describe('打開的是哪一列', () => {
  const find = (path: string, before: string | null = null) => itemAt(parsePlace(path), items, before)?.path

  it('自動的網域存起來之後，舊的網址找得到新的', () => {
    expect(find('/site/s-nas')).toBe('/site/s-nas')
    expect(find('/auto/x')).toBe('/site/s-my-shop')
    expect(find('/project/x')).toBeUndefined() // 整個專案有自己的一頁
  })

  it('自動的網域代表整個專案，不是只接到其中一個伺服器的那個網域', () => {
    const { own, auto } = itemsOf(app([site('shop-api', { type: 'project', project: 'x', server: 'api' })], [project()]))
    expect(itemAt(parsePlace('/auto/x'), [...own, ...auto], null)?.path).toBe('/auto/x')
  })

  it('別的地方把存過的網域刪掉時，還是停在同一個專案的', () => {
    expect(find('/site/gone', 'y')).toBe('/auto/y')
    expect(find('/site/gone', 'gone')).toBeUndefined()
    expect(find('/logs', 'y')).toBeUndefined()
  })
})

it('群組有自己的一頁', () => {
  expect([parsePlace('/group/g'), parsePlace('/group/g/settings'), parsePlace('/group')]).toEqual([{ page: 'group', id: 'g', tab: 'status' }, { page: 'group', id: 'g', tab: 'settings' }, { page: 'home' }])
})

describe('舊的網址轉到新的位置', () => {
  it.each([
    ['/cert', '', '/settings/cert'],
    ['/version', '', '/settings/version'],
    ['/settings/caddy', '', '/settings/version'],
    ['/history', '', '/settings/backup'],
    ['/settings/history', '', '/settings/backup'],
    ['/logs', '', null],
    ['/logs', '?site=s-nas', '/site/s-nas/requests'],
    ['/logs', '?site=p:y', '/project/y/requests'],
    ['/logs', '?view=server&project=y&server=api&copy=main', '/project/y/log?server=api&copy=main'],
    ['/logs', '?site=nope', '/logs'],
    ['/', '?domain=nas.localhost', '/site/s-nas'],
    ['/', '?domain=api.blog.localhost', '/auto/y'],
    ['/', '?domain=blog-fix-cart.localhost', '/auto/y'],
    ['/', '?domain=nope.localhost', '/'],
    ['/', '', null],
    ['/project/y', '', null],
    ['/server/5173', '', '/site/s-nas'],
    ['/server/9000', '', null],
  ])('%s%s', (path, search, to) => expect(movedTo(path, search, items)).toBe(to))
})
