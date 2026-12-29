import { expect, it } from 'vitest'
import { app, container, project, site } from './lib/fixtures'
import { groupsOf } from './lib/groups'
import { allOf, itemOfHost, itemsOf, matches } from './lib/items'
import { itemAt, parsePlace, tabPath } from './lib/places'
import { hostsOf, inScope, scopeOf, scopeOptions } from './lib/scope'
import type { AppState, Container, Site } from './lib/types'

const given = (containers: Container[], sites: Site[] = []): AppState => {
  const state = app(sites, [project()])
  return { ...state, host: { ...state.host, state: { ...state.host.state!, containers } } }
}
const boxes = (...args: Parameters<typeof given>) => itemsOf(given(...args)).boxes

it('在跑、停掉、沒有網域的都列，寫得出原因', () => {
  const list = boxes([container('shop-web-1', { domain: 'web.shop.localhost' }), container('blog', { running: false, port: 32768 }), container('shop-c', { domain: '', port: 0, note: '標籤寫錯了' })])
  expect(list.map((i) => [i.path, i.domain, i.url, i.hint, i.tone, i.text])).toEqual([
    ['/container/shop-web-1', 'web.shop.localhost', 'https://web.shop.localhost', ':8080', 'on', '在跑'],
    ['/container/blog', 'blog.localhost', 'https://blog.localhost', ':32768', 'off', '沒有在跑'],
    ['/container/shop-c', 'shop-c', '', '', 'off', '標籤寫錯了'],
  ])
  expect(['shop-web', 'nginx', 'web.shop', 'other'].map((words) => matches(list[0]!, words))).toEqual([true, true, true, false])
})

it('已經有網域接到同一個 port 就不列，同一個網域接到別的地方時要說', () => {
  expect(boxes([container('blog')], [site('my-blog', { targets: ['localhost:8080'] })])).toEqual([])
  const [item] = boxes([container('blog')], [site('blog', { targets: ['localhost:9999'] })])
  expect([item!.tone, item!.wrong, item!.text]).toEqual(['off', true, 'blog.localhost 接到自己新增的網域'])
})

it('全部暫停時，container 的網域也打不開', () => {
  const state = given([container('blog')])
  expect(itemsOf({ ...state, config: { ...state.config!, paused: true } }).boxes[0]!.tone).toBe('paused')
})

it('container 的頁面用名稱找，記錄也能只看它的', () => {
  const state = given([container('shop.web', { domain: 'web.shop.localhost' })])
  const all = itemsOf(state)
  const lists = { ...all, ...groupsOf(all, state) }
  const [item] = all.boxes
  expect(parsePlace('/container/shop.web')).toEqual({ page: 'container', id: 'shop.web', tab: 'status' })
  expect(itemAt(parsePlace('/container/shop.web/requests'), allOf(all), null)).toBe(item)
  expect(itemAt(parsePlace('/container/gone'), allOf(all), item!.key)).toBeUndefined()
  expect([tabPath(item!, 'status'), tabPath(item!, 'requests')]).toEqual(['/container/shop.web', '/container/shop.web/requests'])
  expect(itemOfHost(allOf(all), 'web.shop.localhost')).toBe(item)
  expect(scopeOptions(lists, item!.key).at(-1)).toEqual([item!.key, 'web.shop.localhost'])
  expect(hostsOf(scopeOf(item!.key, lists), allOf(all))).toEqual(['web.shop.localhost'])
  expect(['web.shop.localhost', 'shop.localhost'].map(inScope(scopeOf(item!.key, lists), allOf(all)))).toEqual([true, false])
})
