import { isValidElement, type ReactElement, type ReactNode } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { expect, it, vi } from 'vitest'
import { App } from './app'
import { Banners } from './banners'
import { app, copy, options, project, settings, site, started } from './lib/fixtures'
import { itemsOf } from './lib/items'
import type { AppState, Site } from './lib/types'
import { Backup } from './pages/backup'
import { NewPage, StrayPage } from './pages/new'
import { OverviewPage } from './pages/overview'
import { Sidebar } from './sidebar'
import { Detail } from './site/detail'
import { SiteForm } from './site/site-form'
import type { useApp } from './state'

type Shared = ReturnType<typeof useApp>

// 這些畫面一載入就會用到瀏覽器，要在載入之前準備好
const fake = vi.hoisted(() => {
  vi.stubGlobal('window', Object.assign(new EventTarget(), { matchMedia: () => ({ matches: true }) }))
  vi.stubGlobal('location', { pathname: '/', search: '' })
  vi.stubGlobal('history', { state: null, replaceState: () => {} })
  return { path: '/', search: '', shared: null as unknown, view: {} as Record<string, string> }
})
vi.mock('./state', () => ({ useApp: () => fake.shared }))
vi.mock('./preferences', () => ({ useRemembered: (name: string, fallback: string) => [fake.view[name] ?? fallback, (value: string) => void (fake.view[name] = value)] }))
// 沒有瀏覽器時，React 不能訂閱連線記錄和網址的變化，直接給
vi.mock('./hooks', async (load) => ({ ...(await load<typeof import('./hooks')>()), useLive: () => [], useTrips: () => ({}) }))
vi.mock('./router', async (load) => ({ ...(await load<typeof import('./router')>()), usePath: () => fake.path, useSearch: () => fake.search }))

/** 後端說現在是這樣。回傳通知過使用者哪幾種訊息。 */
function given(sites: Parameters<typeof app>[0], over: Partial<AppState> = {}, projects: Parameters<typeof app>[1] = []): string[] {
  const told: string[] = []
  const state = app(sites, projects, {
    service: { state: 'running', message: '', notice: '', done: 0, total: 0 }, caddy: { current: 'v2.11.9', newer: false }, update: null, error: null, defaults: { site: site(''), settings }, ...over,
  })
  fake.shared = {
    ...itemsOf(state), state, offline: false, trusted: true, toasts: [], isBusy: () => false, notify: (_, tone = 'ok') => told.push(tone),
    refresh: async () => {}, run: async () => true, dismiss: () => {}, watch: () => {},
  } satisfies Shared
  return told
}

/** 把畫面攤開成一個個按鈕和輸入框。沒有真的瀏覽器，但是按下去會執行的就是真的那個函式。 */
function open(screen: ReactElement) {
  const parts: ReactElement<any>[] = []
  let text = ''
  const walk = (node: ReactNode): void => {
    if (typeof node === 'string') text += node
    else if (Array.isArray(node)) node.forEach(walk)
    else if (isValidElement(node)) {
      const part = node as ReactElement<any>
      if (typeof part.type === 'function') return walk((part.type as (props: unknown) => ReactNode)(part.props))
      parts.push(part)
      walk(part.props.children)
    }
  }
  const Screen = () => (walk(screen), null)
  renderToStaticMarkup(<Screen />)
  const find = (name: string, value: string) => parts.find((p) => p.props[name] === value)!.props
  const count = (name: string, value: string) => parts.filter((p) => p.props[name] === value).length
  return { find, count, text }
}

it.each([
  ['Enter', '打開第一個'],
  ['ArrowDown', '移到第一個'],
])('搜尋時按 %s 會%s，但是輸入法正在選字時不會', (key, what) => {
  given([site('shop')])
  const { find } = open(<Sidebar currentPath="/" page="home" problems={0} />)
  const did: string[] = []
  const first = { click: () => did.push('打開第一個'), focus: () => did.push('移到第一個') }
  const box = {}
  find('className', 'side').ref.current = { querySelector: () => first, querySelectorAll: () => [first] }
  find('type', 'search').ref.current = box
  vi.stubGlobal('document', { activeElement: box })
  const press = (isComposing: boolean) => find('type', 'search').onKeyDown({ key, nativeEvent: { isComposing }, preventDefault: () => {} })

  press(true)
  expect(did).toEqual([])
  press(false)
  expect(did).toEqual([what])
})

it('背景程式停掉時，正在看的專案不會說成已經刪除', () => {
  fake.path = '/project/x'
  const saysDeleted = (host: AppState['host']) => {
    given([], { host })
    return open(<App />).text.includes('刪除')
  }
  const { host } = app([])
  expect(saysDeleted({ enabled: true, online: false, state: null })).toBe(false)
  expect(saysDeleted(host)).toBe(true) // 背景程式在跑，清單上沒有，才是真的刪了
})

