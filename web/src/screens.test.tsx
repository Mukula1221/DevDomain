import { isValidElement, type ReactElement, type ReactNode } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { expect, it, vi } from 'vitest'
import { App } from './app'
import { Banners } from './banners'
import { api, app, copy, options, project, settings, site, started, web } from './lib/fixtures'
import { groupsOf } from './lib/groups'
import { itemsOf } from './lib/items'
import type { AppState, Project, Site } from './lib/types'
import { Backup } from './pages/backup'
import { NewPage, StrayPage } from './pages/new'
import { OverviewPage } from './pages/overview'
import { ProjectsPage } from './pages/projects'
import { Sidebar } from './sidebar'
import { Detail } from './site/detail'
import { RemoveDialog } from './site/remove'
import { SiteForm } from './site/site-form'
import type { useApp } from './state'

type Shared = ReturnType<typeof useApp>

// 這些畫面一載入就會用到瀏覽器，要在載入之前準備好
const fake = vi.hoisted(() => {
  vi.stubGlobal('window', Object.assign(new EventTarget(), { matchMedia: () => ({ matches: true }) }))
  vi.stubGlobal('location', { pathname: '/', search: '' })
  vi.stubGlobal('history', { state: null, replaceState: () => {} })
  return { path: '/', search: '', shared: null as unknown, view: {} as Record<string, string>, went: [] as string[] }
})
vi.mock('./state', () => ({ useApp: () => fake.shared }))
vi.mock('./preferences', () => ({ useRemembered: (name: string, fallback: string) => [fake.view[name] ?? fallback, (value: string) => void (fake.view[name] = value)] }))
// 沒有瀏覽器時，React 不能訂閱連線記錄和網址的變化，直接給
vi.mock('./hooks', async (load) => ({ ...(await load<typeof import('./hooks')>()), useLive: () => [], useTrips: () => ({}) }))
vi.mock('./router', async (load) => ({ ...(await load<typeof import('./router')>()), usePath: () => fake.path, useSearch: () => fake.search, navigate: (to: string) => void fake.went.push(to) }))

