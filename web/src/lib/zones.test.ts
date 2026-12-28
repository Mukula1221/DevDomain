import { describe, expect, it } from 'vitest'
import { api, app, copy, project, site, started, web } from './fixtures'
import { type Group, groupsOf, rowsOf } from './groups'
import { itemsOf, nameOf } from './items'
import { reasonOf } from './log'
import type { AppState, Failure, Site } from './types'
import { canStart, launches, needsCommand, zonesOf } from './zones'

const own = (name: string, over: Partial<Site> = {}) => site(name, { type: 'project', project: 'x', server: 'web', ...over })
const failure = (over: Partial<Failure> = {}): Failure => ({ job: 'j1', copy: 'main', title: '主資料夾', path: 'web', ran: false, code: 1, lines: [], log: true, ...over })

const rows = (state: AppState) => rowsOf(groupsOf(itemsOf(state), state))

function zones(state: AppState) {
  const { troubles, running, idle } = zonesOf(rows(state))
  const names = (list: Group[]) => list.map((r) => nameOf(r.item)).join()
  return { troubles: troubles.map((t) => [nameOf(t.item), t.failure?.path ?? t.conflict?.port ?? t.item.text].join(' ')).join(), running: names(running), idle: names(idle) }
}

describe('總覽的三區', () => {
  const nas = site('nas', { targets: ['nas:80'] })
  it.each<[string, AppState, ReturnType<typeof zones>]>([
    ['沒有在跑', app([], [project()]), { troubles: '', running: '', idle: 'shop' }],
    ['在跑', app([], [project({ copies: [copy('main', { web: [3000], api: [5000] })] })]), { troubles: '', running: 'shop', idle: '' }],
    ['啟動中也算在跑', app([], [project({ copies: [started(copy('main', {}), 'web', 'starting')] })]), { troubles: '', running: 'shop', idle: '' }],
    ['啟動失敗的只列在要處理的', app([], [project({ failures: [failure()] })]), { troubles: 'shop web', running: '', idle: '' }],
    ['前端在跑、後端失敗，兩區都有', app([], [project({ copies: [copy('main', { web: [3000] })], failures: [failure({ path: 'api' })] })]), { troubles: 'shop api', running: 'shop', idle: '' }],
    ['別的分支失敗，主資料夾還是可以啟動', app([], [project({ failures: [failure({ copy: 'fix-cart' })] })]), { troubles: 'shop web', running: '', idle: 'shop' }],
    ['port 被佔住', app([], [project({ copies: [copy('main', { web: [3001] })], conflicts: [{ port: 3000, by: 'node', pid: 9 }] })]), { troubles: 'shop 3000', running: 'shop', idle: '' }],
    ['連不到別台主機', app([nas], [], { reach: { 'nas:80': 'timeout' } }), { troubles: 'nas 連不到', running: '', idle: '' }],
    ['這台電腦的 server 還沒開', app([site('a')], [], { reach: { 'localhost:5173': 'refused' } }), { troubles: '', running: '', idle: 'a' }],
    ['固定回應算在跑', app([site('hello', { type: 'respond' })]), { troubles: '', running: 'hello', idle: '' }],
    ['暫停中的不管有什麼問題都不提', app([], [project({ off: true, failures: [failure()] })]), { troubles: '', running: '', idle: 'shop' }],
    ['資料夾不見了', app([], [project({ gone: true })]), { troubles: '', running: '', idle: 'shop' }],
    ['只有別的分支在跑也算', app([], [project({ now: 'gone', copies: [copy('fix-cart', { web: [3006] })] })]), { troubles: '', running: 'shop', idle: '' }],
    ['改用別台主機算在跑', app([], [project({ servers: [{ ...web, remote: 'https://test.example.com', away: true }] })]), { troubles: '', running: 'shop', idle: '' }],
  ])('%s', (_, state, want) => expect(zones(state)).toEqual(want))

  it('專案有好幾個網域時，還是只有一列，同一個失敗也只列一次', () => {
    const both = [own('my-shop'), own('shop-api', { server: 'api' })]
    expect(zones(app(both, [project({ failures: [failure({ path: 'api' })], conflicts: [{ port: 5000, by: 'node', pid: 9 }] })])).troubles).toBe('shop api,shop 5000')
    expect(zones(app(both, [project({ copies: [copy('main', { api: [5000] })] })]))).toEqual({ troubles: '', running: 'shop', idle: '' })
  })
})

