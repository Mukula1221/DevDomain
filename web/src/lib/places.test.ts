import { describe, expect, it } from 'vitest'
import { app, project, site } from './fixtures'
import { itemsOf } from './items'
import { itemAt, movedTo, parsePlace, tabPath } from './places'

const { own, auto } = itemsOf(app([site('my-shop', { type: 'project', project: 'x', server: 'web' }), site('nas')], [project(), project({ id: 'y', name: 'blog' })]))
const items = [...own, ...auto]

describe('現在在哪一頁', () => {
  it.each([
    ['/', { page: 'home' }],
    ['/overview', { page: 'overview' }],
    ['/site/a1', { page: 'site', id: 'a1', tab: 'status' }],
    ['/project/x/log', { page: 'project', id: 'x', tab: 'log' }],
    ['/auto/x/settings', { page: 'auto', id: 'x', tab: 'settings' }],
    ['/projects', { page: 'projects' }],
    ['/project/x/nope', { page: 'project', id: 'x', tab: 'status' }],
    ['/project', { page: 'home' }],
    ['/server/9000', { page: 'server', port: 9000 }],
    ['/settings', { page: 'settings', section: 'look' }],
    ['/settings/cert', { page: 'settings', section: 'cert' }],
    ['/whatever', { page: 'home' }],
  ])('%s', (path, place) => expect(parsePlace(path)).toEqual(place))

  it('狀態用最短的網址', () => {
    expect(tabPath(own[0]!, 'status')).toBe('/site/s-my-shop')
    expect(tabPath(own[0]!, 'log')).toBe('/site/s-my-shop/log')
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

describe('舊的網址轉到新的位置', () => {
  it.each([
    ['/cert', '', '/settings/cert'],
    ['/version', '', '/settings/caddy'],
    ['/history', '', '/settings/history'],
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
