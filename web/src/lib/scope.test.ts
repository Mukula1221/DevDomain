import { describe, expect, it } from 'vitest'
import { app, project, site } from './fixtures'
import { groupsOf } from './groups'
import { itemsOf } from './items'
import { hostsOf, inScope, ownsEvent, scopeOf, scopeOptions } from './scope'

const state = app([site('nas'), site('shop-api', { type: 'project', project: 'x', server: 'api', domains: ['shop-api.localhost', '*.api.test'] })], [project(), project({ id: 'y', name: 'blog' })])
const all = itemsOf(state)
const lists = { ...all, ...groupsOf(all, state) }
const items = [...all.own, ...all.auto]

describe('只看哪些網域', () => {
  it('網址寫的是一列的編號、整個專案，或單獨一個網域', () => {
    expect(scopeOf('', lists)).toBeUndefined()
    expect(scopeOf('gone', lists)).toBeUndefined() // 剛刪掉，看全部
    expect(scopeOf('api.shop.localhost', lists)).toEqual({ host: 'api.shop.localhost' })
    const keys = (of: string) => (scopeOf(of, lists) as { items: { key: string }[] }).items.map((i) => i.key)
    expect(keys('s-nas')).toEqual(['s-nas'])
    expect(keys('p-x')).toEqual(['x', 's-shop-api'])
  })

  it('選單有每個網域，專案有好幾個網域時多一個全部的', () => {
    expect(scopeOptions(lists, '').map(([value]) => value)).toEqual(['', 's-nas', 'p-x', 'x', 's-shop-api', 'y'])
    expect(scopeOptions(lists, 'api.shop.localhost').at(-1)).toEqual(['api.shop.localhost', '只有 api.shop.localhost'])
    expect(scopeOptions(lists, 'p-y')).toContainEqual(['p-y', '專案 blog']) // 選著的一定要看得到
  })

  it('給後端的網域，分支的也算。別的網域管的不算', () => {
    const hosts = hostsOf(scopeOf('x', lists), items)
    expect(hosts).toContain('shop.localhost')
    expect(hosts).toContain('shop-fix-cart.localhost')
    expect(hosts).toContain('api.shop-main.localhost')
    expect(hosts).not.toContain('shop-api.localhost')
    expect(hostsOf(scopeOf('s-shop-api', lists), items)).toEqual(['shop-api.localhost', '*.api.test'])
    expect(hostsOf({ host: 'a.test' }, items)).toEqual(['a.test'])
    expect(hostsOf(undefined, items)).toEqual([])
  })

  it('事件看是哪個專案或網域的', () => {
    const [ofShop, ofApi, ofNas, ofPlace] = [{ project: 'x' }, { site: 's-shop-api' }, { site: 's-nas' }, {}]
    const mine = (of: string) => [ofShop, ofApi, ofNas, ofPlace].map(ownsEvent(scopeOf(of, lists), items))
    expect(mine('')).toEqual([true, true, true, true])
    expect(mine('p-x')).toEqual([true, true, false, false])
    expect(mine('x')).toEqual([true, false, false, false])
    expect(mine('s-shop-api')).toEqual([false, true, false, false]) // 整個專案的事不是它的
    expect(mine('nas.localhost')).toEqual([false, false, true, false])
  })

  it('畫面上的篩選跟後端的一樣', () => {
    const inShop = inScope(scopeOf('p-x', lists), items)
    expect(['shop.localhost', 'api.shop.localhost', 'shop-api.localhost', 'nas.localhost', 'blog.localhost'].map(inShop)).toEqual([true, true, true, false, false])
    expect(inScope(undefined, items)('whatever.test')).toBe(true)
    expect(inScope({ host: 'shop.localhost' }, items)('api.shop.localhost')).toBe(false)
  })
})
