import { describe, expect, it } from 'vitest'
import { branchesOf } from './branches'
import { api, app, copy, project, site, started, web } from './fixtures'
import { groupsOf } from './groups'
import { itemsOf } from './items'
import type { Address } from './branches'
import type { AppState, Project, Site } from './types'

const one = (over: Partial<Project> = {}) => project({ servers: [web], ...over })
const linked = (name: string, over: Partial<Site> = {}) => site(name, { type: 'project', project: 'x', server: 'web', ...over })
const main = { key: 'main', title: '主資料夾', branch: 'develop' }

const look = (state: AppState) => branchesOf(groupsOf(itemsOf(state), state).groups[0]!, state)
/** 會跟著使用中的分支換的前面加 *，暫停中的後面加 !。 */
const words = (list: Address[]) => list.map((a) => `${a.follows ? '*' : ''}${a.text}${a.paused ? '!' : ''}`).join(' ')
/** 每個分支一行：使用中的有 >，好幾個伺服器時寫出是哪一個的。 */
const outline = (state: AppState) =>
  look(state).branches.map((b) => `${b.used ? '>' : ''}${b.key}: ${b.servers.map((s) => (b.servers.length > 1 ? `${s.title}=` : '') + words(s.addresses)).join(' | ')}`.trim())

describe('哪些網址會打開哪個分支', () => {
  it('平常的網址在使用中的那一個，每個在跑的分支都有固定的', () => {
    const both = one({ now: 'fix-cart', picked: true, copies: [copy('main', { web: [55311] }), started(copy('fix-cart', {}), 'web')] })
    expect(outline(app([], [both]))).toEqual(['main: shop-main.localhost', '>fix-cart: *shop.localhost *localhost:3000 shop-fix-cart.localhost'])
  })

  it('只有一個分支時，不寫固定的', () => {
    expect(outline(app([], [one({ folders: [main], copies: [copy('main', { web: [3000] })] })]))).toEqual(['>main: *shop.localhost *localhost:3000'])
  })

  it('都沒有在跑時，只寫網域，port 還沒有人開', () => {
    expect(outline(app([], [one()]))).toEqual(['>main: *shop.localhost', 'fix-cart:'])
  })

  it('只有 worktree、沒有主資料夾的專案，也看得到網址', () => {
    const folders = ['a', 'b'].map((key) => ({ key, title: key, branch: '' }))
    expect(outline(app([], [one({ folders })]))).toEqual(['>a: *shop.localhost', 'b:'])
    expect(outline(app([], [one({ folders, now: 'b', copies: [copy('b', { web: [3000] })] })]))).toEqual(['a:', '>b: *shop.localhost *localhost:3000 shop-b.localhost'])
  })

  it.each<[string, Partial<Project>, string[]]>([
    ['使用中的剛停掉，先用主資料夾的', { now: 'fix-cart', picked: true, copies: [copy('main', { web: [3000] })] }, ['>main: *shop.localhost *localhost:3000 shop-main.localhost', 'fix-cart:']],
    ['主資料夾也沒開，用任何一個有開的', { copies: [copy('fix-cart', { web: [3006] })] }, ['main:', '>fix-cart: *shop.localhost *localhost:3006 shop-fix-cart.localhost']],
    ['選的還在啟動，網址先打開在跑的', { now: 'fix-cart', picked: true, copies: [copy('main', { web: [3000] }), started(copy('fix-cart', {}), 'web', 'starting')] }, ['main: *shop.localhost *localhost:3000 shop-main.localhost', '>fix-cart: shop-fix-cart.localhost']],
  ])('%s', (_, over, want) => expect(outline(app([], [one(over)]))).toEqual(want))

  it('分支沒開的伺服器，網址打開主資料夾的', () => {
    const state = app([], [project({ now: 'fix-cart', picked: true, copies: [copy('main', { web: [3001], api: [5000] }), copy('fix-cart', { web: [3000] })] })])
    expect(outline(state)).toEqual([
      'main: web=shop-main.localhost | api=*api.shop.localhost *localhost:5000 api.shop-main.localhost',
      '>fix-cart: web=*shop.localhost *localhost:3000 shop-fix-cart.localhost | api=',
    ])
  })

  it('沒有開在平常的 port 時，選過的才接得過來', () => {
    const at = (over: Partial<Project>) => outline(app([], [one({ folders: [main], copies: [copy('main', { web: [3006] })], ...over })]))
    expect(at({})).toEqual(['>main: *shop.localhost *localhost:3006'])
    expect(at({ picked: true })).toEqual(['>main: *shop.localhost *localhost:3000'])
  })

  it('平常的 port 被另一個分支佔住時，寫在佔住的那一個', () => {
    const state = app([], [one({ now: 'fix-cart', picked: true, copies: [copy('main', { web: [3000] }), copy('fix-cart', { web: [3006] })], conflicts: [{ port: 3000, by: '主資料夾', pid: 9 }] })])
    expect(outline(state)).toEqual(['main: localhost:3000 shop-main.localhost', '>fix-cart: *shop.localhost *localhost:3006 shop-fix-cart.localhost'])
  })

  it('自己取的網域也列出來，自動的網域被別的用走就不列', () => {
    const up = one({ folders: [main], copies: [copy('main', { web: [3000] })] })
    const own = linked('my-shop', { domains: ['my-shop.localhost', 'store.localhost'] })
    expect(outline(app([own], [up]))).toEqual(['>main: *my-shop.localhost *store.localhost *shop.localhost *localhost:3000'])
    expect(outline(app([own, site('shop')], [up]))).toEqual(['>main: *my-shop.localhost *store.localhost *localhost:3000'])
    expect(outline(app([linked('shop')], [up]))).toEqual(['>main: *shop.localhost *localhost:3000'])
  })

  it('暫停的網域看得出來', () => {
    const up = one({ folders: [main], copies: [copy('main', { web: [3000] })] })
    expect(outline(app([linked('my-shop', { paused: true })], [up]))).toEqual(['>main: *my-shop.localhost! *shop.localhost *localhost:3000'])
    expect(outline(app([], [{ ...up, off: true, picked: true, copies: [copy('main', { web: [3006] })] }]))).toEqual(['>main: *shop.localhost! *localhost:3006'])
  })

  it('改用別台主機的伺服器，網址打開的是那一台，不是任何一個分支', () => {
    const away = { ...web, remote: 'https://test.example.com', away: true }
    const state = app([], [project({ servers: [away, api], copies: [copy('main', { api: [5000] })] })])
    expect(look(state).remotes.map((r) => [r.host, r.title, words(r.addresses)])).toEqual([['test.example.com', 'web', '*shop.localhost *localhost:3000']])
    expect(outline(state)).toEqual(['>main: *api.shop.localhost *localhost:5000 api.shop-main.localhost', 'fix-cart:'])
    expect(look(app([], [one({ servers: [away] })])).remotes[0]!.title).toBe('') // 只有一個伺服器，不用寫是哪一個
  })

  it('不是用預設的 port，或網域關掉 https 時，網址照樣打得開', () => {
    const state = app([linked('my-shop', {}, ), linked('plain', { options: { ...site('a').options, https: 'off' } })], [one({ folders: [main] })], { app: { httpPort: 8080, httpsPort: 8443 } })
    expect(look(state).branches[0]!.servers[0]!.addresses.map((a) => a.url)).toEqual(['https://my-shop.localhost:8443', 'http://plain.localhost:8080', 'https://shop.localhost:8443'])
  })
})

describe('每個分支現在怎樣', () => {
  const failure = { job: 'j', copy: 'fix-cart', title: 'fix-cart', path: 'web', ran: false, code: 1, lines: [], log: true, fix: '' as const }
  const states = (over: Partial<Project>) => look(app([], [project(over)])).branches.map((b) => `${b.key} ${b.tone} ${b.text}`)

  it('各看各的，不會用到別的分支的狀態', () => {
    expect(states({ copies: [copy('main', { web: [3000], api: [5000] })], failures: [failure] })).toEqual(['main on 執行中', 'fix-cart bad web 啟動失敗'])
    expect(states({ copies: [started(copy('fix-cart', {}), 'web', 'starting')] })).toEqual(['main off 未執行', 'fix-cart moving web 啟動中'])
    expect(states({ copies: [started(copy('main', { api: [5000] }), 'web', 'stopping')] })[0]).toBe('main moving web 停止中')
  })

  it('剛開起來、還不在資料夾清單上的分支也看得到', () => {
    expect(states({ folders: [main], copies: [copy('new', { web: [3000] })] }).map((s) => s.split(' ')[0])).toEqual(['main', 'new'])
  })
})
