import { describe, expect, it } from 'vitest'
import { api, app, copy, project, projectGroup, site, started, web } from './fixtures'
import { groupsOf } from './groups'
import { itemsOf, nameOf } from './items'
import { reasonOf } from './log'
import type { AppState, Failure, ProjectGroup, Site } from './types'
import { countRunning, launches, type Line, needsCommand, zonesOf } from './zones'

const own = (name: string, over: Partial<Site> = {}) => site(name, { type: 'project', project: 'x', server: 'web', ...over })
const failure = (over: Partial<Failure> = {}): Failure => ({ job: 'j1', copy: 'main', title: '主資料夾', path: 'web', ran: false, code: 1, lines: [], log: true, fix: '', ...over })
const away = { ...web, remote: 'https://test.example.com', away: true }
const pause = (state: AppState): AppState => ({ ...state, config: { ...state.config!, paused: true } })

const lists = (state: AppState) => ({ ...itemsOf(state), ...groupsOf(itemsOf(state), state) })

/** 每一區有哪些。已經開著的前面有圓點，右邊是「打開」和「停止」或「暫停」。其他的是勾選框和播放鍵。 */
function zones(state: AppState) {
  const { troubles, projects, sites } = zonesOf(lists(state))
  const names = (list: Line[]) => list.map(({ item, up }) => (up ? '●' : '') + nameOf(item)).join()
  return [troubles.map((t) => `${nameOf(t.item)} ${t.failure?.path ?? t.conflict!.port}`).join(), names(projects), names(sites)]
}

describe('總覽分成專案和網域', () => {
  it.each<[string, AppState, [troubles: string, projects: string, sites: string]]>([
    ['未執行', app([], [project()]), ['', 'shop', '']],
    ['執行中', app([], [project({ copies: [copy('main', { web: [3000], api: [5000] })] })]), ['', '●shop', '']],
    ['啟動中也算在跑', app([], [project({ copies: [started(copy('main', {}), 'web', 'starting')] })]), ['', '●shop', '']],
    ['啟動失敗的，專案那一區也要有', app([], [project({ failures: [failure()] })]), ['shop web', 'shop', '']],
    ['前端在跑、後端失敗', app([], [project({ copies: [copy('main', { web: [3000] })], failures: [failure({ path: 'api' })] })]), ['shop api', '●shop', '']],
    ['別的分支失敗', app([], [project({ failures: [failure({ copy: 'fix-cart' })] })]), ['shop web', 'shop', '']],
    ['port 被佔住', app([], [project({ copies: [copy('main', { web: [3001] })], conflicts: [{ port: 3000, by: 'node', pid: 9 }] })]), ['shop 3000', '●shop', '']],
    ['暫停中的不管有什麼問題都不提', app([], [project({ off: true, failures: [failure()] })]), ['', 'shop', '']],
    ['資料夾不見了', app([], [project({ gone: true })]), ['', 'shop', '']],
    ['只有別的分支在跑也算', app([], [project({ now: 'gone', copies: [copy('fix-cart', { web: [3006] })] })]), ['', '●shop', '']],
    ['改用其他主機算在跑', app([], [project({ servers: [away] })]), ['', '●shop', '']],
    ['網域沒有暫停就算開著，無法連線到目標也一樣', app([site('a'), site('nas', { targets: ['nas:80'] })], [], { reach: { 'localhost:5173': 'refused', 'nas:80': 'timeout' } }), ['', '', '●a,●nas']],
    ['固定回應', app([site('hello', { type: 'respond' })]), ['', '', '●hello']],
    ['已經開著的排前面，其他照原本的順序', app([site('b', { paused: true }), site('a')], [project({ id: 'y', name: 'blog' }), project({ id: 'z', name: 'docs' }), project({ copies: [copy('main', { web: [3000] })] })]), ['', '●shop,blog,docs', '●a,b']],
    ['全部暫停', pause(app([site('a')], [project({ copies: [copy('main', { web: [3000] })] })])), ['', 'shop', 'a']],
    ['背景程式沒開時看不到專案，網域都還在', app([own('my-shop')], [], { host: { enabled: true, online: false, state: null } }), ['', '', '●my-shop']],
  ])('%s', (_, state, want) => expect(zones(state)).toEqual(want))

  it('專案有好幾個網域時，還是只有一列，同一個失敗也只列一次', () => {
    const both = [own('my-shop'), own('shop-api', { server: 'api' })]
    expect(zones(app(both, [project({ failures: [failure({ path: 'api' })], conflicts: [{ port: 5000, by: 'node', pid: 9 }] })]))).toEqual(['shop api,shop 5000', 'shop', ''])
    expect(zones(app(both, [project({ copies: [copy('main', { api: [5000] })] })]))).toEqual(['', '●shop', ''])
  })

  it('左下角算的是真的在跑的，連不到目標的不算', () => {
    const state = app([site('a'), site('hello', { type: 'respond' }), site('off', { type: 'respond', paused: true })], [project({ copies: [copy('main', { web: [3000] })] }), project({ id: 'y', name: 'blog' })], { reach: { 'localhost:5173': 'refused' } })
    expect(countRunning(lists(state))).toBe(2)
  })
})