it.each([
  ['有一筆沒有 domains，說檔案不對', '{"schema":1,"sites":[{}]}', ['bad']],
  ['有一筆是空的，說檔案不對', '{"schema":1,"sites":[null]}', ['bad']],
  ['沒有 sites，說檔案不對', '{"schema":1}', ['bad']],
  ['不是 JSON，說檔案不對', 'hello', ['bad']],
  ['是匯出的設定，不會說不對', '{"schema":1,"sites":[{"domains":["shop.localhost"]}]}', []],
])('匯入的檔案%s', async (_, text, want) => {
  const told = given([])
  const { find } = open(<Backup config={app([]).config!} />)
  await find('type', 'file').onChange({ target: { files: [new File([text], 'devdomain.json')], value: '' } })
  expect(told).toEqual(want)
})

it('進階設定有改過，才有換回預設值的按鈕', () => {
  given([])
  const hasButton = (changed: Partial<typeof options>) => open(<SiteForm site={site('shop', {}, changed)} />).text.includes('換回預設值')
  expect(hasButton({})).toBe(false)
  expect(hasButton({ dialTimeout: '9s' })).toBe(true)
})

it('全部暫停時，看得出來，也有地方恢復', () => {
  const look = (paused: boolean) => {
    given([site('shop')], { config: { ...app([site('shop')]).config!, paused } })
    const { find } = open(<Detail item={(fake.shared as Shared).own[0]!} tab="settings" />)
    const { 'aria-checked': on, disabled } = find('role', 'switch')
    return { resume: open(<Banners cert={false} />).text.includes('恢復全部網域'), on, disabled: Boolean(disabled) }
  }
  expect(look(true)).toEqual({ resume: true, on: false, disabled: true })
  expect(look(false)).toEqual({ resume: false, on: true, disabled: false })
})

it('打開先看到總覽，一個網域都沒有時教使用者怎麼開始', () => {
  const home = (path: string, sites: Site[]) => {
    fake.path = path
    given(sites)
    return open(<App />).text
  }
  for (const path of ['/', '/overview']) {
    expect(home(path, [site('shop')])).toContain('沒開的')
    expect(home(path, [])).toContain('開始使用')
  }
})

const idle = (id: string, over = {}) => project({ id, name: id, missing: ['web'], ...over })

it('總覽的三區各有該有的按鈕', () => {
  const failed = { job: 'j', copy: 'main', title: '主資料夾', path: 'web', ran: false, code: 1, lines: ['A.cs: warning CS1', 'CSC : error CS2'], log: true }
  fake.view = {}
  given([site('iam'), site('hello', { paused: true }), site('ok', { type: 'respond' })], {}, [idle('bad', { failures: [failed] }), idle('up', { missing: [], copies: [started(copy('main', {}), 'web')] }), idle('off')])
  const { text, count } = open(<OverviewPage />)
  for (const word of ['停掉全部 server', '暫停全部網域', '要處理的', '沒有啟動成功', 'error CS2', '在跑的', '沒開的', '設定啟動方式', '暫停中']) expect(text).toContain(word)
  expect(text).not.toContain('warning CS1')
  const labels = ['停止 up', '設定 up', 'up 的更多操作', '暫停 ok', '設定 ok', '啟動 off', '啟動 hello', 'iam 的更多操作']
  expect(labels.filter((name) => count('aria-label', name) !== 1)).toEqual([])
  expect([count('type', 'checkbox'), count('role', 'switch')]).toEqual([2, 0]) // 能啟動的都是播放鍵，不用開關
})

it('全部暫停時，總覽只能先恢復全部，不能一個一個啟動', () => {
  fake.view = {}
  const sites = [site('shop'), site('hello', { type: 'respond' })]
  given(sites, { config: { ...app(sites).config!, paused: true } }, [idle('a')])
  const { text, count } = open(<OverviewPage />)
  expect(text).toContain('恢復全部網域')
  expect([count('type', 'checkbox'), count('aria-label', '啟動 a')]).toEqual([0, 0])
})

it('不知道怎麼啟動的沒有勾選框，直接帶去填啟動指令', () => {
  fake.view = {}
  given([], {}, [idle('x', { guesses: { web: '', api: '' } })])
  const { count } = open(<OverviewPage />)
  expect([count('type', 'checkbox'), count('href', '/project/x/settings?edit=command')]).toEqual([0, 1])
})

it('勾選的會記住，按一次就全部啟動', async () => {
  fake.view = {}
  given([], {}, [idle('a'), idle('b'), idle('c')])
  const sent: string[] = []
  const shared = fake.shared as Shared
  shared.run = async (_, work) => (await work(), true)
  vi.stubGlobal('fetch', async (_: string, { body }: { body: string }) => (sent.push(JSON.parse(body).project), new Response('{"started":[],"skipped":[]}')))
  const tick = (name: string, checked: boolean) => open(<OverviewPage />).find('aria-label', `勾選 ${name}`).onChange({ target: { checked } })
  expect(open(<OverviewPage />).text).not.toContain('啟動勾選的 ')

  for (const name of ['c', 'a', 'b']) tick(name, true)
  tick('b', false)
  expect(fake.view.start).toBe('a,c')
  const page = open(<OverviewPage />)
  expect(page.text).toContain('啟動勾選的 2 個')
  await page.find('className', 'btn btn-fill btn-small').onClick()
  expect(sent).toEqual(['a', 'c'])
})