describe('從總覽啟動', () => {
  const items = (state: AppState) => rows(state).map((r) => r.item)
  const plan = (state: AppState) => launches(items(state).filter((i) => canStart(i)), state.host.state!.projects).map((l) => `${l.project} ${l.copy}`)
  const idle = (id: string, over = {}) => project({ id, name: id, missing: ['web', 'api'], ...over })

  it('不知道怎麼啟動的，要先填指令', () => {
    const blank = { web: '', api: '' }
    const state = app([], [idle('a', { guesses: blank }), idle('b', { guesses: { ...blank, api: 'dotnet run' } }), idle('c', { guesses: blank, servers: [{ ...web, command: 'make dev' }, api] })])
    expect(items(state).map((i) => [i.key, canStart(i), needsCommand(i)])).toEqual([['p-a', false, true], ['p-b', true, false], ['p-c', true, false]])
    expect(needsCommand(items(app([], [idle('off', { off: true, guesses: blank })]))[0]!)).toBe(false)
  })

  it('缺 server 的，和暫停中的，都能啟動', () => {
    const state = app([site('a'), own('paused', { paused: true }), site('hello', { type: 'respond', paused: true })], [idle('x'), idle('y'), idle('up', { missing: [] }), idle('gone', { gone: true }), idle('off', { off: true })])
    expect(items(state).filter((i) => canStart(i)).map((i) => i.key)).toEqual(['p-x', 'p-y', 'p-off', 's-hello'])
    const all = { ...state, config: { ...state.config!, paused: true } }
    expect(items(all).filter((i) => canStart(i, true)).map((i) => i.key)).toEqual([]) // 全部暫停時，要先恢復全部
  })

  it('暫停中的專案，恢復之後還沒開的 server 也要啟動', () => {
    const off = { off: true, missing: [] } // 暫停中的，背景程式不會列出缺哪些
    expect(plan(app([], [idle('a', off), idle('b', { ...off, copies: [copy('main', { web: [3000], api: [5000] })] })]))).toEqual(['a main'])
    expect(plan(app([], [idle('a', { with: ['b'] }), idle('b', off)]))).toEqual(['a main']) // b 先恢復，a 就會順便開起來
    expect(plan(app([site('hello', { type: 'respond', paused: true })]))).toEqual([]) // 只要恢復
  })

  it('每個專案各啟動一次，用的是目前使用的那一份', () => {
    expect(plan(app([], [idle('a'), idle('b', { now: 'fix-cart' })]))).toEqual(['a main', 'b fix-cart'])
    expect(plan(app([own('one', { project: 'b' }), own('two', { project: 'b', server: 'api' })], [idle('b')]))).toEqual(['b main']) // 有兩個網域也只啟動一次
  })

  it('會被一起啟動的專案開起來的，不再啟動一次', () => {
    expect(plan(app([], [idle('a', { with: ['b'] }), idle('b', { with: ['c'] }), idle('c'), idle('d')]))).toEqual(['a main', 'd main'])
    expect(plan(app([], [idle('a', { with: ['b'] }), idle('b', { with: ['a'] })]))).toEqual(['a main']) // 互相設定也不會兩個都不開
  })
})

it.each([
  ['編譯錯誤夾在警告裡', ['A.cs(1,1): warning CS8618: x', 'CSC : error CS1566: 讀取資源時發生錯誤', '建置失敗。'], 'CSC : error CS1566: 讀取資源時發生錯誤'],
  ['.NET 後面帶的專案路徑不用寫', [String.raw`CSC : error CS1566: 找不到 'C:\a\x.lic'. [C:\work\iam\Iam.csproj]`], String.raw`CSC : error CS1566: 找不到 'C:\a\x.lic'.`],
  ['路徑太長、後面被截掉的也一樣', [String.raw`CSC : error CS1566: 找不到 [C:\work\ia…`], 'CSC : error CS1566: 找不到'],
  ['看不出哪一行是錯誤，用最後一行', ['> dev', '找不到 module'], '找不到 module'],
  ['什麼都沒印', [], ''],
])('失敗的原因只挑一行：%s', (_, lines, want) => expect(reasonOf({ lines })).toBe(want))