/** 後端說現在是這樣。回傳通知過使用者哪幾種訊息。 */
function given(sites: Parameters<typeof app>[0], over: Partial<AppState> = {}, projects: Parameters<typeof app>[1] = []): string[] {
  const told: string[] = []
  const state = app(sites, projects, {
    service: { state: 'running', message: '', notice: '', done: 0, total: 0 }, caddy: { current: 'v2.11.9', newer: false }, update: null, error: null, defaults: { site: site(''), settings }, ...over,
  })
  const items = itemsOf(state)
  fake.shared = {
    ...items, ...groupsOf(items, state), state, offline: false, trusted: true, toasts: [], isBusy: () => false, notify: (_, tone = 'ok') => told.push(tone),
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
  return { find, count, text, parts }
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
  for (const word of ['停掉全部伺服器', '暫停全部網域', '要處理的', '沒有啟動成功', 'error CS2', '在跑的', '沒開的', '設定啟動方式', '暫停中']) expect(text).toContain(word)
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

it('從「填啟動指令」過來時，看得到要填的那一格', () => {
  fake.path = '/project/x/settings'
  fake.search = '?edit=command'
  given([], {}, [project({ guesses: { web: 'npm run dev', api: '' } })])
  expect(open(<App />).count('data-edit', 'command')).toBe(1) // web 猜得出來，只有 api 要填
  fake.search = ''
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

const linked = (name: string, server = 'web', over: Partial<Site> = {}) => site(name, { type: 'project', project: 'x', server, ...over })
const shop = (over: Partial<Project> = {}) => project({ folder: 'C:\\work\\shop', ...over })

/** 真的執行，記下送出了什麼。 */
function record() {
  const sent: string[] = []
  ;(fake.shared as Shared).run = async (_, work) => (await work(), true)
  vi.stubGlobal('fetch', async (url: string, { method, body }: { method: string; body?: string }) => (sent.push([method, url.replace('/api/', ''), body && JSON.stringify(JSON.parse(body))].filter(Boolean).join(' ')), new Response(body && url.endsWith('/sites') ? JSON.stringify({ ...JSON.parse(body).site, id: 'made' }) : '{}')))
  return sent
}

it('每一種網域的設定都是同一頁', () => {
  const parts = (sites: Site[], projects: Project[]) => {
    given(sites, {}, projects)
    const { own, auto } = fake.shared as Shared
    const { text, count } = open(<Detail item={[...own, ...auto][0]!} tab="settings" />)
    return { found: ['接到哪裡', '從 DevDomain 啟動', '資料夾', '啟動指令', '環境變數', '路徑規則', '進階'].filter((word) => text.includes(word)).length, switches: count('children', '專案') }
  }
  const all = [parts([site('iam')], []), parts([linked('my-shop')], [shop()]), parts([], [shop()])] // 只有 port 的、接到專案的、專案自動的
  expect(all.map((p) => p.found)).toEqual([7, 7, 7])
})

it('只改了怎麼啟動，網域不用再存一次；自動的網域改了設定才會存成一筆', async () => {
  const save = async (sites: Site[], change: (page: ReturnType<typeof open>) => void) => {
    given(sites, {}, [shop()])
    const sent = record()
    const { own, auto } = fake.shared as Shared
    const page = open(<Detail item={[...own, ...auto][0]!} tab="settings" />)
    change(page)
    await page.find('className', 'form').onSubmit({ preventDefault: () => {} })
    return sent
  }
  // 沒有真的瀏覽器時草稿不會變，只看沒有改的不會多送
  expect(await save([linked('my-shop')], () => {})).toEqual([])
  expect(await save([], () => {})).toEqual([])
})

it('「專案」頁一個專案一張卡，還沒設定啟動方式的列在下面', () => {
  given([site('iam'), linked('my-shop'), linked('shop-api', 'api')], {}, [shop(), project({ id: 'y', name: 'blog', missing: ['web'] })])
  const { text, count } = open(<ProjectsPage />)
  for (const word of ['shop', '2 個網域', 'blog.localhost', '還沒設定啟動方式的', 'iam', '設定啟動方式']) expect(text).toContain(word)
  expect(['/project/x', '/project/y', '/site/s-iam/settings', '/new'].filter((to) => count('href', to) !== 1)).toEqual([])
  expect(['啟動 blog', 'shop 的更多操作', 'blog 的更多操作'].filter((name) => count('aria-label', name) !== 1)).toEqual([])
  given([], { host: { enabled: true, online: false, state: null } })
  expect(open(<ProjectsPage />).text).toContain('背景程式恢復之後')
})

it('點進專案看得到資料夾、網域、每個伺服器怎麼啟動', () => {
  fake.path = '/project/x'
  given([linked('my-shop')], {}, [shop({ servers: [{ ...web, command: 'npm run dev:fast' }, api], copies: [copy('main', { api: [5000] })] })])
  const { text, count } = open(<App />)
  for (const word of ['C:\\work\\shop', 'my-shop.localhost', 'api.shop.localhost', 'npm run dev:fast', 'dotnet run', '分支']) expect(text).toContain(word)
  expect(['啟動 web', '停止 api', '設定 my-shop.localhost', 'web 的更多操作'].filter((name) => count('aria-label', name) !== 1)).toEqual([])
  expect(['/new?project=x', '/new?add=x'].filter((to) => count('href', to) !== 1)).toEqual([])
  expect(count('aria-label', '設定 api.shop.localhost')).toBe(0) // 自動的，沒有自己的設定
})

it('左邊照專案分組，可以收合，找的時候會打開', () => {
  given([site('hello'), linked('my-shop')], {}, [shop(), project({ id: 'y', name: 'blog' })])
  const list = (view = {}) => {
    fake.view = view
    const { parts } = open(<Sidebar currentPath="/site/s-my-shop" page="site" problems={0} />)
    return parts.filter((p) => p.props.className === 'item').map((p) => p.props.href + (p.props['aria-current'] ? ' 選到' : ''))
  }
  expect(list()).toEqual(['/project/x', '/site/s-my-shop 選到', '/project/y', '/auto/y', '/site/s-hello'])
  expect(list({ folded: 'x' })).toEqual(['/project/x 選到', '/project/y', '/auto/y', '/site/s-hello'])
  open(<Sidebar currentPath="/" page="home" problems={0} />).find('aria-label', 'blog 的網域').onClick()
  expect(fake.view.folded).toBe('x,y')
  given([site('hello')])
  expect(open(<Sidebar currentPath="/" page="home" problems={0} />).text).not.toContain('沒有專案的網域')
})

it('刪除之前先說會刪掉什麼，還在跑的先停掉', async () => {
  fake.path = '/projects'
  const running = shop({ copies: [started(copy('main', { api: [5000] }), 'web')] })
  given([linked('my-shop'), linked('shop-api', 'api'), site('portal', { rules: [{ ...linked('r'), path: '/shop', stripPrefix: false }] })], {}, [running])
  const sent = record()
  const { groups, own } = fake.shared as Shared
  const project = open(<RemoveDialog item={groups[0]!.item} onClose={() => {}} />)
  for (const word of ['my-shop.localhost、shop-api.localhost', '資料夾不會動到', '會先停掉', 'Visual Studio', 'portal.localhost/shop']) expect(project.text).toContain(word)
  await project.find('className', 'btn btn-danger ').onClick()
  expect(sent.splice(0)).toEqual(['POST host/stop {"project":"x","copy":"main","servers":["api","web"]}', 'DELETE sites/s-my-shop', 'DELETE sites/s-shop-api', 'DELETE host/project/x?'])

  const one = open(<RemoveDialog item={own[1]!} onClose={() => {}} />)
  expect(one.text).toContain('shop 的 api 會一起移除')
  await one.find('className', 'btn btn-danger ').onClick()
  expect(sent).toEqual(['POST host/stop {"project":"x","copy":"main","servers":["api"]}', 'DELETE sites/s-shop-api', 'DELETE host/project/x?server=api'])
})

it('正在看的刪掉之後，換到還在的那一頁', async () => {
  const after = async (path: string, pick: (all: Shared) => Parameters<typeof RemoveDialog>[0]['item'], sites = [linked('my-shop'), linked('shop-api', 'api')]) => {
    Object.assign(fake, { path, went: [] })
    given(sites, {}, [shop()])
    record()
    await open(<RemoveDialog item={pick(fake.shared as Shared)} onClose={() => {}} />).find('className', 'btn btn-danger ').onClick()
    return fake.went
  }
  expect(await after('/project/x/settings', (all) => all.groups[0]!.item)).toEqual(['/projects'])
  expect(await after('/site/s-shop-api', (all) => all.own[1]!)).toEqual(['/project/x']) // 專案還有另一個伺服器
  expect(await after('/site/s-my-shop/settings', (all) => all.own[0]!, [linked('my-shop')])).toEqual(['/'])
  expect(await after('/projects', (all) => all.groups[0]!.item)).toEqual([]) // 從清單刪除的留在原地
})

it('新增頁的右下角只有兩個按鈕，從專案過來時先填好', () => {
  const page = (search: string) => {
    fake.search = search
    given([], {}, [shop()])
    return open(<NewPage />)
  }
  const buttons = (search: string) => {
    const { parts } = page(search)
    const bar = parts.find((p) => p.props.className === 'save-bar')!
    return open(bar).text
  }
  expect([buttons(''), buttons('?kind=site')]).toEqual(['取消新增並啟動', '取消新增'])
  expect(page('?add=x').find('className', 'input mono').value).toBe('C:\\work\\shop')
  expect(page('?project=x').parts.some((p) => p.type === 'select' && p.props.value === '["x","web"]')).toBe(true)
  fake.search = ''
})