it('暫停中的也能按播放鍵：先恢復網域，再啟動還沒開的 server', async () => {
  fake.view = {}
  const hello = site('hello', { type: 'respond', paused: true })
  given([hello, site('mine', { type: 'project', project: 'x', server: 'web', paused: true })], {}, [project({ id: 'x', off: true })])
  const sent: string[] = []
  ;(fake.shared as Shared).run = async (_, work) => (await work(), true)
  vi.stubGlobal('fetch', async (url: string, { method }: { method: string }) => (sent.push(`${method} ${url.replace('/api/', '')}`), new Response('{"started":[],"skipped":[]}')))
  const { find } = open(<OverviewPage />)
  await find('aria-label', '啟動 hello').onClick()
  expect(sent.splice(0)).toEqual(['POST sites/s-hello/start'])
  await find('aria-label', '啟動 mine').onClick()
  expect(sent).toEqual(['POST sites/s-mine/start', 'PUT host/project', 'POST host/start'])
})

it('從「填啟動指令」過來時，看得到要填的那一格，存成自己新增的也一樣', () => {
  const saved = site('shop', { type: 'project', project: 'x', server: 'web' })
  const command = (sites: Parameters<typeof given>[0], search: string) => {
    fake.search = search
    given(sites, {}, [project({ guesses: { web: 'npm run dev', api: '' } })])
    const { own, auto } = fake.shared as Shared
    return open(<Detail item={[...own, ...auto][0]!} tab="settings" />).count('data-edit', 'command')
  }
  expect(command([], '?edit=command')).toBe(1) // 前端猜得出來，只有後端要填
  expect(command([saved], '?edit=command')).toBe(1)
  expect(command([saved], '')).toBe(0) // 平常打開的是網域的設定
})

it.each([
  ['Windows NT 10.0', '.\\devdomain up'],
  ['X11; Linux x86_64', './devdomain.sh up'],
])('%s 看到的指令照著打就能用', (userAgent, command) => {
  vi.stubGlobal('navigator', { userAgent })
  given([], { host: { enabled: true, online: false, state: null } })
  expect(open(<Banners cert={false} />).text).toContain(command)
})

const loose = (hidden: boolean) => ({ host: { ...app([]).host, state: { ...app([]).host.state!, unknown: [{ pid: 9, port: 5816, command: 'dotnet App.dll', hidden }] } } })

it('按 + 先問資料夾和啟動指令，也可以改成新增網域', () => {
  const page = (search: string, over: Partial<AppState> = {}) => {
    fake.search = search
    given([], over)
    return open(<NewPage />).text
  }
  expect(page('')).toContain('啟動指令')
  expect(page('?kind=site')).toContain('接到哪裡')
  expect(page('', { host: { enabled: true, online: false, state: null } })).toContain('接到哪裡') // 沒有背景程式就不能啟動
  expect(page('?port=5816', loose(false))).not.toContain('新增並啟動') // 還開著，不用再啟動一個
})

it('接到這台電腦的網域，設定裡有地方填資料夾和啟動指令', () => {
  const asks = (over: Partial<Site>, state: Partial<AppState> = {}) => {
    given([], state)
    return open(<SiteForm site={site('iam', over)} />).text.includes('從 DevDomain 啟動')
  }
  expect(asks({ targets: ['localhost:5816'] })).toBe(true)
  expect(asks({ targets: ['nas:5816'] })).toBe(false)
  expect(asks({ targets: ['localhost:5816', 'localhost:5817'] })).toBe(false)
  expect(asks({ targets: ['localhost:5816'], scheme: 'https' })).toBe(false)
  expect(asks({ targets: ['localhost:5816'] }, { host: { enabled: true, online: false, state: null } })).toBe(false)
})

it('只接到後端的網域，也能啟動、看 log', () => {
  fake.search = ''
  given([site('api', { type: 'project', project: 'x', server: 'api' })], {}, [project()])
  const { text } = open(<Detail item={(fake.shared as Shared).own[0]!} tab="settings" />)
  for (const word of ['啟動', 'log', '沒有在跑']) expect(text).toContain(word)
})

it('還沒有網域的 server，可以新增成專案，看不到資料夾時說明原因', () => {
  const page = (hidden: boolean) => {
    given([], loose(hidden))
    return open(<StrayPage port={5816} />)
  }
  expect(page(true).count('href', '/new?port=5816')).toBe(1)
  expect([page(true).text.includes('系統管理員'), page(false).text.includes('系統管理員')]).toEqual([true, false])
})