describe('從總覽啟動', () => {
  const items = (state: AppState) => { const { projects, sites } = zonesOf(lists(state)); return [...projects, ...sites].filter((r) => !r.up).map((r) => r.item) }
  const plan = (state: AppState, groups: ProjectGroup[] = []) => launches(items(state), groups).map((l) => `${l.project} ${l.copy}`)
  const grouped = (...ids: string[]) => [projectGroup('', Object.fromEntries(ids.map((id) => [id, { web: 1, api: 1 }])))]
  const idle = (id: string, over = {}) => project({ id, name: id, missing: ['web', 'api'], ...over })

  it('不知道怎麼啟動的，寫出來要先填指令', () => {
    const blank = { web: '', api: '' }
    const state = app([], [idle('a', { guesses: blank }), idle('b', { guesses: { ...blank, api: 'dotnet run' } }), idle('c', { guesses: blank, servers: [{ ...web, command: 'make dev' }, api] })])
    expect(items(state).map((i) => [i.key, needsCommand(i)])).toEqual([['p-a', true], ['p-b', false], ['p-c', false]])
    expect(needsCommand(items(app([], [idle('off', { off: true, guesses: blank })]))[0]!)).toBe(false)
  })

  it('不能啟動的也照樣送出去，由背景程式說明原因', () => {
    const gone = { gone: true, missing: [], folders: [] } // 資料夾不見了，不會列出缺哪些
    const apart = { missing: [], servers: [{ ...web, skip: true }] } // 每個都設成不要一起啟動
    expect(plan(app([], [idle('a', { guesses: { web: '', api: '' } }), idle('b', gone), idle('c', apart)]))).toEqual(['a main', 'b main', 'c main'])
  })

  it('暫停中的專案，恢復之後還沒開的 server 也要啟動', () => {
    const off = { off: true, missing: [] } // 暫停中的，背景程式不會列出缺哪些
    expect(plan(app([], [idle('a', off), idle('b', { ...off, copies: [copy('main', { web: [3000], api: [5000] })] }), idle('c', { ...off, servers: [away] })]))).toEqual(['a main']) // b 都在跑了，c 用別台主機，只要恢復
    expect(plan(app([], [idle('a', { group: 'g' }), idle('b', off)]), grouped('a', 'b'))).toEqual(['a main']) // b 先恢復，a 就會順便開起來
    expect(plan(app([site('hello', { type: 'respond', paused: true })]))).toEqual([]) // 只要恢復
  })

  it('每個專案各啟動一次，用的是目前使用的那一份', () => {
    expect(plan(app([], [idle('a'), idle('b', { now: 'fix-cart' })]))).toEqual(['a main', 'b fix-cart'])
    expect(plan(app([own('one', { project: 'b' }), own('two', { project: 'b', server: 'api' })], [idle('b')]))).toEqual(['b main']) // 有兩個網域也只啟動一次
  })

  it('會被一起啟動的專案開起來的，不再啟動一次', () => {
    expect(plan(app([], [idle('a', { group: 'g' }), idle('b'), idle('c'), idle('d')]), grouped('a', 'b', 'c'))).toEqual(['a main', 'd main'])
    expect(plan(app([], [idle('a', { group: 'g' }), idle('b', { group: 'g' })]), grouped('a', 'b'))).toEqual(['a main']) // 選了同一個群組也不會兩個都不開
    expect(plan(app([], [idle('a'), idle('b')]), grouped('a', 'b'))).toEqual(['a main', 'b main']) // 在群組裡，但是沒有選一起啟動
  })
})

it.each([
  ['編譯錯誤夾在警告裡', ['A.cs(1,1): warning CS8618: x', 'CSC : error CS1566: 讀取資源時發生錯誤', '建置失敗。'], 'CSC : error CS1566: 讀取資源時發生錯誤'],
  ['.NET 後面帶的專案路徑不用寫', [String.raw`CSC : error CS1566: 找不到 'C:\a\x.lic'. [C:\work\iam\Iam.csproj]`], String.raw`CSC : error CS1566: 找不到 'C:\a\x.lic'.`],
  ['路徑太長、後面被截掉的也一樣', [String.raw`CSC : error CS1566: 找不到 [C:\work\ia…`], 'CSC : error CS1566: 找不到'],
  ['看不出哪一行是錯誤，用最後一行', ['> dev', '找不到 module'], '找不到 module'],
  ['什麼都沒印', [], ''],
])('失敗的原因只挑一行：%s', (_, lines, want) => expect(reasonOf({ lines })).toBe(want))
