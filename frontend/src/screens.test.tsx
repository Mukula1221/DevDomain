import { Globe } from 'lucide-react'
import { isValidElement, type ReactElement, type ReactNode } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it, vi } from 'vitest'
import { App } from './app'
import { Banners } from './banners'
import type { EdgeView, ForwardStatus } from './lib/edge'
import { api, app, copy, container, crate, edge, forward, options, project, projectGroup, release, rule, settings, site, stack, started, supply, upgrade, waiting, web } from './lib/fixtures'
import { groupsOf } from './lib/groups'
import { itemsOf, serverPage } from './lib/items'
import { rowOf } from './lib/captures'
import { hold } from './lib/route'
import { describeAction } from './lib/sites'
import type { AppState, CaptureDetail, Containers, Crate, ErrorPage, ForeignPlan, Found, HostSettings, Need, Project, ProjectGroup, Settings, Site, StackRead, StackState, UpgradeState } from './lib/types'
import { Backup, Import } from './pages/backup'
import { Foreign, rename } from './pages/foreign'
import { HelpPage } from './pages/help'
import { Login } from './pages/login'
import { MailPage } from './pages/mail'
import { NewPage, StrayPage } from './pages/new'
import { OverviewPage } from './pages/overview'
import { PortForm, PortsPage, SwapDialog } from './pages/ports'
import { PasswordSettings } from './pages/password'
import { Advanced, AlertSettings, AutoSettings, SettingsPage, StartSettings } from './pages/settings'
import { Sidebar } from './sidebar'
import { Amount } from './ui/controls'
import { Slide } from './ui/page'
import { ActionFields } from './site/action-fields'
import { BenchForm } from './site/bench'
import { Actions, changedAfter, CopyAs, NotKept } from './site/capture'
import { ContentView, HeaderTable } from './site/capture-content'
import { ContainerPage } from './site/container'
import { shortId } from './lib/crates'
import { CrateDetail, CratesView } from './pages/containers'
import { saveGroupsWith } from './site/add-to-group'
import { CratePicks } from './site/crate-picks'
import { ImageList } from './site/stack-note'
import { ProjectPicks } from './site/project-picks'
import { VolumePicks } from './site/remove-crates'
import { AlreadyAdded, StackFields } from './site/stack-form'
import { filled } from './lib/stacks'
import { cratesOn, readAgain } from './site/crates'
import { Detail } from './site/detail'
import { ErrorPages } from './site/error-pages'
import { ExportDialog } from './site/export'
import { ReplaceFields } from './site/filter-fields'
import { GroupForm, Steps } from './site/group-form'
import { GroupPage } from './pages/group'
import { MockList } from './site/mocks'
import { NetworkFields } from './site/filter-fields'
import { SaveMock } from './site/mocks'
import { NewProjectDialog } from './site/new-project'
import { FileList, withFiles } from './site/pick-files'
import { ProjectDetail } from './site/project-detail'
import { StopAllDialog } from './site/power'
import { RemoveDialog } from './site/remove'
import { ReplayDialog } from './site/replay'
import { Facts } from './site/request-detail'
import { LogToolbar, Requests } from './site/requests'
import { ShareDialog } from './site/share'
import { Advanced as SiteAdvanced, SiteForm, TypePicker, withHidden } from './site/site-form'
import { turnInto } from './site/types'
import { useUpgrade } from './site/upgrade'
import type { useApp } from './state'
import { Field, NoteField, Text } from './ui/controls'
import { Menu, type MenuItem, opensUp } from './ui/overlay'


type Shared = ReturnType<typeof useApp>

// 這些畫面一載入就會用到瀏覽器，要在載入之前準備好
const fake = vi.hoisted(() => {
  vi.stubGlobal('window', Object.assign(new EventTarget(), { matchMedia: () => ({ matches: true }) }))
  vi.stubGlobal('location', { pathname: '/', search: '' })
  vi.stubGlobal('history', { state: null, replaceState: () => {} })
  return { path: '/', search: '', shared: null as unknown, view: {} as Record<string, string>, went: [] as string[], captures: [] as unknown[], logged: [] as unknown[], beyond: {} as { older?: number; more?: boolean; stopped?: string } }
})
vi.mock('./state', () => ({ useApp: () => fake.shared }))
vi.mock('./preferences', () => ({ useRemembered: (name: string, fallback: string) => [fake.view[name] ?? fallback, (value: string) => void (fake.view[name] = value)] }))
// 沒有瀏覽器時，React 不能訂閱連線記錄和網址的變化，直接給
vi.mock('./hooks', async (load) => {
  return { ...(await load<typeof import('./hooks')>()), useCaptures: () => ({ page: { rows: fake.captures, total: fake.captures.length, ...fake.beyond }, restart: () => {} }), useLog: () => ({ page: { rows: fake.logged, total: fake.logged.length }, keep: 500, loading: false, more: () => {}, restart: () => {} }), useTrips: () => ({}) }
})
vi.mock('./router', async (load) => ({ ...(await load<typeof import('./router')>()), usePath: () => fake.path, useSearch: () => fake.search, navigate: (to: string, { discard = false } = {}) => void fake.went.push(to + (discard ? ' 不再問' : '')) }))

/** 後端說現在是這樣。回傳通知過使用者哪幾種訊息。 */
function given(sites: Parameters<typeof app>[0], over: Partial<AppState> = {}, projects: Parameters<typeof app>[1] = []): string[] {
  const told: string[] = []
  const state = app(sites, projects, {
    service: { state: 'running', message: '', notice: '', done: 0, total: 0 }, caddy: { current: 'v2.11.9', newer: false }, update: null, error: null, defaults: { site: site(''), settings, forward: forward({ id: '', targets: [], port: 0 }) }, ...over,
  })
  const items = itemsOf(state)
  fake.shared = {
    ...items, ...groupsOf(items, state), state, offline: false, locked: null, unlock: async () => {}, upgrading: '', outdated: false, trusted: true, toasts: [], isBusy: () => false, notify: (_, tone = 'ok') => told.push(tone),
    refresh: async () => {}, run: async () => true, download: async () => {}, dismiss: () => {}, watch: () => {},
  } satisfies Shared
  return told
}

/** 把畫面攤開成一個個按鈕和輸入框。沒有真的瀏覽器，但是按下去會執行的就是真的那個函式。 */
function open(screen: ReactElement) {
  const parts: ReactElement<any>[] = []
  const menus: MenuItem[] = []
  let text = ''
  const walk = (node: ReactNode): void => {
    if (typeof node === 'string' || typeof node === 'number') text += node
    else if (Array.isArray(node)) node.forEach(walk)
    else if (isValidElement(node)) {
      const part = node as ReactElement<any>
      if (part.type === Menu) menus.push(...(part.props.items as MenuItem[][]).flat()) // 沒有打開也看得到裡面有什麼
      if (typeof part.type === 'function') return walk((part.type as (props: unknown) => ReactNode)(part.props))
      parts.push(part)
      walk(part.props.children)
    }
  }
  const Screen = () => (walk(screen), null)
  renderToStaticMarkup(<Screen />)
  const find = (name: string, value: string) => parts.find((p) => p.props[name] === value)!.props
  const count = (name: string, value: string) => parts.filter((p) => p.props[name] === value).length
  return { find, count, text, parts, menus }
}

it('DevDomain 有新版時，每一頁上面都說得出來，能更新的才有「更新」', () => {
  const newer = { ...release, newer: true, latest: '0.18.0' }
  const banner = (over: Partial<UpgradeState>, more: Partial<AppState> = {}, shared: Partial<Shared> = {}) => {
    const base = app([site('shop')])
    given([site('shop')], { release: newer, host: { ...base.host, state: { ...base.host.state!, update: { ...upgrade, ...over } } }, ...more })
    Object.assign(fake.shared as Shared, shared)
    return open(<Banners cert={false} />).text
  }
  expect(banner({})).toContain('DevDomain 0.18.0 已推出，目前版本為 0.17.0。')
  expect(banner({ cannot: 'source' })).toBe('')
  expect(banner({}, { release: { ...newer, skipped: true } })).toBe('')
  const alone = { host: { enabled: false, online: false, state: null } }
  expect(banner({}, alone)).toContain('連接方式') // 只用 docker run 開的，不能從這裡更新
  expect(banner({}, alone)).not.toContain('0.18.0')
  fake.view = { alone: '1' }
  expect(banner({}, alone)).toBe('') // 關掉過就不要再提醒
  fake.view = {}
  expect(banner({ step: 'pulling', to: '0.18.0' })).toContain('正在下載 DevDomain 0.18.0 的 image')
  expect(banner({ step: 'failed', to: '0.18.0', why: 'port 443 已被其他程式佔用' })).toContain('目前仍使用 DevDomain 0.17.0。port 443 已被其他程式佔用')
  expect(banner({ step: 'done', to: '0.18.0' }, { release })).toContain('已更新到 DevDomain 0.17.0。')
  // 換上的時候 container 和背景程式都會不見一下，不能說成壞掉
  const missing = { host: { enabled: true, online: false, state: null } }
  for (const offline of [true, false]) expect(banner({}, missing, { offline, upgrading: '0.18.0' })).toMatch(/^正在更新到 DevDomain 0\.18\.0/)
  expect(banner({}, missing, { offline: true })).toContain('container 可能已停止')
})

it('更新 DevDomain 之前先說哪些伺服器會重新啟動', () => {
  const look = (projects: Project[]) => {
    given([], { release: { ...release, newer: true, latest: '0.18.0' } }, projects)
    const seen: string[] = []
    const Asked = () => {
      const { dialog, ask } = useUpgrade()
      if (!dialog && seen.length === 0) (seen.push('按了更新'), ask())
      return dialog || null
    }
    return renderToStaticMarkup(<Asked />)
  }
  expect(look([project({ copies: [started(copy('main', {}), 'web')] })])).toMatch(/要更新到 0\.18\.0 嗎？.*shop/s)
  expect(look([project()])).not.toContain('會重新啟動')
})

it.each([
  ['Enter', '打開第一個'],
  ['ArrowDown', '移到第一個'],
])('搜尋時按 %s 會%s，但是輸入法正在選字時不會', (key, what) => {
  given([site('shop')])
  const { find } = open(<Sidebar currentPath="/" page="home" problems={0} />)
  const did: string[] = []
  const first = { click: () => did.push('打開第一個'), focus: () => did.push('移到第一個'), getBoundingClientRect: () => ({ top: 0, bottom: 0 }), closest: () => null }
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

/** 從 nginx 的設定檔看出來的。 */
const foreign = (sites: Partial<Found>[], over: Partial<ForeignPlan> = {}): ForeignPlan => ({
  from: 'nginx', left: [], unused: [], ...over, sites: sites.map((f, i) => ({ site: site('shop'), names: ['shop.example.com'], line: i + 1, left: [], taken: [], waits: false, problems: [], ...f })),
})

it('選了 nginx 的設定檔，先列出會加進什麼。已經有的和不能用的預設不加', async () => {
  given([site('blog')])
  const config = (fake.shared as Shared).state!.config!
  const sent = record()
  const plan = foreign(
    [
      { site: site('shop', { targets: ['localhost:3000'], rules: [rule('/api', { targets: ['localhost:4000'], stripPrefix: true })] }, { maxBody: '10MB', custom: 'rewrite * /app{uri}' }), left: [{ line: 7, text: 'limit_req zone=one', why: '不支援這個功能' }] },
      { site: site('blog'), names: ['blog.example.com'], taken: ['blog.localhost'] },
      { site: site('loop'), names: [], problems: ['會繞回自己'] },
      { site: site('old', { type: 'redirect', redirectTo: 'https://shop.localhost' }), names: ['old.example.com'], waits: true },
    ],
    { left: [{ line: 1, text: 'include x.conf', why: '沒有讀這個檔案' }], unused: ['worker_processes'] },
  )
  const { text, parts, find } = open(<Foreign plan={plan} config={config} usual={options} onClose={() => {}} />)
  for (const word of ['shop.example.com', 'localhost:3000', '/api → localhost:4000 · 移除 /api', 'blog.localhost 已存在', '會繞回自己', 'rewrite * /app{uri}', '第 7 行：不支援這個功能', 'limit_req zone=one', '加入後為暫停狀態', '第 1 行：沒有讀這個檔案', 'worker_processes', '加入 2 個網域']) expect(text).toContain(word)
  expect(parts.filter((p) => p.type === 'input' && p.props.type === 'checkbox').map((p) => p.props.checked)).toEqual([true, false, false, true])
  await find('className', 'btn btn-fill ').onClick()
  expect(sent[0]).toMatch(/^POST import\?add /)
  expect(JSON.parse(sent[0]!.replace(/^\S+ \S+ /, '')).sites.map((s: Site) => s.domains[0])).toEqual(['shop.localhost', 'old.localhost'])
})

it('匯入時改了名稱，轉到它的也跟著改', () => {
  const to = (redirectTo: string) => ({ type: 'redirect' as const, redirectTo })
  const [a, b] = rename([site('old', to('https://shop.localhost/x')), site('go', to('https://other.org'))], new Map([['shop.localhost', 'store.localhost']]))
  expect([a!.redirectTo, b!.redirectTo]).toEqual(['https://store.localhost/x', 'https://other.org'])
})

it('進階設定有改過，才有換回預設值的按鈕', () => {
  given([])
  const hasButton = (changed: Partial<typeof options>) => open(<SiteForm site={site('shop', {}, changed)} />).text.includes('還原進階設定的預設值')
  expect(hasButton({})).toBe(false)
  expect(hasButton({ dialTimeout: '9s' })).toBe(true)
})

it('暫停中的網域，標題旁邊換成「恢復」。全部暫停時只能恢復全部', () => {
  const look = (own: boolean, all: boolean) => {
    const sites = [site('shop', { paused: own })]
    given(sites, { config: { ...app(sites).config!, paused: all } })
    const { text, menus } = open(<Detail item={(fake.shared as Shared).own[0]!} tab="settings" />)
    return [open(<Banners cert={false} />).text.includes('恢復全部網域'), ['開啟', '恢復'].filter((word) => text.includes(word)).join(), menus.map((m) => m.label).filter((m) => m.endsWith('網域')).join()]
  }
  expect(look(false, false)).toEqual([false, '開啟', '暫停網域'])
  expect(look(true, false)).toEqual([false, '恢復', '恢復網域'])
  expect(look(false, true)).toEqual([true, '開啟', ''])
})

it('打開先看到總覽，一個網域都沒有時教使用者怎麼開始', () => {
  const home = (path: string, sites: Site[]) => {
    fake.path = path
    given(sites)
    return open(<App />).text
  }
  for (const path of ['/', '/overview']) {
    expect(home(path, [site('shop')])).toContain('暫停全部網域')
    expect(home(path, [])).toContain('開始使用')
  }
})

const idle = (id: string, over = {}) => project({ id, name: id, missing: ['web'], ...over })
/** 總覽上寫著這幾個字的按鈕。 */
const button = (words: string) => open(<OverviewPage />).parts.find((p) => p.type === 'button' && open(p).text.includes(words))!.props

it('總覽分成專案和網域。開著的有兩個按鈕，其他的是勾選框和一個按鈕，不會因為連不到就不見', () => {
  const failed = { job: 'j', copy: 'main', title: '主資料夾', path: 'web', ran: false, code: 1, lines: ['A.cs: warning CS1', 'CSC : error CS2'], log: true, fix: '' as const }
  fake.view = {}
  given([site('iam'), site('hello', { paused: true }), site('ok', { type: 'respond' })], { reach: { 'localhost:5173': 'refused' } }, [idle('bad', { failures: [failed] }), idle('up', { missing: [], copies: [started(copy('main', {}), 'web')] }), idle('off')])
  const { text, count, menus, parts } = open(<OverviewPage />)
  expect(parts.filter((p) => p.type === 'h2').map((p) => open(p).text)).toEqual(['需要處理', '專案', '沒有專案的網域'])
  for (const word of ['停止全部伺服器', '暫停全部網域', '啟動失敗', 'error CS2', 'localhost:5173 沒有回應', '已暫停', '固定回應 200']) expect(text).toContain(word)
  for (const word of ['warning CS1', '設定啟動方式', '未執行']) expect(text).not.toContain(word)
  const labels = ['開啟 up', '停止 up', '開啟 ok', '暫停 ok', '開啟 iam', '暫停 iam', '啟動 bad', '啟動 off', '恢復 hello']
  expect(labels.map((name) => `${name}：${open(<>{parts.find((p) => p.props['aria-label'] === name)?.props.children}</>).text}`)).toEqual(labels.map((name) => `${name}：${name.split(' ')[0]}`)) // 都看得到字，不是只有圖示
  expect(['/project/up', '/project/off', '/site/s-hello', '/site/s-iam'].filter((to) => count('href', to) !== 1)).toEqual([])
  expect([count('type', 'checkbox'), menus.length]).toEqual([3, 0])
})

it('暫停的圖示在每個地方都是同一個', () => {
  fake.view = {}
  fake.path = '/'
  given([site('ok', { type: 'respond' })])
  const drawn = (node: ReactNode) => open(<>{node}</>).count('className', 'pause')
  const menus = [<Sidebar currentPath="/" page="home" problems={0} />, <Detail item={(fake.shared as Shared).own[0]!} tab="settings" />].flatMap((screen) => open(screen).menus)
  expect(menus.filter((m) => m.label.startsWith('暫停')).map((m) => drawn(m.icon))).toEqual([1, 1])
  expect(['暫停全部網域', '暫停'].map((words) => drawn(open(<OverviewPage />).parts.find((p) => p.type === 'button' && open(p).text === words)!.props.children))).toEqual([1, 1])
  const log = (live: boolean) => drawn(<LogToolbar live={live} onLive={() => {}} query="" onQuery={() => {}} />)
  expect([log(true), log(false)]).toEqual([1, 0])
})

it('總覽一個專案一列，用專案的名稱，看得出有幾個分支在跑', () => {
  fake.view = {}
  const both = { copies: [started(copy('main', {}), 'web'), started(copy('fix-cart', {}), 'web')] }
  given([linked('my-shop'), linked('shop-api', 'api')], {}, [shop(both), idle('blog', { servers: [web], missing: [], now: 'fix-cart', copies: [copy('fix-cart', { web: [3006] })] })])
  const { text, count } = open(<OverviewPage />)
  expect(['停止 shop', '停止 blog'].filter((name) => count('aria-label', name) !== 1)).toEqual([])
  for (const word of ['2 個分支', 'fix-cart', 'localhost:3006']) expect(text).toContain(word)
  expect(text).not.toContain('my-shop')
})

it('總覽的專案寫出主資料夾，後面是分支和 port。啟動途中換成 log 的最新一行', () => {
  fake.view = {}
  const at = (id: string, over = {}) => idle(id, { folder: `C:\\work\\${id}`, servers: [web], ...over })
  const loading = started(copy('main', {}), 'web', 'starting')
  loading.servers[0]!.line = 'ready in 2s'
  given([site('docs', { type: 'files', folder: 'C:\\work\\docs' })], { reach: { 'C:\\work\\docs': 'ok' } }, [
    at('shop', { missing: [], copies: [copy('fix-cart', { web: [3006] })] }), at('new', { missing: [], copies: [loading] }),
    at('blog'), at('worker', { guesses: { web: '' } }), at('moved', { gone: true, missing: [], folders: [] }), at('off', { off: true }),
  ])
  const { parts } = open(<OverviewPage />)
  expect(parts.filter((p) => p.props.className === 'row-text').map((p) => open(p).parts.filter((x) => ['code', 'small', 'span', 'a'].includes(x.type as string)).map((x) => `${x.type}=${open(x).text}`).join(' '))).toEqual([
    'code=C:\\work\\shop small=fix-cart　localhost:3006', 'span=啟動中 code=ready in 2s',
    'code=C:\\work\\blog', 'code=C:\\work\\worker span=尚未填寫啟動指令 a=填寫', 'code=C:\\work\\moved small=找不到資料夾', 'code=C:\\work\\off small=已暫停',
    'code=C:\\work\\docs',
  ])
})

it('總覽的「停止」停掉整個專案，每個分支都停。有不是從這裡開的先問', async () => {
  fake.view = {}
  const stop = async (project: Project) => {
    given([], {}, [project])
    const sent = record()
    await open(<OverviewPage />).find('aria-label', '停止 shop').onClick()
    return sent
  }
  expect(await stop(shop({ copies: [started(copy('main', {}), 'web'), started(copy('fix-cart', {}), 'web')] }))).toEqual([
    'POST host/stop {"project":"x","copy":"main","ours":true}', 'POST host/stop {"project":"x","copy":"fix-cart","ours":true}',
  ])
  expect(await stop(shop({ copies: [started(copy('main', {}), 'web'), copy('fix-cart', { web: [3006] })] }))).toEqual([])
})

it('「停掉全部伺服器」先列出會停的，按了「停掉」才停。只停從 DevDomain 啟動的', async () => {
  const running = shop({ copies: [started(copy('main', { api: [5000] }), 'web'), started(started(copy('fix-cart', {}), 'web'), 'api')] })
  const alone = project({ id: 'y', name: 'blog', servers: [{ ...web, path: '.' }], folders: [{ key: 'main', title: '主資料夾', branch: 'main' }], copies: [started(copy('main', {}), '.')] })
  given([], {}, [running, alone, project({ id: 'z', name: 'idle' })])
  const sent = record()
  const { parts, text, find } = open(<StopAllDialog onClose={() => {}} />)
  expect(parts.filter((p) => p.type === 'li').map((p) => open(p).parts.filter((x) => typeof x.props.children === 'string').map((x) => x.props.children))).toEqual([['shop', 'main', 'web'], ['shop', 'fix-cart', 'web、api'], ['blog']])
  expect([text.includes('不包含由其他程式啟動的伺服器'), sent]).toEqual([true, []])
  await find('className', 'btn btn-danger ').onClick()
  expect(sent).toEqual(['POST host/stop {"all":true}'])

  given([], {}, [alone])
  expect(open(<StopAllDialog onClose={() => {}} />).text).not.toContain('從別的地方開的') // 沒有別的地方開的就不用說
})

it('只有一個目標沒有回應時，看得出還是有在跑', () => {
  fake.view = {}
  given([site('orders', { targets: ['localhost:1', 'localhost:2'] })], { reach: { 'localhost:1': 'refused', 'localhost:2': 'ok' } })
  expect(open(<OverviewPage />).text).toContain('執行中，localhost:1 沒有回應')
})

it('都改用別台主機的專案沒有伺服器可以停，可以暫停網域', async () => {
  fake.view = {}
  given([linked('my-shop')], {}, [shop({ servers: [{ ...web, remote: 'https://test.example.com', away: true }] })])
  const sent = record()
  const { find, count } = open(<OverviewPage />)
  expect([count('aria-label', '開啟 shop'), count('aria-label', '停止 shop')]).toEqual([1, 0])
  await find('aria-label', '暫停 shop').onClick()
  expect([sent[0], JSON.parse(sent[1]!.replace('PUT host/project ', '')).off]).toEqual(['POST sites/s-my-shop/pause {}', true])
})

it('全部暫停時按鈕變灰，先恢復全部才能一個一個啟動', () => {
  fake.view = { start: 'a' }
  const sites = [site('shop'), site('hello', { type: 'respond' })]
  given(sites, { config: { ...app(sites).config!, paused: true } }, [idle('a')])
  const { text, parts, find } = open(<OverviewPage />)
  expect(text).toContain('恢復全部網域')
  expect(parts.filter((p) => p.props.type === 'checkbox').map((p) => p.props.disabled)).toEqual([true, true, true])
  expect(['啟動 a', '恢復 shop', '恢復 hello'].map((name) => find('aria-label', name).disabled)).toEqual([true, true, true])
  expect(button('啟動已勾選的').disabled).toBe(true)
})

it('不知道怎麼啟動的，和資料夾不見的，寫出原因，「啟動」照樣在', () => {
  fake.view = {}
  given([], {}, [idle('x', { guesses: { web: '', api: '' } }), idle('y', { gone: true, missing: [], folders: [] })])
  const { text, count } = open(<OverviewPage />)
  for (const word of ['尚未填寫啟動指令', '找不到資料夾']) expect(text).toContain(word)
  expect([count('type', 'checkbox'), count('aria-label', '啟動 x'), count('aria-label', '啟動 y'), count('href', '/project/x/settings?edit=command')]).toEqual([2, 1, 1, 1])
})

it('勾選的會記住，按一次就全部啟動', async () => {
  fake.view = {}
  given([], {}, [idle('a'), idle('b'), idle('c')])
  const sent: string[] = []
  const shared = fake.shared as Shared
  shared.run = async (_, work) => (await work(), true)
  vi.stubGlobal('fetch', async (_: string, { body }: { body: string }) => (sent.push(JSON.parse(body).project), new Response('{"started":[],"skipped":[]}')))
  const tick = (name: string, checked: boolean) => open(<OverviewPage />).find('aria-label', `勾選 ${name}`).onChange({ target: { checked } })
  expect(open(<OverviewPage />).text).not.toContain('啟動已勾選的 ')

  for (const name of ['c', 'a', 'b']) tick(name, true)
  tick('b', false)
  expect(fake.view.start).toBe('a,c')
  const page = open(<OverviewPage />)
  expect(page.text).toContain('啟動已勾選的 2 個')
  await button('啟動已勾選的 2 個').onClick()
  expect(sent).toEqual(['a', 'c'])
})

it('暫停中的網域按「恢復」。暫停中的專案按「啟動」，會先恢復網域再啟動', async () => {
  fake.view = {}
  const hello = site('hello', { type: 'respond', paused: true })
  given([hello, site('mine', { type: 'project', project: 'x', server: 'web', paused: true })], {}, [project({ id: 'x', off: true })])
  const sent: string[] = []
  ;(fake.shared as Shared).run = async (_, work) => (await work(), true)
  vi.stubGlobal('fetch', async (url: string, { method }: { method: string }) => (sent.push(`${method} ${url.replace('/api/', '')}`), new Response('{"started":[],"skipped":[]}')))
  const { find } = open(<OverviewPage />)
  await find('aria-label', '恢復 hello').onClick()
  expect(sent.splice(0)).toEqual(['POST sites/s-hello/start'])
  await find('aria-label', '啟動 shop').onClick()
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
  expect(page('?kind=site')).toContain('目的地')
  expect(page('', { host: { enabled: true, online: false, state: null } })).toContain('目的地') // 沒有背景程式就不能啟動
  expect(page('?port=5816', loose(false))).not.toContain('新增並啟動') // 還開著，不用再啟動一個
})

it('「接到哪裡」先列專案再列伺服器，新增時預設選專案', () => {
  const kinds = (over: Partial<AppState> = {}) => {
    fake.search = '?kind=site'
    given([], over, [shop()])
    const { parts } = open(<NewPage />)
    return parts.filter((p) => p.type === 'label' && ['專案', '伺服器', '資料夾', '轉址', '固定回應'].includes(open(p).text) && open(p).parts.some((x) => x.props.type === 'radio')).map((p) => open(p).text + (open(p).find('type', 'radio').checked ? ' 選到' : ''))
  }
  expect(kinds().slice(-5)).toEqual(['專案 選到', '伺服器', '資料夾', '轉址', '固定回應'])
  expect(kinds({ host: { enabled: true, online: false, state: null } })).toEqual(['伺服器 選到', '資料夾', '轉址', '固定回應']) // 沒有背景程式就沒有專案可以選
  fake.search = ''
})

it('填了兩個以上的目標，下面就問怎麼分，只有一個時不問', () => {
  const asks = (over: Partial<Site>, opt = {}) => {
    given([])
    const { parts, text } = open(<SiteForm site={site('portal', over, opt)} />)
    const details = parts.filter((p) => p.type === 'details').map((p) => open(p).text)
    return [text.split('負載平衡').length - 1, details.some((t) => t.includes('負載平衡')), details.some((t) => t.includes('已修改'))]
  }
  const two = ['localhost:1', 'localhost:2']
  const api = rule('/api', { targets: two })
  expect(asks({ targets: ['localhost:1'] })).toEqual([0, false, false])
  expect(asks({ targets: ['localhost:1', ' '] })).toEqual([0, false, false])
  expect(asks({ targets: two }, { balance: 'round_robin' })).toEqual([1, false, false]) // 在外面就看得到，「進階」不用再說改過
  expect(asks({ targets: ['localhost:1'], rules: [api] })).toEqual([1, true, false]) // 只有路徑規則用得到的留在「進階」
})

it('好幾個目標時，比重只有輪流才能填，照順序時才能調順序，停用每一種都有', () => {
  const list = (balance: string, targets = ['localhost:1', 'localhost:2'], shares = {}) => {
    given([], { reach: { 'localhost:1': 'ok', 'localhost:2': 'refused' } })
    const got: object[] = []
    const { parts, text } = open(<ActionFields value={site('a', { targets, shares })} site={site('a', {}, { balance })} errors={{}} onChange={(part) => got.push(part)} />)
    const named = (words: string) => parts.filter((p) => String(p.props['aria-label'] ?? '').includes(words))
    return { got, text, named, checks: parts.filter((p) => p.props.type === 'checkbox') }
  }
  const targets = ['localhost:1', 'localhost:2']
  const turns = list('round_robin')
  expect([turns.named('的比重').length, turns.named('上移').length, turns.checks.length]).toEqual([2, 0, 2])
  expect(turns.text).toContain('正常')
  expect(turns.text).toContain('未執行')
  turns.named('localhost:2 的比重')[0]!.props.onChange({ target: { valueAsNumber: 3 } })
  turns.checks[0]!.props.onChange({ target: { checked: true } })
  expect(turns.got).toEqual([{ targets, shares: { 'localhost:2': { weight: 3, off: false } } }, { targets, shares: { 'localhost:1': { weight: 1, off: true } } }])

  const ordered = list('first')
  expect([ordered.named('的比重').length, ordered.named('上移').length]).toEqual([0, 2])
  expect(ordered.named('上移')[0]!.props.disabled).toBe(true)
  ordered.named('上移')[1]!.props.onClick()
  expect(ordered.got).toEqual([{ targets: ['localhost:2', 'localhost:1'], shares: {} }])

  const one = list('first', ['localhost:1'])
  expect([one.named('移').length, one.checks.length]).toEqual([0, 0]) // 只有一個時跟以前一樣
})

it('「目標」分頁只有好幾個目標的網域才有，可以停用其中一個，最後一個不能關', async () => {
  fake.search = ''
  const two = site('portal', { targets: ['localhost:1', 'localhost:2'], shares: { 'localhost:1': { weight: 3, off: false } }, rules: [rule('/api', { targets: ['localhost:3', 'localhost:4'], shares: { 'localhost:3': { weight: 1, off: true } } })] }, { balance: 'round_robin' })
  given([two, site('one')], { reach: { 'localhost:1': 'ok', 'localhost:2': 'ok', 'localhost:4': 'refused' }, targets: { [two.id]: { 'localhost:1': { active: 2, fails: 0, skipped: false }, 'localhost:2': { active: 0, fails: 3, skipped: true } } } })
  const sent = record()
  const [several, single] = (fake.shared as Shared).own
  const page = open(<Detail item={several!} tab="targets" />)
  expect(open(page.parts.find((p) => p.props.className === 'tabs')!).text).toBe('設定目標連線壓力測試模擬')
  const rows = page.parts.filter((p) => p.type === 'tr').map((p) => [open(p).text, ...open(p).parts.filter((x) => x.type === 'td' && x.props.className === 'num').slice(0, 2).map((x) => x.props.children)])
  const head = ['目標狀態比重處理中最近 1 小時錯誤回應時間動作']
  expect(rows).toEqual([head, ['localhost:1正常3200—停用', 3, 2], ['localhost:2異常，暫時略過1000—停用', 1, 0], head, ['localhost:3已停用1000—啟用', 1, 0], ['localhost:4未執行1000—停用', 1, 0]])
  const buttons = page.parts.filter((p) => p.type === 'button' && ['停用', '啟用'].includes(open(p).text))
  expect(buttons.map((b) => b.props.disabled)).toEqual([false, false, false, true])
  await buttons[1]!.props.onClick()
  await buttons[2]!.props.onClick()
  expect(sent.map((x) => JSON.parse(x.slice(x.indexOf('{'))).site)).toMatchObject([{ shares: { 'localhost:1': { weight: 3 }, 'localhost:2': { off: true } } }, { rules: [{ path: '/api', shares: {} }] }])
  expect(open(open(<Detail item={single!} tab="targets" />).parts.find((p) => p.props.className === 'tabs')!).text).toBe('設定連線壓力測試模擬')
})

it('規則可以加條件，有條件的可以不填路徑，送出的路徑有三種', () => {
  given([])
  const { find, parts, text } = open(<SiteForm site={site('a', { rules: [rule('/', { when: [{ kind: 'method', name: '', op: 'is', value: 'POST' }, { kind: 'header', name: 'X-A', op: 'exists', value: '' }], rewrite: '/v2' })] })} />)
  expect(text).toContain('留空代表整個網域。')
  expect(parts.filter((p) => p.props['aria-label'] === '條件名稱')).toHaveLength(1) // 方法沒有名稱
  expect(parts.filter((p) => p.props['aria-label'] === '條件內容')).toHaveLength(1) // 「有」不用填內容
  expect(parts.filter((p) => p.props['aria-label'] === '比對方式').map((p) => p.props.value)).toEqual(['is', 'exists'])
  expect([find('aria-label', '送出的路徑').value, find('aria-label', '新路徑').value]).toEqual(['replace', '/v2'])
})

it('選專案的清單可以直接新增專案，取消的話原本選的不會變', () => {
  const fields = (over: Partial<AppState> = {}, projects = [shop()]) => {
    given([], over, projects)
    const got: object[] = []
    const { find, parts } = open(<ActionFields value={site('a', { type: 'project', project: 'x', server: 'web' })} site={site('a')} errors={{}} onChange={(part) => got.push(part)} />)
    const choices = parts.filter((p) => p.type === 'option').map((p) => p.props.children)
    return { got, choices, pick: (value: string) => find('className', 'input select ').onChange({ target: { value } }) }
  }
  const { got, choices, pick } = fields()
  expect(choices).toEqual(['選擇專案', 'shop 的 web', 'shop 的 api', '＋ 新增專案'])
  pick('new')
  expect(got).toEqual([])
  pick('["x","api"]')
  expect(got).toEqual([{ project: 'x', server: 'api' }])
  expect(fields({}, []).choices).toContain('＋ 新增專案') // 一個專案都沒有時也能新增
  expect(fields({ host: { enabled: true, online: false, state: null } }).choices).not.toContain('＋ 新增專案')
})

it('固定回應的內容類型用選的，不是常用的那三種才自己填', () => {
  const field = (contentType: string) => {
    given([])
    const got: object[] = []
    const { find, count, parts } = open(<ActionFields value={site('a', { type: 'respond', contentType })} site={site('a')} errors={{}} onChange={(part) => got.push(part)} />)
    const own = count('aria-label', '其他內容類型') === 1 ? find('aria-label', '其他內容類型') : undefined
    return { got, own, select: find('className', 'input select '), choices: parts.filter((p) => p.type === 'option').map((p) => p.props.children) }
  }
  const page = field('text/html; charset=utf-8')
  expect(page.choices).toEqual(['純文字（text/plain）', '網頁（text/html）', 'JSON（application/json）', '其他'])
  expect([page.select.value, page.own]).toEqual(['text/html; charset=utf-8', undefined])
  page.select.onChange({ target: { value: 'application/json' } })
  page.select.onChange({ target: { value: 'other' } })
  expect(page.got).toEqual([{ contentType: 'application/json' }, { contentType: '' }])

  const css = field('text/css') // 以前自己打的
  expect([css.select.value, css.own?.value]).toEqual(['other', 'text/css'])
  css.own!.onChange({ target: { value: 'image/svg+xml' } })
  expect(css.got).toEqual([{ contentType: 'image/svg+xml' }])
})

it('資料夾可以直接填電腦上的位置，沒有背景程式時只能選 sites 裡面的', () => {
  const fields = (over: Partial<AppState> = {}, folder = '') => {
    given([], over)
    return open(<ActionFields value={site('a', { type: 'files', folder })} site={site('a')} errors={{}} onChange={() => {}} />)
  }
  const offline = { host: { enabled: true, online: false, state: null } }
  expect([fields().count('className', 'input mono'), fields().count('className', 'input select ')]).toEqual([1, 0])
  expect([fields(offline).count('className', 'input mono'), fields(offline).count('className', 'input select ')]).toEqual([0, 1])
  expect(fields(offline, 'C:\\work\\docs').find('className', 'input mono').value).toBe('C:\\work\\docs') // 選過的不能變成看不到
})

it('第一次換成資料夾時，先打開「列出檔案」，之後照使用者選的', () => {
  const pick = (over: Partial<Site>) => {
    given([])
    const got: object[] = []
    const { parts } = open(<TypePicker value={site('a', over)} onChange={(part) => got.push(part)} />)
    parts.filter((p) => p.type === 'label' && open(p).text === '資料夾').map((p) => open(p).find('type', 'radio').onChange())
    return got
  }
  expect(pick({})).toEqual([{ type: 'files', browse: true }])
  expect(pick({ folder: 'docs' })).toEqual([{ type: 'files' }])
})

it('新增好的專案直接選起來，送出時不會連外面的網域一起存', async () => {
  given([])
  const sent: string[] = []
  vi.stubGlobal('fetch', async (url: string, { body }: { body: string }) => (sent.push(`${url.replace('/api/', '')} ${body}`), new Response('{"project":"y","server":"web","copy":"main","domain":"blog","new":true}')))
  const did: unknown[] = []
  const { find, count } = open(<NewProjectDialog onClose={() => did.push('關掉')} onAdded={(added) => did.push([added.project, added.server])} />)
  expect([count('data-edit', 'folder'), count('data-edit', 'command')]).toEqual([1, 1])
  const event = { preventDefault: () => did.push('不換頁'), stopPropagation: () => did.push('外面的表單不會送出') }
  await find('className', 'form').onSubmit(event)
  await vi.waitFor(() => expect(did).toEqual(['不換頁', '外面的表單不會送出', ['y', 'web'], '關掉']))
  expect(sent).toEqual(['host/project {"folder":"","command":"","port":0}'])
})

it('只填了 port 的網域，設定裡有地方填資料夾', () => {
  const asks = (over: Partial<Site>, state: Partial<AppState> = {}) => {
    given([], state)
    return open(<SiteForm site={site('iam', over)} />).count('data-edit', 'folder') === 1
  }
  expect(asks({ targets: ['localhost:5816'] })).toBe(true)
  expect(asks({ targets: ['nas:5816'] })).toBe(false)
  expect(asks({ targets: ['localhost:5816', 'localhost:5817'] })).toBe(false)
  expect(asks({ targets: ['localhost:5816'], scheme: 'https' })).toBe(false)
  expect(asks({ targets: ['localhost:5816'] }, { host: { enabled: true, online: false, state: null } })).toBe(false)
  given([])
  const labels = open(<SiteForm site={site('iam', { targets: ['localhost:5816'] })} />).parts.filter((p) => p.type === 'label').map((p) => open(p).text)
  expect([labels.filter((l) => l === '資料夾').length, labels.some((l) => l.startsWith('伺服器的資料夾'))]).toEqual([1, true]) // 「接到哪裡」也有一個「資料夾」，叫一樣的會分不出來
})

it('伺服器只是還沒開時，不會叫使用者改啟動方式。有開但是連不到才說要加什麼', () => {
  const page = (reach: AppState['reach']) => {
    given([site('portal', { targets: ['localhost:1', 'localhost:2'] })], { reach, app: { ...app([]).app, listenHint: '127.0.0.1' } })
    return open(<Detail item={(fake.shared as Shared).own[0]!} tab="settings" />).text
  }
  const closed = page({ 'localhost:1': 'refused', 'localhost:2': 'refused' })
  expect([closed.includes('localhost:1、localhost:2 都沒有回應'), closed.includes('--host')]).toEqual([true, false])
  expect(page({ 'localhost:1': 'ok', 'localhost:2': 'hidden' })).toContain('--host 127.0.0.1')
})

it('網域頁只有設定、連線、壓力測試和模擬，啟動、停止和 log 都在專案裡面', () => {
  fake.search = ''
  given([linked('my-shop')], {}, [shop({ missing: ['web'], copies: [started(copy('main', {}), 'api')] })])
  const [item] = (fake.shared as Shared).own
  const { text, parts, menus, count } = open(<Detail item={item!} tab="settings" />)
  const tabs = parts.find((p) => p.props.className === 'tabs')!
  expect(open(tabs).text).toBe('設定連線壓力測試模擬')
  expect(count('href', '/project/x')).toBe(1)
  for (const word of ['停止', 'log', '環境變數']) expect(text).not.toContain(word)
  expect(text.replaceAll('重新啟動', '')).not.toContain('啟動') // 「等待伺服器重新啟動」是設定
  expect(menus.map((m) => m.label)).toEqual(['暫停網域', '手機預覽', '複製一份', '刪除'])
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
  vi.stubGlobal('fetch', async (url: string, { method, body }: { method: string; body?: string }) => (sent.push([method, url.replace('/api/', ''), body && JSON.stringify(JSON.parse(body))].filter(Boolean).join(' ')), new Response(body && url.endsWith('/sites') ? JSON.stringify({ ...JSON.parse(body).site, id: 'made' }) : '{"started":[],"skipped":[],"waiting":[],"held":[],"kept":[]}')))
  return sent
}

it('每一種網域的設定都是同一頁', () => {
  const parts = (sites: Site[], projects: Project[]) => {
    given(sites, {}, projects)
    const { own, auto } = fake.shared as Shared
    const { parts } = open(<Detail item={[...own, ...auto][0]!} tab="settings" />)
    return parts.filter((p) => p.type === 'h2').map((p) => open(p).text).join()
  }
  const all = [parts([site('iam')], []), parts([linked('my-shop')], [shop()]), parts([], [shop()])] // 只有 port 的、接到專案的、專案自動的
  expect(new Set(all)).toEqual(new Set(['基本,目的地,路徑規則,進階']))
})

it('有「進階」的頁面都先寫「基本」，新增跟修改是同一種版面', () => {
  given([], { edge })
  const plan = { host: 'shop.localhost', path: '/', method: 'GET', clients: 10, time: '10s', count: 0, rate: 0, body: '' }
  const host = { containers: true, containerEvery: '10s', checkEvery: '1s', keepChoice: '30s', stopWait: '10s', logRuns: 5, logSize: '5MB', askAfter: '3s', rememberAfter: '10s', eventSize: '1MB', eventKeep: 3, containerKeep: '30s', containerWait: '10s', reopen: false, login: false, startWait: '2m', copySize: '100MB', buildWait: '30m', lookDepth: 2, searchFrom: 8 }
  const heads = (screen: ReactElement) => open(screen).parts.filter((p) => p.type === 'h2').map((p) => open(p).text).join()
  expect(heads(<SiteForm site={site('')} adding />)).toBe('基本,目的地,路徑規則,進階')
  for (const screen of [<PortForm forward={forward({ id: '' })} />, <PortForm forward={forward({})} />, <AutoSettings draft={host} errors={{}} set={() => {}} />, <BenchForm hosts={['shop.localhost']} start={plan} onStarted={() => {}} />]) expect(heads(screen)).toBe('基本,進階')
})

it('匯出時馬上關掉視窗，在背景下載畫面上這一份', () => {
  given([])
  const done: string[] = []
  Object.assign(fake.shared as Shared, { download: async (path: string, saying: string) => void done.push(path, saying) })
  const dialog = <ExportDialog title="匯出連線記錄" saying="正在匯出連線記錄" path="/api/logs/export" remember="export" formats={[['csv', 'CSV', '']]} query="status=problems" counted masks onClose={() => done.push('關掉')} />
  open(dialog).parts.find((p) => p.type === 'button' && open(p).text === '匯出')!.props.onClick()
  expect(done).toEqual(['關掉', '/api/logs/export?format=csv&status=problems', '正在匯出連線記錄'])
})

const fieldNames = (parts: ReactElement<any>[]) => parts.filter((x) => x.props.className === 'field-name').map((x) => open(x.props.children[0]).text)

it('網域的進階設定不用打開，就看得到每一項裡面有哪些設定', () => {
  given([])
  const folds = open(<SiteForm site={site('iam')} />).parts.filter((p) => p.type === 'details').map((p) => {
    const { parts } = open(p)
    return { title: open(parts.find((x) => x.type === 'summary')!).text, names: fieldNames(parts) }
  })
  expect(folds).toHaveLength(6)
  expect(folds.flatMap(({ title, names }) => names.filter((name) => !title.includes(name)))).toEqual([])
  expect(folds.some(({ title }) => title.includes('自訂 Host'))).toBe(false) // 選了「自訂」才會出現的不用列
})

// 欄位的名稱照 backend/internal/config/validate.go。沒有自己打開的話，存不了又看不到是哪一格
it.each([
  ['password', '登入'], ['username', '登入'], ['authURL', '登入'], ['authHeaders', '登入'], ['authSkip', '登入'], ['authSignIn', '登入'],
  ['cert', '連線'], ['hostHeaderValue', '連線'], ['dialTimeout', '連線'], ['responseTimeout', '連線'], ['streamCloseDelay', '連線'], ['maxBody', '連線'], ['balanceKey', '連線'],
  ['retryAfter', '故障處理'], ['waitFor', '故障處理'], ['maxFails', '故障處理'], ['failStatus', '故障處理'], ['healthPath', '故障處理'], ['healthEvery', '故障處理'], ['healthTimeout', '故障處理'], ['healthStatus', '故障處理'],
  ['corsOrigins', 'CORS 和標頭'], ['requestHeaders[0].name', 'CORS 和標頭'], ['responseHeaders[1].value', 'CORS 和標頭'], ['custom', '自訂指令'],
])('網域的 %s 有錯時，「%s」會自己打開', (field, title) => {
  given([])
  const none = () => {}
  const { parts } = open(<SiteAdvanced site={site('iam', { targets: ['localhost:1'] }, { username: 'amy' })} password="" errors={{ [`options.${field}`]: '錯了' }} onOptions={none} onPassword={none} onPreview={none} />)
  expect(parts.filter((p) => p.type === 'details' && p.props.open).map((p) => open(open(p).parts.find((x) => x.type === 'summary')!).text.startsWith(title))).toEqual([true])
})

it('試情況用的都在「模擬」，打開才看得到細項，不會出現在「設定」', () => {
  given([])
  const [rules, tools] = [['假回應', '取代文字', '自訂錯誤頁'], ['模擬網路', '限制次數', '快取', '複製請求']]
  const page = (opt = {}, all = true) => {
    const { parts } = open(<SiteForm site={site('iam', {}, opt)} tools={all} />)
    return { rules: parts.filter((p) => p.props.className === 'rules').map((p) => open(open(p).parts.find((x) => x.type === 'h3')!).text), names: fieldNames(parts) }
  }
  expect(page()).toEqual({ rules, names: tools })
  expect(page({ limit: true }).names).toEqual(['模擬網路', '限制次數', '次數上限', '計算期間', '計算方式', '限制次數的路徑', '快取', '複製請求'])
  expect(page({}, false).rules).toEqual([])
  expect(page({}, false).names.filter((name) => tools.includes(name))).toEqual([])
})

it('「設定」的「進階」收成幾組，改過幾項寫在旁邊，錯誤寫在那一組裡面', () => {
  const groups = (over: Partial<Settings> = {}, errors: Record<string, string> = {}) => {
    given([])
    const { settings } = (fake.shared as Shared).state!.config!
    return open(<Advanced app={(fake.shared as Shared).state!.app} draft={{ ...settings, ...over }} errors={errors} set={() => {}} />).parts.filter((p) => p.type === 'details').map((p) => ({ title: open(open(p).parts.find((x) => x.type === 'summary')!).text, text: open(p).text }))
  }
  expect(groups().map(({ title }) => title.includes('已修改'))).toEqual(Array(8).fill(false))
  expect(groups({ statsDays: 60, logKeep: 9 }).flatMap(({ title }) => title.match(/^.*已修改 ?2 ?項/) ?? [])).toEqual([expect.stringMatching(/^記錄檔/)])
  expect(groups({}, { 'settings.benchTime': '時間格式不對' }).filter(({ text }) => text.includes('時間格式不對')).map(({ title }) => title.slice(0, 4))).toEqual(['壓力測試'])
})

it('伺服器 log 的設定跟其他的記錄放在一起，背景程式沒開時不列出來', () => {
  given([])
  const { app, config } = (fake.shared as Shared).state!
  const draft = { logRuns: 5, logSize: '5MB' } as HostSettings
  const logs = (host: boolean, errors: Record<string, string> = {}) => {
    const group = open(<Advanced app={app} draft={config!.settings} errors={errors} set={() => {}} host={host ? { draft, errors, set: () => {} } : undefined} />).parts.find((p) => p.type === 'details' && open(p).text.startsWith('記錄檔'))!
    return { text: open(group).text, open: group.props.open }
  }
  expect([logs(true).text.includes('伺服器 log 保留次數'), logs(false).text.includes('伺服器 log 保留次數')]).toEqual([true, false])
  expect([logs(true).open, logs(true, { 'host.logSize': '必須介於 100 KB 到 1 GB' }).open]).toEqual([false, true]) // 有錯要自己打開
})

it('有錯的欄位在另一個分頁時，說是哪一個分頁的什麼', () => {
  const mock = { 'options.mocks[0].body': '內容過大' }
  expect(withHidden(mock, false).other).toBe('「模擬」分頁有欄位需要修改：內容過大')
  expect(withHidden(mock, true)).toBe(mock)
  expect(withHidden({ domains: '重複了' }, true).other).toBe('「設定」分頁有欄位需要修改：重複了')
  expect(withHidden({ 'options.dialTimeout': '格式不對' }, false).other).toBeUndefined()
  expect(withHidden({ other: '連不到' }, true).other).toBe('連不到')
})

it('PHP 網站要填 PHP-FPM、資料夾和 PHP 看到的資料夾，第一次選時先填好平常的 port', () => {
  given([])
  expect(turnInto({ ...site('shop'), targets: [''] }, 'php')).toEqual({ type: 'php', targets: ['localhost:9000'] })
  expect(turnInto({ ...site('shop'), targets: ['localhost:9001'] }, 'php')).toEqual({ type: 'php' })
  const php = site('shop', { type: 'php', targets: ['localhost:9000'], folder: 'C:\\work\\shop' })
  const { parts } = open(<ActionFields value={php} site={php} errors={{ phpRoot: '要寫完整的位置' }} onChange={() => {}} />)
  const names = parts.filter((x) => x.props.className === 'field-name').map((x) => open(x.props.children[0]).text)
  expect(names).toEqual(['目標', '資料夾', 'PHP 端的資料夾路徑'])
  expect(describeAction(php)).toBe('PHP localhost:9000')
})

it('假回應、取代文字和自訂錯誤頁是同一種清單：一條一列，看得到摘要，有錯的寫在那一條下面', () => {
  const rowsOf = (list: ReactElement) => open(list).parts.filter((p) => p.type === 'tr').slice(1).map((p) => open(p).parts.filter((x) => x.type === 'td').map((x) => open(x).text).slice(1, -1))
  const filter = { options: { ...options, replace: [{ off: false, from: 'a', to: 'b', regex: true }] }, errors: {}, onChange: () => {} }
  expect(rowsOf(<ReplaceFields {...filter} />)).toEqual([['a', 'b', '正規表示式']])
  expect(rowsOf(<MockList values={[{ off: false, method: 'GET', path: '/api', status: 200, headers: [], body: '{}', base64: false, delay: '' }]} errors={{}} onChange={() => {}} />)).toEqual([['GET /api', '200', '2 B']])

  const changed: ErrorPage[][] = []
  const values = [{ off: false, status: '404', path: '/404.html', body: '' }, { off: true, status: '5xx', path: '', body: '<b>' }]
  const pages = <ErrorPages values={values} errors={{ 'options.errorPages[1].body': '內容過大' }} onChange={(next) => changed.push(next)} />
  expect(rowsOf(pages)).toEqual([['404', '網站頁面 /404.html'], ['5xx內容過大', '自訂 HTML 3 B']])
  const { parts, find } = open(pages)
  const boxes = parts.filter((p) => p.props.type === 'checkbox')
  expect(boxes.map((p) => [p.props.checked, p.props['aria-invalid']])).toEqual([[true, undefined], [false, true]])
  boxes[1]!.props.onChange({ target: { checked: true } })
  find('aria-label', '刪除 404').onClick()
  expect(changed).toEqual([[values[0], { ...values[1], off: false }], [values[1]]])
})

const submitted = { preventDefault: () => {}, stopPropagation: () => {} }
const never = '0001-01-01T00:00:00Z'
const captured = (over: Partial<CaptureDetail> = {}): CaptureDetail => ({
  uuid: 'u1', of: 'site:s-shop', time: '2026-12-29T04:00:00.022Z', started: '2026-12-29T04:00:00Z', ended: '2026-12-29T04:00:00.022Z', method: 'POST', host: 'shop.localhost', uri: '/api/cart?a=1', status: 500, millis: 22, wait: 20, size: 9, type: 'application/json', target: 'localhost:5173',
  broken: '', replay: false, messages: 0, proto: 'HTTP/2.0', tls: 'tls1.3', ip: '127.0.0.1', trailers: null, origin: null, mock: null, network: null, cache: '', mirror: null, replaced: 0,
  requestHeaders: [{ name: 'Host', value: 'shop.localhost', secret: false }, { name: 'Cookie', value: 'sid=secret', secret: true }, { name: 'X-A', value: '1', secret: false }], responseHeaders: [{ name: 'Content-Type', value: 'application/json', secret: false }],
  request: { type: 'application/json', encoding: '', size: 2, kept: 2 }, response: { type: 'application/json', encoding: '', size: 9, kept: 9 }, ...over,
})
const written = (text: string) => new TextEncoder().encode(text)

it('在「連線」按「記錄完整內容」，專案頁記整個專案。開著時寫還剩多久', async () => {
  const until = new Date(Date.now() + 58 * 60_000).toISOString()
  const bar = (screen: () => ReactElement, watching: AppState['watching'] = {}) => {
    given([linked('my-shop'), site('blog')], { watching }, [shop()])
    const sent = record()
    const { text, parts } = open(screen())
    return { text, sent, button: parts.find((p) => String(p.props.className).includes('record') && p.type === 'button')!.props }
  }
  const project = () => <ProjectDetail group={(fake.shared as Shared).groups[0]!} tab="requests" />
  const domain = () => <Detail item={(fake.shared as Shared).loose[0]!} tab="requests" />
  fake.captures = []
  const off = bar(project)
  expect([off.button['aria-pressed'], off.button.title.includes('1 小時後自動停止')]).toEqual([false, true])
  await off.button.onClick()
  expect(off.sent).toEqual(['POST captures/watch {"of":["site:s-my-shop","project:x"],"on":true}'])

  fake.captures = [captured({ of: 'project:x' })]
  const since = new Date(Date.now() - 3 * 3_600_000).toISOString()
  const on = bar(project, { 'site:s-my-shop': { since, until }, 'project:x': { since, until } })
  expect([on.button['aria-pressed'], on.text.includes('剩 58 分鐘')]).toEqual([true, true])
  const always = bar(project, { 'site:s-my-shop': { since }, 'project:x': { since } })
  expect([always.button['aria-pressed'], always.text.includes('已錄 3 小時')]).toEqual([true, true])
  const other = bar(domain, { 'project:x': { since, until } })
  expect(other.button['aria-pressed']).toBe(false)
  await other.button.onClick()
  expect(other.sent).toEqual(['POST captures/watch {"of":["site:s-blog"],"on":true}'])
  fake.captures = []
})

it('每一列都打得開，進行中的在最上面，不是伺服器回答的看得出來', () => {
  given([site('shop')])
  const line = (id: number, uuid?: string, by?: 'cache') => ({ id, uuid, by, time: '2026-12-29T04:00:00.022Z', host: 'shop.localhost', method: 'POST', uri: `/${id}`, status: 200, millis: 3, size: 1 })
  fake.logged = [line(2, 'u1', 'cache'), line(1)]
  fake.captures = [captured({ uuid: 'run', time: '2026-12-29T04:00:00Z', ended: never, status: 0, uri: '/events', messages: 3 }), captured(), captured({ uuid: 'u2', uri: '/again', replay: true, broken: 'broken', time: '2026-12-29T03:00:00Z' })]
  const { parts } = open(<Requests scope={{ items: (fake.shared as Shared).own }} />)
  const rows = parts.filter((p) => p.type === 'tr').slice(1).map((p) => open(p))
  const texts = (r: ReturnType<typeof open>, className: string) => r.parts.filter((p) => p.props.className === className).map((p) => open(p).text).join()
  expect(rows.map((r) => ['chip', 'code'].map((name) => texts(r, name)))).toEqual([['3 則訊息', '進行中'], ['快取', '200'], ['', '200'], ['重送,未完成', '500']])
  expect(rows.map((r) => r.count('className', 'row-open'))).toEqual([1, 1, 1, 1])
  Object.assign(fake, { logged: [], captures: [] })
})

it('比連線記錄還舊的也算在總數裡。停止記錄時寫出原因', () => {
  given([site('shop')])
  fake.captures = [captured({ uuid: 'u2', uri: '/again', replay: true, broken: 'stopped' })]
  const say = (beyond: typeof fake.beyond) => {
    fake.beyond = beyond
    return open(<Requests scope={{ items: (fake.shared as Shared).own }} />).text
  }
  expect(say({})).toContain('共 1 筆')
  expect(say({})).not.toContain('已停止記錄')
  expect(say({ older: 1234 })).toContain('已顯示 1 筆，共 1,235 筆')
  expect(say({ older: 1234, more: true })).toContain('已顯示 1 筆，共 1,235 筆以上')
  expect(say({ stopped: '磁碟空間不足' })).toContain('已停止記錄完整內容：磁碟空間不足')
  expect(say({})).toContain('未完成')
  Object.assign(fake, { captures: [], beyond: {} })
})

it('保存時間填數字再選單位，也可以選不刪除', () => {
  const field = (value: string) => {
    const set: string[] = []
    const { parts } = open(<Amount value={value} units={['m', 'h', 'd']} none="不刪除" onChange={(v) => set.push(v)} />)
    const [number, unit] = [parts.find((p) => p.type === 'input'), parts.find((p) => p.type === 'select')!]
    return { set, number, unit, shown: [number?.props.value, unit.props.value] }
  }
  expect(['7d', '30m', '12h', '', '1h30m', '48h', 'd'].map((v) => field(v).shown)).toEqual([[7, 'd'], [30, 'm'], [12, 'h'], [undefined, ''], [90, 'm'], [48, 'h'], ['', 'd']])
  const days = field('7d')
  days.number!.props.onChange({ target: { valueAsNumber: 3 } })
  days.number!.props.onChange({ target: { valueAsNumber: NaN } })
  days.unit.props.onChange({ target: { value: 'h' } })
  days.unit.props.onChange({ target: { value: '' } })
  expect(days.set).toEqual(['3d', 'd', '7h', ''])
  const never = field('')
  never.unit.props.onChange({ target: { value: 'd' } })
  never.unit.props.onChange({ target: { value: 'm' } })
  expect(never.set).toEqual(['7d', '30m'])
  expect(open(<Amount value="7d" units={['m', 'h', 'd']} none="不刪除" onChange={() => {}} />).text).toBe('不刪除分鐘小時天')
})

it('大小也是填數字再選單位，留空是用預設的', () => {
  const field = (value: string, rest: Partial<Parameters<typeof Amount>[0]> = {}) => {
    const set: string[] = []
    const { parts } = open(<Amount value={value} units={['KB', 'MB']} {...rest} onChange={(v) => set.push(v)} />)
    const [number, unit] = [parts.find((p) => p.type === 'input'), parts.find((p) => p.type === 'select')!]
    return { set, number, unit, shown: [number?.props.value, number?.props.placeholder, unit.props.value] }
  }
  expect(field('512KB').shown).toEqual([512, undefined, 'KB'])
  expect(field('', { usual: '5MB' }).shown).toEqual(['', '5', 'MB'])
  expect(field('0', { none: '不提醒', off: '0', usual: '5MB' }).shown).toEqual([undefined, undefined, ''])
  const blank = field('512KB', { usual: '5MB' })
  blank.number!.props.onChange({ target: { valueAsNumber: NaN } })
  expect(blank.set).toEqual(['']) // 留空，存檔時換成預設的
  const must = field('512KB')
  must.number!.props.onChange({ target: { valueAsNumber: NaN } })
  expect(must.set).toEqual(['KB']) // 一定要填，後端會說
  const off = field('0', { none: '不提醒', off: '0', usual: '5MB' })
  off.unit.props.onChange({ target: { value: 'MB' } })
  off.unit.props.onChange({ target: { value: '' } })
  expect(off.set).toEqual(['5MB', '0'])
})

it('詳細只列有發生的事，沒有接到伺服器的說是誰回答的，模擬網路、複製請求、跟原本比都看得懂', () => {
  given([])
  const say = (over: Partial<CaptureDetail>) => {
    const detail = captured(over)
    const { parts } = open(<Facts request={rowOf(detail)} detail={detail} />)
    const facts = parts.filter((p) => ['dt', 'dd'].includes(p.type as string)).map((p) => open(p).text.trim())
    return Object.fromEntries(facts.flatMap((name, i) => (i % 2 === 0 ? [[name, facts[i + 1]]] : [])))
  }
  expect(say({})).toMatchObject({ 狀態: '500 伺服器錯誤', 目的地: 'localhost:5173', 回應時間: '22 ms開始回應 20 ms傳輸完成 2 ms', '來源 IP': '這台電腦' })
  expect(Object.keys(say({}))).not.toEqual(expect.arrayContaining(['模擬網路']))
  expect(say({ target: undefined, by: 'mock', mock: { method: '', path: '/api/*' }, network: { delay: 562, failed: false }, mirror: { target: 'localhost:6000', status: 201, millis: 12, size: 1, error: '', done: true }, replaced: 2 })).toMatchObject({
    目的地: '假回應 /api/*，未送到伺服器', 模擬網路: '延遲 562 ms', 複製請求: 'localhost:6000：201，12 ms', 取代文字: '取代 2 處',
  })
  expect(say({ target: undefined, by: 'limit', status: 429 }).目的地).toBe('限制次數，未送到伺服器')
  expect(say({ status: 0, broken: 'dropped', network: { delay: 5, failed: true } })).toMatchObject({ 狀態: '中斷', 錯誤原因: '模擬網路中斷連線', 模擬網路: '延遲 5 ms 後失敗' })
  const running = say({ ended: never, status: 0, millis: 0, target: undefined })
  expect([running.狀態, running.回應時間, running.錯誤原因, running.目的地]).toEqual(['進行中', undefined, undefined, undefined])
  expect(say({ origin: { uuid: 'u0', edited: false, status: 200, millis: 3, size: 1, same: false } }).與原請求比較).toBe('內容不同，原為 200，3 ms 檢視原請求')
})

it('沒有記下內容的，直接在那裡就能打開「記錄完整內容」。已經在記的不用再按', async () => {
  const note = (host: string, watching: AppState['watching'] = {}) => {
    given([linked('my-shop'), site('blog')], { watching }, [shop()])
    const sent = record()
    return { sent, ...open(<NotKept host={host} />) }
  }
  const project = note('shop.localhost')
  expect(project.text).toContain('這筆連線未記錄標頭和內容。')
  await project.find('type', 'button').onClick()
  expect(project.sent).toEqual(['POST captures/watch {"of":["site:s-my-shop","project:x"],"on":true}'])
  const later = new Date(Date.now() + 60_000).toISOString()
  const blog = note('blog.localhost', { 'site:s-blog': { since: later, until: later } })
  expect([blog.text, blog.count('type', 'button')]).toEqual(['這筆連線未記錄標頭和內容。正在記錄，請再操作一次。', 0])
  expect(note('gone.localhost').text).toBe('') // 已經刪掉的網域沒有地方可以打開
})

it('登入用的標頭先遮起來，內容照類型顯示', () => {
  given([])
  const headers = open(<HeaderTable title="請求" lines={captured().requestHeaders} changed="還會改" />)
  expect([headers.text.includes('sid=secret'), headers.text.includes('••••••'), headers.count('aria-label', '顯示 Cookie'), headers.text.includes('還會改')]).toEqual([false, true, 1, true])
  expect(changedAfter(site('a', {}, { cors: true, requestHeaders: [{ op: 'set', name: 'X-A', value: '1' }], responseHeaders: [{ op: 'remove', name: 'X-B', value: '' }] }))).toBe('傳回瀏覽器前，會依網域設定修改 X-B、Access-Control-Allow-Origin。') // 送給伺服器的在記下來之前就加好了
  expect(changedAfter(site('a'))).toBeUndefined()
  const view = (type: string, bytes: Uint8Array | null | undefined, over = {}) => open(<ContentView id="u1" part="response" label="回應的內容" info={{ type, encoding: '', size: 9, kept: 9, ...over }} content={bytes} />)
  expect(view('application/json', written('{"a":1}')).find('aria-label', '回應的內容').children).toBe('{\n  "a": 1\n}')
  expect(view('image/png', new Uint8Array([1, 0])).find('alt', '回應的內容').src).toBe('/api/captures/u1/response')
  expect(view('application/x-www-form-urlencoded', written('a=1')).parts.filter((p) => p.type === 'td').map((p) => open(p).text)).toEqual(['a', '1'])
  expect(view('text/html', written('x'), { encoding: 'br' }).text).toContain('無法解開 br 壓縮的內容')
  expect(view('text/plain', written('x'), { size: 600_000, kept: 512_000 }).text).toContain('僅記錄前 512 KB')
  expect(view('', undefined, { size: 0 }).text).toContain('無內容')
  expect(view('application/zip', new Uint8Array([1, 0])).find('href', '/api/captures/u1/response?download').download).toBe(true)
})

it('沒有在記、內容不完整、WebSocket 都不能直接再送，固定接到某個分支的不能存假回應', async () => {
  const at = (over: Partial<CaptureDetail> = {}, watching: AppState['watching'] = { 'site:s-shop': { since: '2026-12-29T00:00:00Z', until: '2099-01-01T00:00:00Z' } }) => {
    given([site('shop')], { watching }, [project({ name: 'cart' })])
    const page = open(<Actions detail={captured(over)} asked={written('{}')} replied={written('{}')} onOpen={() => {}} />)
    const able = page.parts.filter((p) => p.type === 'button' && !p.props.disabled).map((p) => open(p).text)
    return { ...page, able }
  }
  expect(at().able).toEqual(['重新送出', '編輯後重送', '存成假回應'])
  expect(at({}, {}).able).toEqual(['存成假回應'])
  expect(at({}, {}).text).toContain('必須先開啟「記錄完整內容」才能重送')
  expect(at({ request: { type: '', encoding: '', size: 9, kept: 2 } }).able).toEqual(['編輯後重送', '存成假回應'])
  expect(at({ ended: never }).able).toEqual([])
  expect(at({ status: 101 }).able).toEqual([])
  expect(at({ host: 'cart-fix-cart.localhost', of: 'site:s-shop' }).text).toContain('無法儲存假回應')
  expect(open(<CopyAs detail={captured()} asked={written('{}')} />).menus.map((m) => m.label)).toEqual(['curl（bash）', 'curl（cmd）', 'PowerShell 7', 'fetch'])
  const sent = record()
  await at().parts.find((p) => p.type === 'button')!.props.onClick()
  expect(sent).toEqual([]) // given 換過一次，記到的是新的那一個
})

it('編輯後重送：遮起來的標頭沒有改就用原本的，沒有改的內容不用再送一次', async () => {
  given([site('shop')])
  const sent = record()
  const did: unknown[] = []
  const { find, text } = open(<ReplayDialog detail={captured()} content={written('{}')} onSent={async (id) => void did.push(id)} onClose={() => did.push('關掉')} />)
  expect([text.includes('sid=secret'), find('value', '••••••') !== undefined, find('value', '/api/cart?a=1') !== undefined]).toEqual([false, true, true])
  vi.stubGlobal('fetch', async (url: string, { body }: { body: string }) => (sent.push(`${url} ${body}`), new Response('{"uuid":"u9"}')))
  await find('className', 'form').onSubmit(submitted)
  await vi.waitFor(() => expect(did).toEqual(['u9', '關掉']))
  expect(sent).toEqual(['/api/captures/u1/replay {"change":{"method":"POST","uri":"/api/cart?a=1","headers":[{"name":"Cookie","value":"sid=secret"},{"name":"X-A","value":"1"}],"body":null}}'])
})

it('存成假回應放在最前面，專案自動的網域會先存成一筆', async () => {
  const old = { off: false, method: '', path: '/old', status: 200, headers: [], body: '', base64: false, delay: '' }
  const save = async (home: Site) => {
    const told = given([site('shop', {}, { mocks: [old] })])
    const sent = record()
    const { find } = open(<SaveMock detail={captured()} content={written('{"a":1}')} home={home} onClose={() => {}} />)
    await find('className', 'form').onSubmit(submitted)
    await vi.waitFor(() => expect(told).toEqual(['ok']))
    const [method, url, ...body] = sent[0]!.split(' ')
    return [method, url, JSON.parse(body.join(' ')).site.options.mocks.map((m: { method: string; path: string; body: string }) => `${m.method} ${m.path} ${m.body}`)]
  }
  expect(await save(site('shop', {}, { mocks: [old] }))).toEqual(['PUT', 'sites/s-shop', ['POST /api/cart {"a":1}', ' /old ']])
  expect(await save({ ...site('cart'), id: '' })).toEqual(['POST', 'sites', ['POST /api/cart {"a":1}']])
})

it('假回應、模擬網路這些開著時，寫在標題下面，按了去設定', () => {
  const mock = { off: false, method: 'GET', path: '/a', status: 200, headers: [], body: '', base64: false, delay: '' }
  given([linked('my-shop', 'web', { options: { ...options, network: true, mocks: [mock, { ...mock, off: true }] } }), site('blog')], {}, [shop()])
  const chips = (screen: ReactElement) => open(screen).parts.filter((p) => p.type === 'a' && p.props.className === 'chip').map((p) => `${open(p).text} ${p.props.href}`)
  const { groups, loose } = fake.shared as Shared
  const want = ['模擬網路中 /site/s-my-shop/try', '1 個假回應 /site/s-my-shop/try']
  expect(chips(<ProjectDetail group={groups[0]!} tab="status" />)).toEqual(want)
  expect(chips(<Detail item={groups[0]!.domains[0]!} tab="requests" />)).toEqual(want)
  expect(chips(<Detail item={loose[0]!} tab="settings" />)).toEqual([])
})

it('模擬網路打開時先套用一個現成的，關掉會留著填過的。藏起來的欄位有錯時要看得到', () => {
  given([])
  const fields = (over: Partial<typeof options> = {}, errors = {}) => {
    const got: object[] = []
    const { text, find, parts } = open(<NetworkFields options={{ ...options, ...over }} errors={errors} onChange={(part) => got.push(part)} />)
    return { got, text, find, names: parts.filter((p) => p.props.className === 'field-name').map((p) => open(p.props.children[0]).text) }
  }
  const off = fields()
  expect(off.names).toEqual(['模擬網路'])
  off.find('type', 'checkbox').onChange({ target: { checked: true } })
  const kept = fields({ networkDelay: '3s' })
  kept.find('type', 'checkbox').onChange({ target: { checked: true } })
  expect([off.got, kept.got]).toEqual([[{ network: true, networkDelay: '562.5ms', networkDownload: '180KB', networkUpload: '84.375KB' }], [{ network: true }]])
  const on = fields({ network: true, networkDelay: '2s', networkDownload: '50KB', networkUpload: '50KB', networkFailStatus: 418 })
  expect([on.find('value', '3G') !== undefined, on.text.includes('回應 418')]).toEqual([true, true])
  expect(fields({}, { 'options.networkDelay': '時間格式不對' }).text).toContain('時間格式不對')
})

it('什麼都沒改就不會送出去，自動的網域不會多存一筆', async () => {
  const save = async (sites: Site[], change: (page: ReturnType<typeof open>) => void) => {
    given(sites, {}, [shop()])
    const sent = record()
    const { own, auto } = fake.shared as Shared
    const page = open(<Detail item={[...own, ...auto][0]!} tab="settings" />)
    change(page)
    await page.find('className', 'form').onSubmit(submitted)
    return sent
  }
  // 沒有真的瀏覽器時草稿不會變，只看沒有改的不會多送
  expect(await save([linked('my-shop')], () => {})).toEqual([])
  expect(await save([], () => {})).toEqual([])
})

const inside = (tab: 'status' | 'settings' = 'status') => open(<ProjectDetail group={(fake.shared as Shared).groups[0]!} tab={tab} />)

it('專案裡面一個分支一列，寫哪些網址會打開它', () => {
  const one = { servers: [web], now: 'fix-cart', picked: true }
  given([], {}, [shop({ ...one, copies: [copy('main', { web: [55311] }), started(copy('fix-cart', {}), 'web')] })])
  const { text, count, parts, find } = inside()
  for (const word of ['C:\\work\\shop', '主資料夾git 分支：develop', 'fix-cart使用中git 分支：fix/cart']) expect(text).toContain(word)
  expect(['http://localhost:3000', 'https://shop-main.localhost', 'https://shop-fix-cart.localhost'].filter((url) => count('href', url) !== 1)).toEqual([])
  expect(open(<li>{find('data-used', true as never).children}</li>).text).toContain('shop.localhostlocalhost:3000')
  const links = parts.filter((p) => p.type === 'a' && open(p).text.includes('localhost'))
  expect(links.map((a) => open(a).parts.filter((p) => p.type === Globe).length)).toEqual(links.map(() => 1)) // 每個網址前面都有小地球
  // 打開、更多操作、改用這個分支、兩個停止
  const controls = parts.filter((p) => p.type === 'button' || (p.type === 'a' && `${p.props.className}`.includes('btn')))
  expect(controls).toHaveLength(5)
  expect(['改用這個分支：主資料夾', '停止主資料夾', '停止 fix-cart'].filter((name) => count('aria-label', name) !== 1)).toEqual([])
  expect(text).not.toContain('執行中') // 圓點和按鈕就看得出來
  expect(open(<>{parts.filter((p) => p.props.className === 'sr-only')}</>).text).toBe('使用中') // 底色看不到的人，用聽的
})

it('分支名稱跟資料夾的名稱一樣也會寫出來，不知道的時候不寫', () => {
  const folders = [{ key: 'main', title: '主資料夾', branch: '' }, { key: 'hotfix', title: 'hotfix', branch: 'hotfix' }]
  given([], {}, [shop({ servers: [web], folders })])
  expect(inside().text.split('git 分支：')).toHaveLength(2)
  expect(inside().text).toContain('hotfixgit 分支：hotfix')
})

it('啟動分支不會搶走別的分支的網址，都沒有在跑才會順便改用', async () => {
  const start = async (over: Partial<Project>) => {
    given([], {}, [shop({ servers: [web], ...over })])
    const sent = record()
    await inside().find('aria-label', '啟動 fix-cart').onClick()
    return sent
  }
  expect(await start({})).toEqual(['POST host/start {"project":"x","copy":"fix-cart","use":true}'])
  expect(await start({ copies: [copy('main', { web: [3000] })] })).toEqual(['POST host/start {"project":"x","copy":"fix-cart","use":false}'])
  expect(await start({ copies: [started(copy('main', {}), 'web', 'stopping')] })).toEqual(['POST host/start {"project":"x","copy":"fix-cart","use":true}'])
})

it('有好幾個伺服器時，在跑的分支下面各有自己的網址和按鈕', async () => {
  given([], {}, [shop({ copies: [started(copy('main', {}), 'api')] })])
  const sent = record()
  const { count, find, menus } = inside()
  expect(['停止主資料夾', '停止 api', '啟動 web', '啟動 fix-cart'].filter((name) => count('aria-label', name) !== 1)).toEqual([])
  expect(['停止 api', '啟動 web'].map((name) => open(<>{find('aria-label', name).children}</>).text)).toEqual(['停止', '啟動']) // 都看得到字
  expect(menus.map((m) => m.label).filter((m) => m.startsWith('只啟動'))).toEqual(['只啟動 web', '只啟動 api']) // 沒在跑的分支收成一列
  await find('aria-label', '停止 api').onClick()
  await find('aria-label', '啟動 web').onClick()
  expect(sent).toEqual(['POST host/stop {"project":"x","copy":"main","servers":["api"],"ours":true}', 'POST host/start {"project":"x","copy":"main","servers":["web"],"use":false}'])
})

it('沒在跑的分支啟動失敗時，寫在那一列，按鈕不會出現兩次', () => {
  const failed = { job: 'j', copy: 'fix-cart', title: 'fix-cart', path: 'web', ran: false, code: 1, lines: [], log: true, fix: '' as const }
  given([], {}, [shop({ copies: [started(copy('main', {}), 'web')], failures: [failed] })])
  const { text, count } = inside()
  expect([text.includes('web 啟動失敗'), count('aria-label', '啟動 fix-cart'), count('aria-label', '啟動 web')]).toEqual([true, 1, 0])
})

it('改用別台主機的，另外一列寫是哪一台，可以改回來', async () => {
  given([], {}, [shop({ servers: [{ ...web, remote: 'https://test.example.com', away: true }] })])
  const sent = record()
  const { text, find, menus } = inside()
  expect(text).toContain('test.example.com')
  expect(menus.some((m) => m.label.includes('test.example.com'))).toBe(false) // 旁邊就有「改回這台電腦」
  await find('aria-label', '改用這台電腦').onClick()
  expect(JSON.parse(sent[0]!.replace('PUT host/project ', '')).servers[0].away).toBe(false)
})

it('猜不出怎麼啟動的，說明是哪一個、帶去填啟動指令，每個分支的「啟動」照樣在', () => {
  given([], {}, [shop({ guesses: { web: 'npm run dev', api: '' }, missing: ['web', 'api'] })])
  const { count, text } = inside()
  expect(text).toContain('尚未設定 api 的啟動指令')
  expect([count('href', '/project/x/settings?edit=command'), count('aria-label', '啟動主資料夾'), count('aria-label', '啟動 fix-cart'), count('aria-label', '啟動 api')]).toEqual([1, 1, 1, 1])
  given([], {}, [shop({ guesses: { web: '', api: '' }, copies: [copy('main', { web: [3000], api: [5000] })] })])
  expect(inside().text).not.toContain('還不知道怎麼啟動') // 已經從別的地方開好了
})

it('好幾個伺服器猜不出怎麼啟動時，標題寫幾個，下面一個一個列', () => {
  given([], {}, [shop({ guesses: { web: '', api: '' }, missing: ['web', 'api'] })])
  const { text, parts } = inside()
  const names = parts.find((p) => p.props.className === 'names')!
  expect([text.includes('2 個伺服器尚未設定啟動指令。'), open(names).text]).toEqual([true, 'webapi'])
})

it('不是每天會按的，在專案的「更多操作」和「設定」', () => {
  given([linked('my-shop')], {}, [shop({ copies: [started(copy('main', {}), 'web')], servers: [{ ...web, remote: 'https://test.example.com' }, api] })])
  expect(inside().menus.map((m) => m.label).slice(0, 8)).toEqual(['暫停網域', '複製網址', '重新啟動', 'web 改用 test.example.com', '手機預覽', '開啟主資料夾', '開啟 fix-cart 的資料夾', '刪除'])
  const { count } = inside('settings')
  expect(['/site/s-my-shop', '/new?project=x', '/new?add=x'].filter((to) => count('href', to) !== 1)).toEqual([])
  expect(['刪除 web', '刪除 api'].filter((name) => count('aria-label', name) !== 1)).toEqual([])
  given([], {}, [shop({ servers: [web] })])
  expect(inside('settings').count('aria-label', '刪除伺服器')).toBe(0) // 只有一個時，刪除整個專案就好
})

it('專案的設定分成基本、開發時、伺服器、網域四塊', () => {
  const page = (servers: Project['servers']) => {
    given([linked('my-shop', servers[0]!.path)], {}, [shop({ servers })])
    const { parts, text } = inside('settings')
    const titles = (type: string) => parts.filter((p) => p.type === type).map((p) => open(p).text.trim())
    return { blocks: titles('h2'), servers: titles('h3'), folders: text.split('C:\\work\\shop').length - 1 }
  }
  expect(page([web, api])).toEqual({ blocks: ['基本', '開發時', '伺服器', '網域'], servers: ['web', 'api'], folders: 1 }) // 資料夾寫在標題下面，設定裡不用再寫一次
  expect(page([{ ...api, path: 'src/Shop.Api' }])).toEqual({ blocks: ['基本', '開發時', '伺服器 src/Shop.Api', '網域'], servers: [], folders: 1 })
})

it('專案的環境變數和別台主機收在每個伺服器的「進階」裡，旁邊寫裡面有什麼、填過幾項', () => {
  const folds = (servers: Project['servers']) => {
    given([], {}, [shop({ servers })])
    return inside('settings').parts.filter((p) => p.type === 'details').map((p) => {
      const { parts } = open(p)
      return [open(parts.find((x) => x.type === 'summary')!).text, ...parts.filter((x) => x.props.className === 'field-name').map((x) => open(x.props.children[0]).text)]
    })
  }
  expect(folds([web, { ...api, env: 'A=1', remote: 'https://test.example.com' }])).toEqual([
    ['進階環境變數、其他主機的網址', '環境變數', '其他主機的網址'],
    ['進階已修改 2 項環境變數、其他主機的網址', '環境變數', '其他主機的網址'],
  ])
})

it('「自動轉址到 https」放在用專案網域的那個伺服器的 port 下面，沒有這種伺服器就不出現', () => {
  const rows = (servers: Project['servers']) => {
    given([], {}, [shop({ servers })])
    return inside('settings').parts.filter((p) => p.props.className === 'field').map((p) => open(p).text).filter((row) => row.includes('轉址到 https 網域'))
  }
  const [row, ...more] = rows([api, web])
  expect([row!.includes('固定 port'), row!.includes('http://localhost:3000'), more]).toEqual([true, true, []])
  expect(rows([api])).toEqual([])
})

it('每一格都有名稱，說明和錯誤也連得到，用聽的也知道在設定什麼', () => {
  const lost = (screen: ReactElement) => {
    const { parts } = open(screen)
    const ids = new Set(parts.map((p) => p.props.id))
    const named = new Set(parts.filter((p) => p.type === 'label').map((p) => p.props.htmlFor))
    const about = (p: ReactElement<any>) => ['aria-labelledby', 'aria-describedby'].flatMap((name) => p.props[name]?.split(' ') ?? [])
    const boxes = parts.filter((p) => ['input', 'select', 'textarea'].includes(p.type as string) && p.props.type !== 'radio') // 圓鈕直接包在名稱裡面
    expect(boxes.length).toBeGreaterThan(0)
    return [...boxes.filter((p) => !named.has(p.props.id) && !p.props['aria-label']), ...parts.filter((p) => about(p).some((id) => !ids.has(id)))]
  }
  const mock = { off: false, method: 'GET', path: '/a', status: 200, headers: [{ name: 'X-A', value: '1' }], body: '', base64: false, delay: '' }
  const filters = { mocks: [mock], network: true, limit: true, limitBy: 'header' as const, cache: true, mirror: true, replace: [{ off: false, from: 'a', to: 'b', regex: true }] }
  const full = site('iam', { targets: ['localhost:1', 'localhost:2'], rules: [rule('/api', { stripPrefix: true, when: [{ kind: 'header', name: 'X-A', op: 'is', value: '1' }] }), rule('/b', { rewrite: '/c' })] }, { cors: true, username: 'dev', hostHeader: 'custom', requestHeaders: [{ op: 'set', name: 'X-Debug', value: '1' }], ...filters })
  given([full], {}, [shop({ servers: [{ ...web, remote: 'https://test.example.com' }, api] }), project({ id: 'y', name: 'blog' })])
  expect(lost(<ProjectDetail group={(fake.shared as Shared).groups[0]!} tab="settings" />)).toEqual([])
  expect(lost(<SiteForm site={full} />)).toEqual([])
  expect(lost(<SettingsPage section="advanced" />)).toEqual([])
  expect(lost(<ReplayDialog detail={captured()} content={written('{}')} onSent={async () => {}} onClose={() => {}} />)).toEqual([])
  expect(lost(<SaveMock detail={captured()} content={written('{}')} home={full} onClose={() => {}} />)).toEqual([])
  const { find, parts } = open(<Field label="名稱" tip="說明" error="不對">{(p) => <Text {...p} value="" onChange={() => {}} />}</Field>)
  const said = find('aria-invalid', true as never)['aria-describedby'].split(' ').map((id: string) => open(parts.find((p) => p.props.id === id)!).text)
  expect(said).toEqual(['說明', '不對'])
})

it('專案暫停中，標題旁邊是「恢復」，也不能啟動和改用別的分支', async () => {
  given([], {}, [shop({ servers: [web], off: true, copies: [started(copy('fix-cart', {}), 'web'), started(copy('new', {}), 'web')], now: 'fix-cart' })])
  const sent = record()
  const { text, count, find } = inside()
  expect([text.includes('已暫停'), text.includes('開啟'), text.includes('改用這個分支'), count('aria-label', '啟動主資料夾'), count('aria-label', '停止 new')]).toEqual([true, false, false, 0, 1])
  await find('aria-label', '恢復 shop').onClick()
  expect(JSON.parse(sent[0]!.replace('PUT host/project ', '')).off).toBe(false)
})

it('左邊照專案分組，平常收起來，展開過的會記住，找的時候會打開', () => {
  given([site('hello'), linked('my-shop')], {}, [shop({ copies: [started(copy('main', {}), 'web')] }), project({ id: 'y', name: 'blog' })])
  const list = (view = {}) => {
    fake.view = view
    const { parts } = open(<Sidebar currentPath="/site/s-my-shop" page="site" problems={0} />)
    return parts.filter((p) => p.props.className === 'item').map((p) => p.props.href + (p.props['aria-current'] ? ' 選到' : ''))
  }
  expect(list()).toEqual(['/project/x 選到', '/project/y', '/site/s-hello'])
  expect(list({ unfolded: 'x' })).toEqual(['/project/x', '/site/s-my-shop 選到', '/project/y', '/site/s-hello'])
  const side = open(<Sidebar currentPath="/" page="home" problems={0} />)
  side.find('aria-label', 'blog 的網域').onClick()
  expect(fake.view.unfolded).toBe('x,y')
  for (const word of [':3000', ':5173']) expect(side.text).toContain(word)
  expect([side.count('href', '/projects'), side.count('aria-label', '停止 shop')]).toEqual([0, 1])
  const titles = () => open(<Sidebar currentPath="/" page="home" problems={0} />).parts.filter((p) => p.type === 'h2').map((p) => p.props.children)
  expect(titles()).toEqual(['專案', '沒有專案的網域'])
  given([site('hello')])
  expect(titles()).toEqual(['網域']) // 沒有專案時不用分
})

const listening: ForwardStatus = { state: 'listening', why: '', conns: 0, targets: [], ssh: null }
/** 有這幾筆 port 轉送。now 是各自現在怎樣，沒寫的是正常。 */
function forwarding(forwards: ReturnType<typeof forward>[], now: Record<string, Partial<ForwardStatus>> = {}, over: Partial<EdgeView> = {}, mail: Partial<NonNullable<EdgeView['state']>['mail']> = {}) {
  const state = { ...edge.state!, forwards: Object.fromEntries(forwards.map((f) => [f.id, { ...listening, ...now[f.id] }])), mail: { ...edge.state!.mail, ...mail } }
  given([], { config: { schema: 1, paused: false, settings: { ...settings, mailOn: mail.state === 'listening' || mail.state === 'busy' }, sites: [], forwards }, edge: { ...edge, services: { db: 'PostgreSQL' }, state, ...over } })
  return record()
}

it('port 轉送一筆一列，寫從哪裡接到哪裡。開不起來的寫原因，左邊的數字只算要處理的', async () => {
  const all = [forward({ id: 'db', name: '測試資料庫' }), forward({ id: 'mq', port: 1883, targets: ['broker:1883'] }), forward({ id: 'old', name: '正式資料庫', paused: true, port: 5440 })]
  const sent = forwarding(all, { db: { conns: 3 }, mq: { state: 'busy', why: '1883 被 mosquitto 佔用' } })
  const page = () => open(<PortsPage id="" tab="status" />)
  for (const word of ['localhost:5433 → db.internal:5432', 'PostgreSQL', '3 條連線', '→ broker:1883', '1883 被 mosquitto 佔用', '已暫停']) expect(page().text).toContain(word)
  expect(open(<Sidebar currentPath="/ports" page="ports" problems={0} />).find('aria-label', '1 項需要處理').children).toBe(1)
  await page().find('aria-label', '暫停測試資料庫').onClick()
  await page().find('aria-label', '恢復正式資料庫').onClick()
  expect(sent).toEqual(['POST forwards/db/pause {}', 'POST forwards/old/start {}'])

  forwarding([])
  expect(page().text).toContain('支援 TCP 和 UDP')
  expect(page().count('href', '/ports/new')).toBe(1)
})

it('同一個 port 換給另一筆用，換不過來時原本的要留著', async () => {
  const [test, live] = [forward({ id: 'test', name: '測試' }), forward({ id: 'live', name: '正式', paused: true })]
  const sent = forwarding([test, live])
  await open(<PortsPage id="" tab="status" />).find('aria-label', '恢復正式').onClick()
  expect(sent).toEqual([]) // 先問
  const dialog = () => open(<SwapDialog forward={live} other={test} onClose={() => {}} />)
  expect(dialog().text).toContain('5433 目前由測試使用，切換時會將其暫停。')
  await dialog().find('className', 'btn btn-fill ').onClick()
  expect(sent.splice(0)).toEqual(['POST forwards/test/pause {}', 'POST forwards/live/start {}'])
  const unnamed = open(<SwapDialog forward={forward({ id: 'x', targets: ['prod.internal:5432'] })} other={forward({ id: 'y' })} onClose={() => {}} />).text
  expect(unnamed).toContain('要切換為 prod.internal:5432 嗎？')
  expect(unnamed).toContain('5433 目前由 db.internal:5432 使用') // port 一樣，寫 localhost:5433 分不出是哪一筆

  vi.stubGlobal('fetch', async (url: string) => (sent.push(url), url.includes('live') ? new Response('{"message":"5433 開不起來"}', { status: 422 }) : new Response('{}')))
  await expect(dialog().find('className', 'btn btn-fill ').onClick()).rejects.toThrow('5433 開不起來')
  expect(sent).toEqual(['/api/forwards/test/pause', '/api/forwards/live/start', '/api/forwards/test/start'])
})

it('SSH 要使用者處理時，寫原因、給一行可以自己試的指令', async () => {
  const f = forward({ id: 'erp', options: { ...forward().options, ssh: 'me@bastion:2222' } })
  const sent = forwarding([f], { erp: { ssh: { state: 'stopped', why: '這台電腦尚未信任 me@bastion:2222' } } })
  const page = open(<PortsPage id="erp" tab="status" />)
  for (const word of ['SSH 未連線', '這台電腦尚未信任 me@bastion:2222', 'ssh -p 2222 me@bastion']) expect(page.text).toContain(word)
  await page.parts.find((p) => p.type === 'button' && open(p).text === '重試')!.props.onClick()
  expect(sent).toEqual(['POST forwards/erp/check {}'])
  expect(open(<PortsPage id="gone" tab="status" />).text).toContain('找不到這筆轉送')
})

it('port 轉送的表單只列這時候能用的：UDP 沒有 TLS 和 SSH，只有 container 時沒有 SSH、要寫怎麼開放 port', async () => {
  const folds = (f: ReturnType<typeof forward>, over: Partial<EdgeView> = {}) => {
    forwarding([f], {}, over)
    const page = open(<PortForm forward={f} />)
    return { titles: page.parts.filter((p) => p.type === 'summary').map((p) => open(p).text.slice(0, 3)), text: page.text }
  }
  expect(folds(forward()).titles).toEqual(['連線連', 'TLS', 'SSH'])
  expect(folds(forward({ protocol: 'udp' })).titles).toEqual(['連線連'])
  const alone = folds(forward({ protocol: 'udp', port: 5353 }), { by: 'container' })
  expect(alone.text).toContain('-p 127.0.0.1:5353:5353/udp')
  expect(folds(forward(), { by: 'container' }).titles).toEqual(['連線連', 'TLS'])
  expect(folds(forward()).text).not.toContain('-p 127.0.0.1')

  // cookie、標頭、網址參數是網站才有的，port 轉送看不懂內容
  forwarding([])
  const shared = open(<PortForm forward={forward({ targets: ['a:1', 'b:1'] })} />)
  const choices = shared.parts.find((p) => p.type === 'select')!
  expect(open(choices).parts.filter((p) => p.type === 'option').map((p) => p.props.value)).toEqual(['first', 'round_robin', 'random', 'least_conn', 'ip_hash'])

  const made = forward({ id: '', port: 6380, targets: ['localhost:6379'] })
  const sent = forwarding([])
  await open(<PortForm forward={made} />).find('className', 'form').onSubmit(submitted)
  expect(sent[0]).toMatch(/^POST forwards \{"id":"","rev":1,"name":"","protocol":"tcp","port":6380,"targets":\["localhost:6379"\]/)
})

it('新增的 port 已經給別筆用時，先存成暫停，不會跳錯誤要使用者自己去關另一筆', async () => {
  const added = async (other: ReturnType<typeof forward>) => {
    const sent = forwarding([other])
    vi.stubGlobal('fetch', async (_: string, { body }: RequestInit) => (sent.push(JSON.parse(`${body}`).paused), new Response(`${body}`)))
    await open(<PortForm forward={forward({ id: '', name: '正式', targets: ['prod.internal:5432'] })} />).find('className', 'form').onSubmit(submitted)
    return sent
  }
  expect(await added(forward({ id: 'db' }))).toEqual([true])
  expect(await added(forward({ id: 'db', paused: true }))).toEqual([false])
  expect(await added(forward({ id: 'db', protocol: 'udp' }))).toEqual([false])
})

it('信件還沒打開時說明做什麼，打開之後說程式要怎麼填，開不起來時寫原因', async () => {
  const page = (mail: Parameters<typeof forwarding>[3], over: Partial<EdgeView> = {}, id = '') => {
    const sent = forwarding([], {}, over, mail)
    Object.assign((fake.shared as Shared).state!.app, { hostDetected: true, hostAddress: '192.168.127.254' })
    return { ...open(<MailPage id={id} />), sent }
  }
  const off = page({ state: 'paused' })
  expect(off.text).toContain('不會實際送達收件人')
  await off.parts.find((p) => p.type === 'button' && open(p).text === '開始收信')!.props.onClick()
  expect(off.sent).toEqual(['POST mail/start {}'])

  const on = page({ state: 'listening' })
  for (const word of ['收信中', 'SMTP_HOST=localhost\nSMTP_PORT=1025', '主機請填 192.168.127.254']) expect(on.text).toContain(word)
  expect(on.text).not.toContain('-p 127.0.0.1')
  await on.parts.find((p) => p.type === 'button' && open(p).text === '停止收信')!.props.onClick()
  expect(on.sent).toEqual(['POST mail/stop {}'])

  expect(page({ state: 'listening' }, { by: 'container' }).text).toContain('-p 127.0.0.1:1025:1025')
  expect(page({ state: 'busy', why: '1025 被 mailpit 佔用' }).text).toContain('1025 被 mailpit 佔用')
  expect(page({}, { online: false, state: null }).text).toContain('背景程式未執行')
  expect(open(<Sidebar currentPath="/" page="home" problems={0} />).count('data-tone', 'new')).toBe(0)
  page({ state: 'listening', unread: 2, total: 5 })
  expect(open(<Sidebar currentPath="/" page="home" problems={0} />).find('aria-label', '2 封未讀').children).toBe(2)
})

it('匯入的檔案有 port 轉送時一起列出來，舊版匯出的檔案沒有這一項也讀得到', () => {
  forwarding([forward({ id: 'db', name: '測試資料庫' })])
  const now = (fake.shared as Shared).state!.config!
  const dialog = (file: object) => open(<Import file={{ schema: 1, paused: false, settings, sites: [site('shop')], ...file } as typeof now} config={now} onClose={() => {}} />).text
  expect(dialog({ forwards: [forward({ name: '別人的', port: 5433 }), forward({ name: '佇列', port: 5672 })] })).toMatch(/將新增shop\.localhost、佇列已存在，不變更別人的/)
  // 同一個 port 接到別的地方、名稱也不一樣，是還沒有的
  expect(dialog({ forwards: [forward({ name: '正式資料庫', targets: ['prod.internal:5432'] }), forward({ name: '測試資料庫', targets: ['old.internal:5432'] })] })).toMatch(/將新增shop\.localhost、正式資料庫已存在，不變更測試資料庫/)
  expect(dialog({})).toContain('將新增shop.localhost')
  expect(dialog({ sites: [], forwards: [forward({ port: 5433 })] })).toContain('檔案包含 1 筆 port 轉送，將取代目前的 1 筆 port 轉送')
})

it('刪除之前先說會刪掉什麼，還在跑的先停掉', async () => {
  fake.path = '/'
  const running = shop({ copies: [started(copy('main', { api: [5000] }), 'web')] })
  given([linked('my-shop'), linked('shop-api', 'api'), site('portal', { rules: [rule('/shop', { type: 'project', project: 'x', server: 'web' })] })], {}, [running])
  const sent = record()
  const { groups, own } = fake.shared as Shared
  const project = open(<RemoveDialog item={groups[0]!.item} onClose={() => {}} />)
  for (const word of ['my-shop.localhost、shop-api.localhost', '資料夾不受影響', '將先停止', 'Visual Studio', 'portal.localhost/shop']) expect(project.text).toContain(word)
  await project.find('className', 'btn btn-danger ').onClick()
  expect(sent.splice(0)).toEqual(['POST host/stop {"project":"x","copy":"main","servers":["api","web"]}', 'DELETE sites/s-my-shop', 'DELETE sites/s-shop-api', 'DELETE host/project/x?'])

  const one = open(<RemoveDialog item={own[1]!} onClose={() => {}} />)
  expect(one.text).toContain('同時移除 shop 的 api')
  await one.find('className', 'btn btn-danger ').onClick()
  expect(sent).toEqual(['POST host/stop {"project":"x","copy":"main","servers":["api"]}', 'DELETE sites/s-shop-api', 'DELETE host/project/x?server=api'])
})

it('只刪網域也要先問，按下去才刪', async () => {
  fake.path = '/site/s-hello'
  given([site('hello', { type: 'respond', domains: ['hello.localhost', 'hi.localhost'] })])
  const sent = record()
  const [item] = (fake.shared as Shared).loose
  open(<Detail item={item!} tab="settings" />).menus.find((m) => m.label === '刪除')!.run()
  await Promise.resolve()
  expect(sent).toEqual([])

  const dialog = () => open(<RemoveDialog item={item!} onClose={() => {}} />)
  expect(dialog().text).toContain('hello.localhost、hi.localhost')
  expect(dialog().text).not.toContain('未儲存')
  const release = hold() // 有修改還沒儲存
  expect(dialog().text).toContain('未儲存')
  release()
  fake.went = []
  await dialog().find('className', 'btn btn-danger ').onClick()
  expect([sent, fake.went]).toEqual([['DELETE sites/s-hello'], ['/ 不再問']])
})

it('正在看的刪掉之後，換到還在的那一頁', async () => {
  const after = async (path: string, pick: (all: Shared) => Parameters<typeof RemoveDialog>[0]['item'], sites = [linked('my-shop'), linked('shop-api', 'api')]) => {
    Object.assign(fake, { path, went: [] })
    given(sites, {}, [shop()])
    record()
    await open(<RemoveDialog item={pick(fake.shared as Shared)} onClose={() => {}} />).find('className', 'btn btn-danger ').onClick()
    return fake.went
  }
  expect(await after('/project/x/settings', (all) => all.groups[0]!.item)).toEqual(['/ 不再問'])
  expect(await after('/site/s-shop-api', (all) => all.own[1]!)).toEqual(['/project/x 不再問']) // 專案還有另一個伺服器
  expect(await after('/site/s-my-shop/settings', (all) => all.own[0]!, [linked('my-shop')])).toEqual(['/ 不再問'])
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

describe('手機預覽', () => {
  const shares = (over: object) => ({ ...app([]).host.state!, shares: [{ id: 's1', of: 'site:s-shop', host: 'shop.localhost', hosts: ['shop.localhost'], address: '192.168.1.5', until: new Date(Date.now() + 3_540_000).toISOString(), seen: 0, ...over }] })
  const menu = (s: Site, over: Partial<AppState> = {}) => {
    given([s], over)
    return open(<Detail item={own()} tab="settings" />)
  }
  const own = () => (fake.shared as Shared).own[0]!

  it('網域的更多操作裡有，只有萬用網域的沒有', () => {
    expect(menu(site('shop')).menus.map((m) => m.label)).toContain('手機預覽')
    expect(menu(site('*.shop')).menus.map((m) => m.label)).not.toContain('手機預覽')
  })

  it('分享中的寫在標題下面，別的網域的不寫', () => {
    const host = (over: object) => ({ host: { enabled: true, online: true, state: shares(over) } })
    expect(menu(site('shop'), host({})).text).toContain('分享中，剩 59 分鐘')
    expect(menu(site('shop'), host({ of: 'site:other' })).text).not.toContain('分享中')
  })

  it('還沒接上這台電腦時，說要先做什麼', () => {
    given([site('shop')], { host: { enabled: false, online: false, state: null } })
    const { text, parts } = open(<ShareDialog item={own()} onClose={() => {}} />)
    expect(text).toContain('必須先連接這台電腦')
    expect(text).toContain('/connect.')
    expect(parts.some((p) => p.type === 'form')).toBe(false)
    given([site('shop')], { host: { enabled: true, online: false, state: null } })
    expect(open(<ShareDialog item={own()} onClose={() => {}} />).text).toContain('背景程式未執行')
  })
})

describe('管理畫面的密碼', () => {
  const page = (login: AppState['login']) => {
    given([], { login })
    return open(<PasswordSettings />)
  }
  const labels = (login: AppState['login']) => page(login).parts.filter((p) => p.type === 'label').map((p) => p.props.children)

  it('還沒設的時候只要輸入新的，設了之後要先輸入現在的', () => {
    expect(labels({ on: false, token: false })).toEqual(['新密碼', '確認密碼'])
    expect(page({ on: false, token: false }).text).not.toContain('token')
    expect(labels({ on: true, token: false })).toEqual(['目前的密碼', '新密碼', '確認密碼'])
    const text = page({ on: true, token: true }).text
    for (const word of ['移除密碼', '登出', '重新產生 token', '刪除 token']) expect(text).toContain(word)
  })

  it('登入的畫面有忘記密碼的指令，用到一半過期時是蓋在上面', () => {
    given([])
    fake.shared = { ...(fake.shared as Shared), locked: '.\\devdomain password' }
    const first = open(<Login over={false} />)
    expect(first.text).toContain('.\\devdomain password')
    expect(first.find('type', 'password').autoComplete).toBe('current-password')
    expect(open(<Login over />).text).toContain('請重新登入')
  })

  it('有密碼時，說明頁請使用者先產生 token', () => {
    given([], { login: { on: true, token: false } })
    const text = open(<HelpPage topic="ai" />).text
    expect(text).toContain('需要 token')
    expect(text).not.toContain('claude mcp add')
  })
})
it('通知的網址存過就看不到，不動它就照舊，換地方要重新填', async () => {
  given([])
  const sent = record()
  const saved = { ...settings, alertTo: 'slack' as const, alertUrl: '<set:0a1b2c3d>' }
  let draft = saved as typeof settings
  const page = () => open(<AlertSettings saved={saved} draft={draft} errors={{}} set={(part) => void (draft = { ...draft, ...part })} />)
  const box = () => page().find('type', 'password')
  const test = () => page().parts.find((p) => p.type === 'button')!.props
  expect([box().value, box().placeholder, test().disabled]).toEqual(['', '已設定，變更時才需填寫', false])
  await test().onClick()
  expect(sent.at(-1)).toContain('alerts/test')
  box().onChange({ target: { value: 'https://new.test/' } })
  expect([box().value, draft.alertUrl]).toEqual(['https://new.test/', 'https://new.test/'])
  box().onChange({ target: { value: '' } })
  expect(draft.alertUrl).toBe('<set:0a1b2c3d>')

  const place = (alertTo: string) => page().parts.find((p) => p.type === 'select')!.props.onChange({ target: { value: alertTo } })
  place('discord')
  expect([draft.alertUrl, box().placeholder, test().disabled]).toEqual(['', 'https://', true])
  place('slack')
  expect(draft).toEqual(saved)
  place('')
  expect(page().parts.some((p) => p.type === 'input')).toBe(false)
  draft = saved
  const kinds = () => page().parts.filter((p) => p.props.type === 'checkbox')
  kinds()[0]!.props.onChange({ target: { checked: false } })
  kinds()[3]!.props.onChange({ target: { checked: true } })
  expect(draft.alertOn).toEqual(['fail', 'caddy', 'disk', 'down'])
})

const authOf = (over: Partial<Project> = {}) => project({ id: 'y', name: 'auth', servers: [{ ...web, path: '.' }], guesses: { '.': 'npm start' }, missing: ['.'], ...over })
const site3 = (over = {}) => projectGroup('網站', { y: { '.': 1 }, x: { api: 2, web: 3 } }, over)
/** 後端說有這些群組。 */
const withGroups = (projects: Project[], ...groups: ProjectGroup[]) => {
  given([], {}, projects)
  ;(fake.shared as Shared).state!.host.state!.groups = groups
}

it('總覽的群組寫出順序和現在怎樣，按一次就啟動一整組', async () => {
  fake.view = { start: 'x' }
  withGroups([authOf(), shop({ missing: ['web', 'api'] })])
  expect([open(<OverviewPage />).text.includes('群組網站'), open(<OverviewPage />).text.includes('新增群組')]).toEqual([false, true]) // 沒有群組時只有「新增群組」

  withGroups([authOf(), shop({ missing: ['web', 'api'] })], site3())
  const sent = record()
  const idle = open(<OverviewPage />)
  // 沒有在執行時也一個一個列，都點得過去
  expect(idle.parts.filter((p) => p.props.className === 'member').map((p) => [open(p).text, p.props.href])).toEqual([['專案（auth）未執行', '/project/y'], ['專案（shop 的 api）未執行', '/project/x'], ['專案（shop 的 web）未執行', '/project/x']])
  expect([idle.count('aria-label', '啟動群組網站'), idle.count('aria-label', '停止群組網站')]).toEqual([1, 0])
  await idle.find('aria-label', '啟動群組網站').onClick()

  const up = authOf({ missing: [], copies: [started(copy('main', {}), '.')] })
  withGroups([up, shop({ copies: [waiting(started(copy('main', {}), 'api'), 'web', { for: 'api' })] })], site3({ open: true }))
  const again = record()
  const busy = open(<OverviewPage />)
  expect(['專案（auth）執行中', '專案（shop 的 api）執行中', '專案（shop 的 web）等待中'].map((what) => busy.text.replaceAll(' ', '').includes(what.replaceAll(' ', '')))).toEqual([true, true, true])
  expect([busy.count('aria-label', '啟動群組網站'), busy.count('aria-label', '停止群組網站')]).toEqual([0, 1])
  await busy.find('aria-label', '停止群組網站').onClick()
  expect([...sent, ...again]).toEqual(['POST host/group/g/start {}', 'POST host/group/g/stop {}'])
  expect(busy.menus.map((m) => m.label)).toEqual(expect.arrayContaining(['設定', '刪除']))
})

it('停止群組時，因為別的群組還在用而留著的要說明', async () => {
  withGroups([authOf()], site3({ open: true }))
  const told: string[] = []
  const shared = fake.shared as Shared
  shared.run = async (_, work) => (await work(), true)
  shared.notify = (text) => void told.push(text)
  vi.stubGlobal('fetch', async () => new Response('{"kept":[{"project":"auth","group":"後台"}]}'))
  await open(<OverviewPage />).find('aria-label', '停止群組網站').onClick()
  expect(told).toEqual(['已停止「網站」。「後台」還在使用 auth，所以 auth 繼續執行。'])
})

it('編輯群組：左邊勾選專案，右邊一步一格，最後面的虛線框一直都在', () => {
  withGroups([authOf(), shop(), project({ id: 'z', name: 'blog', servers: [web] })], site3())
  const { text, count, find, parts } = open(<GroupForm group={site3()} />)
  for (const word of ['按一次，全部啟動。', '前一步就緒，才啟動下一步。', '停止時，其他群組使用中的會保留。', '第 1 步', '第 3 步', '拖曳到這裡，新增第 4 步']) expect(text).toContain(word)
  expect(count('className', 'next')).toBe(1)
  expect([find('aria-label', '上移專案（auth）').disabled, find('aria-label', '下移專案（auth）').disabled, find('aria-label', '下移專案（shop 的 web）').disabled]).toEqual([true, false, true]) // 自己一個在最前面或最後面，再移也一樣
  const ticks = parts.filter((p) => p.type === 'input' && p.props.type === 'checkbox').map((p) => p.props.checked)
  expect(ticks).toEqual([true, true, false])
  const fresh = open(<GroupForm first={['x']} />)
  expect([fresh.text.includes('第 1 步'), fresh.text.includes('新增第 2 步'), fresh.count('aria-label', '上移專案（shop 的 web）')]).toEqual([true, true, 1])
  expect(open(<GroupForm />).text).toContain('請先勾選要啟動的項目')
  const moved: string[] = []
  const rows = [{ project: 'x', server: 'web', title: 'shop', step: 1 }, { project: 'y', server: '.', title: 'auth', step: 2 }]
  open(<Steps rows={rows} onChange={(next) => moved.push(next.map((r) => r.title + r.step).join())} />).find('aria-label', '上移 auth').onClick()
  expect(moved).toEqual(['shop1,auth1'])
})

it('新增群組時先放進勾選的專案，從專案的設定過來的，存好之後那個專案就會用這個群組', () => {
  withGroups([authOf(), shop()])
  fake.search = '?kind=group&with=x&from=x'
  const { text, parts } = open(<NewPage />)
  fake.search = ''
  expect([text.includes('啟動順序'), parts.filter((p) => p.type === 'input' && p.props.type === 'checkbox').map((p) => p.props.checked)]).toEqual([true, [false, true]])
})

it('群組頁：寫出每一步是誰，失敗的可以重試和看 log，等待中的可以直接啟動', async () => {
  const failure = { job: 'j', copy: 'main', title: '主資料夾', path: 'api', ran: false, code: 1, lines: ['port 已被佔用'], log: true, fix: '' as const }
  const up = authOf({ missing: [], copies: [started(copy('main', {}), '.')] })
  withGroups([up, shop({ failures: [failure], copies: [waiting(copy('main', {}), 'web', { for: 'shop 的 api', stuck: true })] })], site3({ open: true }))
  const sent = record()
  const { text, count, find, parts } = open(<GroupPage group={site3({ open: true })} tab="status" />)
  for (const word of ['群組', '網站', '1 個啟動失敗', '第 1 步', '第 3 步', 'port 已被佔用', 'shop 的 api 啟動失敗，等待重試']) expect(text).toContain(word)
  expect([count('aria-label', '停止專案（auth）'), count('aria-label', '停止群組網站')]).toEqual([1, 1])
  expect(parts.filter((p) => p.type === 'a').map((p) => p.props.href)).toEqual(expect.arrayContaining(['/project/x/log?server=api&copy=main', '/project/y', '/group/g/settings']))
  await find('aria-label', '直接啟動專案（shop 的 web）').onClick()
  expect(sent).toEqual(['POST host/proceed {"project":"x","copy":"main","servers":["web"]}'])
})

it('左邊的清單有「群組」，可以直接啟動和停止，也看得出有沒有失敗', async () => {
  withGroups([authOf(), shop()], site3(), projectGroup('後台', { y: { '.': 1 } }, { id: 'h', open: true }))
  const sent = record()
  const bar = () => open(<Sidebar currentPath="/group/g/settings" page="group" problems={0} />)
  const { find, count, parts } = bar()
  expect(parts.filter((p) => p.type === 'h2').map((p) => open(p).text)).toEqual(['群組', '專案'])
  expect(find('href', '/group/g')['aria-current']).toBe('page')
  await find('aria-label', '啟動群組網站').onClick()
  await find('aria-label', '停止群組後台').onClick()
  expect(sent).toEqual(['POST host/group/g/start {}', 'POST host/group/h/stop {}'])
  expect(count('href', '/project/y')).toBe(1) // 收起來時，下面的專案不列
  fake.view = { 'unfolded-groups': 'g' }
  expect(bar().count('href', '/project/y')).toBe(2)
  fake.view = {}
})

it('專案的設定選要一起啟動哪個群組，選了還沒加入的就先加進去', () => {
  const settingsOf = (...groups: ProjectGroup[]) => {
    withGroups([shop({ group: groups[0]?.id ?? '' }), authOf()], ...groups)
    return inside('settings')
  }
  const { text, parts } = settingsOf(site3(), projectGroup('後台', { y: { '.': 1 } }, { id: 'h' }))
  expect([text.includes('一起啟動的群組'), text.includes('一起啟動的專案'), text.includes('編輯群組')]).toEqual([true, false, true])
  const options = parts.filter((p) => p.type === 'option').map((p) => open(p).text)
  expect([options.includes('網站'), options.includes('只啟動這個專案'), options.includes('後台')]).toEqual([true, true, true])
  const none = settingsOf()
  expect([none.text.includes('新增群組'), none.text.includes('編輯群組')]).toEqual([true, false])
})

it('在等前一步的伺服器，寫出在等誰，可以直接啟動或改順序', async () => {
  const draw = (over: object) => {
    withGroups([shop({ copies: [waiting(copy('main', {}), 'web', over)] }), authOf()], site3({ open: true }))
    const sent = record()
    return { ...inside(), sent }
  }
  const { text, find, count, sent } = draw({ for: 'auth、api' })
  expect([text.includes('等待 auth、api 就緒'), text.includes('網站')]).toEqual([true, true])
  await find('aria-label', '直接啟動 web').onClick()
  expect(sent).toEqual(['POST host/proceed {"project":"x","copy":"main","servers":["web"]}'])
  expect(count('aria-label', '停止 web')).toBe(1)
  expect(draw({ for: 'auth', stuck: true }).text).toContain('auth 啟動失敗，等待重試')
  expect(draw({ for: '' }).count('aria-label', '直接啟動 web')).toBe(0) // 還在安裝套件，不是在等別人
})

it('開發時可以設定自動安裝套件，和要複製到新分支的檔案', () => {
  const draw = (over: Partial<Project>) => {
    withGroups([shop(over)])
    return inside('settings')
  }
  const { text } = draw({ files: '/.env' })
  expect([text.includes('缺少時自動安裝'), text.includes('複製到新分支的檔案'), text.includes('挑選檔案')]).toEqual([true, true, true])
  expect(draw({ guesses: { web: 'dotnet run', api: 'dotnet run' } }).text).not.toContain('缺少時自動安裝') // 不是 npm 這類工具，沒有東西要裝
})

it('挑選檔案列出 git 沒有收的，加入時是最上層的那一個，已經有的不重複', () => {
  const added: string[] = []
  const list = open(<FileList files={['.env', 'Licenses/']} chosen={['.env']} onChange={(next) => added.push(...next)} />)
  expect(list.text).toBe('.envLicenses/')
  list.parts.filter((p) => p.type === 'input')[1]!.props.onChange({ target: { checked: true } })
  expect(added).toEqual(['.env', 'Licenses/'])
  expect(withFiles('/.env\nnotes', ['.env', 'Licenses/'])).toBe('/.env\nnotes\n/Licenses/')
  expect(withFiles('', ['web/.env'])).toBe('/web/.env')
})

it('「啟動」分頁：登入時開啟、恢復上次執行中的，和兩個上限', () => {
  given([])
  const draft = { reopen: false, login: false, startWait: '2m', copySize: '100MB' } as never
  const draw = (canLogin: boolean) => open(<StartSettings draft={draft} canLogin={canLogin} errors={{}} set={() => {}} />)
  const { text, count } = draw(true)
  expect([text.includes('登入 Windows 時開啟 DevDomain'), text.includes('恢復上次執行中的伺服器'), text.includes('逾時後仍會啟動下一步'), count('value', 100 as never)]).toEqual([true, true, true, 1])
  expect(draw(false).text).not.toContain('登入 Windows') // macOS 和 Linux 沒有
})

it('選不限制時不用填數字，也會說明會怎樣', () => {
  given([])
  let draft = { ...settings, logKeep: 0, benchTime: '', inspectFor: '' } as Settings
  const page = () => open(<Advanced app={(fake.shared as Shared).state!.app} draft={draft} errors={{}} set={(part) => void (draft = { ...draft, ...part })} />)
  const { text } = page()
  for (const said of ['會持續占用磁碟空間，可在儲存空間清除。', '會一直記錄到手動停止，內容包含密碼和 cookie。', '會測試到手動停止，期間電腦可能變慢。']) expect(text).toContain(said)
  const keep = () => page().parts.filter((p) => p.type === 'select' && p.props['aria-label'] === '保留方式')
  const shown = keep().length
  const field = () => open(page().parts.find((p) => p.props['data-setting'] === 'logKeep')!).parts
  field().find((p) => p.type === 'select')!.props.onChange({ target: { value: 'some' } })
  expect([draft.logKeep, keep().length]).toEqual([3, shown + 1]) // 換回來時先填預設值

  const change = (value: number) => field().find((p) => p.props.type === 'number')!.props.onChange({ target: { valueAsNumber: value } })
  change(0) // 打到一半的 0 不是不刪除
  expect(draft.logKeep).toBeNaN()
  change(200)
  expect(draft.logKeep).toBe(200)

  let host = { startWait: 'off', copySize: '100MB' } as never as HostSettings
  const start = () => open(<StartSettings draft={host} canLogin={false} errors={{}} set={(part) => void (host = { ...host, ...part })} />)
  expect(start().text).toContain('前一步未就緒時會一直等待')
  start().parts.find((p) => p.type === 'select')!.props.onChange({ target: { value: 's' } })
  expect(host.startWait).toBe('30s')
  start().parts.find((p) => p.type === 'select')!.props.onChange({ target: { value: '' } })
  expect(host.startWait).toBe('off')
})

it('磁碟快滿時，每一頁上面都看得到', () => {
  given([], { disk: { name: '', free: 3.2e9, total: 1e12 } })
  expect(open(<Banners cert={false} />).text).toContain('container 的磁碟剩餘 3.2 GB。')
  given([])
  expect(open(<Banners cert={false} />).text).toBe('')
})

it('啟動失敗的原因是缺少套件或指令時，旁邊就能處理', async () => {
  const failed = (fix: 'install' | 'command' | '') => {
    given([], {}, [shop({ failures: [{ job: 'j', copy: 'main', title: '主資料夾', path: 'web', ran: false, code: 0, lines: ['尚未安裝套件'], log: false, fix }] })])
    return { sent: record(), ...inside() }
  }
  const { text, find, sent, parts } = failed('install')
  expect(text).toContain('安裝並啟動')
  await parts.find((p) => p.type === 'button' && open(p).text === '安裝並啟動')!.props.onClick()
  expect(sent[0]).toBe('POST host/start {"project":"x","copy":"main","servers":["web"],"use":false,"install":true}')
  expect(failed('command').count('href', '/project/x/settings?edit=command')).toBe(1)
  expect(failed('').text).not.toContain('安裝並啟動')
  void find
})

it('專案頁一個網域一張卡片，寫接到哪個伺服器，點了到網域的設定', () => {
  const mine = site('my-shop', { type: 'project', project: 'x', server: 'web' })
  given([mine, site('shop-api', { type: 'project', project: 'x', server: 'api', paused: true })], {}, [shop({ copies: [copy('main', { web: [3000] })] })])
  const { parts } = inside()
  const cards = parts.filter((p) => p.props.className === 'card').map((p) => [p.props.href, open(p).text])
  expect(cards).toEqual([['/site/s-my-shop', 'my-shop.localhostweb'], ['/site/s-shop-api', 'shop-api.localhostapi已暫停'], ['/auto/x:web', 'shop.localhostweb'], ['/auto/x:api', 'api.shop.localhostapi']]) // 伺服器自動有的也列，也是到網域的設定
  given([], {}, [shop()])
  expect(inside().parts.filter((p) => p.props.className === 'card').map((p) => open(p).text)).toEqual(['shop.localhostweb', 'api.shop.localhostapi'])
  given([], {}, [shop({ servers: [web] })])
  expect(inside().parts.filter((p) => p.props.className === 'card').map((p) => [p.props.href, open(p).text])).toEqual([['/auto/x', 'shop.localhost']]) // 只有一個伺服器時不用寫是哪一個
})

it('伺服器自動有的網域也有自己的設定頁，改了才會存成一筆', async () => {
  const twin = shop({ copies: [copy('main', { web: [3000] })] })
  given([site('my-shop', { type: 'project', project: 'x', server: 'web' })], {}, [twin])
  const { state, own } = fake.shared as Shared
  const item = serverPage('x:api', state!, own)!
  expect([item.domain, item.path, item.tone, item.whole]).toEqual(['api.shop.localhost', '/auto/x:api', 'off', false])
  const { text, menus, count } = open(<Detail item={item} tab="settings" />)
  expect([text.includes('專案 shop'), text.includes('目的地'), count('value', 'api.shop.localhost')]).toEqual([true, true, 1])
  expect(menus).toEqual([]) // 還沒有自己的設定，不能暫停和刪除
  // 已經有設定的，直接到那一頁
  given([site('mine', { domains: ['api.shop.localhost'] })], {}, [twin])
  const now = fake.shared as Shared
  expect(serverPage('x:api', now.state!, now.own)!.path).toBe('/site/s-mine')
  expect([serverPage('x:none', now.state!, now.own), serverPage('x', now.state!, now.own), serverPage('gone:api', now.state!, now.own)]).toEqual([undefined, undefined, undefined])
})

it('專案頁寫出會一起啟動的群組和順序，可以直接改', () => {
  const g = projectGroup('網站', { y: { web: 1 }, x: { web: 2, api: 2 } })
  const draw = (group: string, groups: ProjectGroup[]) => {
    withGroups([shop({ group }), project({ id: 'y', name: 'auth', servers: [web] })], ...groups)
    return open(<ProjectDetail group={(fake.shared as Shared).groups.find((x) => x.item.project!.id === 'x')!} tab="status" />)
  }
  const { text, parts } = draw('g', [g])
  expect([text.includes('一起啟動的群組'), text.includes('專案（auth） → 專案（shop 的 web）、專案（shop 的 api）'), parts.some((p) => p.props.title === '編輯群組')]).toEqual([true, true, true])
  expect(draw('', [g]).text).not.toContain('一起啟動的群組') // 沒有選就只啟動自己
  expect(draw('g', [projectGroup('網站', { x: { web: 1, api: 1 } })]).text).not.toContain('一起啟動的群組') // 只剩自己
})

it('標題寫出是專案、網域還是 container', () => {
  given([site('hello')], {}, [shop()])
  const shared = fake.shared as Shared
  const kindOf = (screen: ReactElement) => open(screen).parts.filter((p) => p.props.className === 'kind').map((p) => open(p).text)
  expect(kindOf(<ProjectDetail group={shared.groups[0]!} tab="status" />)).toEqual(['專案'])
  expect(kindOf(<Detail item={shared.own[0]!} tab="settings" />)).toEqual(['網域'])
  given([], { host: { enabled: true, online: true, state: { projects: [], groups: [], unknown: [], containers: [container('blog')] } } as never })
  expect(kindOf(<ContainerPage item={(fake.shared as Shared).boxes[0]!} tab="status" />)).toEqual(['container'])
})

it('container 頁和總覽可以啟動、停止', async () => {
  const boxes = (running: boolean) => given([], { host: { enabled: true, online: true, state: { projects: [], groups: [], unknown: [], containers: [container('blog', { running })] } } as never })
  boxes(true)
  const sent = record()
  await open(<ContainerPage item={(fake.shared as Shared).boxes[0]!} tab="status" />).find('aria-label', '停止 blog').onClick()
  boxes(false)
  const again = record()
  await open(<OverviewPage />).find('aria-label', '啟動 blog').onClick()
  expect([...sent, ...again].map((s) => s.split(' {')[0])).toEqual(['POST host/container/stop', 'POST host/container/start'])
})

it('網域的目標是 container 開的 port 時列出那一個，不用設定', () => {
  const crates: Crate[] = [
    crate('web-1', { ports: [8080] }),
    crate('db-1', { image: 'postgres', ports: [5432] }),
  ]
  expect(cratesOn(site('a', { targets: ['localhost:8080'] }), crates).map((c) => c.name)).toEqual(['web-1'])
  expect(cratesOn(site('a', { targets: ['nas:8080'] }), crates)).toEqual([]) // 別台主機的不是
})

it('WSL 裡的 container 寫出在哪一個，關著的可以打開', async () => {
  const inside = crate('db', { engine: 'docker@Ubuntu', image: 'postgres', state: 'stopped', ports: [5432], file: '/home/me/shop/compose.yaml', project: 'shop', service: 'db' })
  const woken: string[] = []
  given([], {}, [shop()])
  record()
  const list = open(<CratePicks found={found([{ ...inside, engine: 'docker' }, inside], { engines: ['docker', 'docker@Ubuntu'], asleep: ['Debian'] })} wrong="" chosen={[]} onChange={() => {}} onWake={(name) => woken.push(name)} />)
  expect(list.parts.filter((p) => p.type === 'label').map((p) => open(p).text)).toEqual(['shop', 'shop · WSL Ubuntu']) // 裡外可能同名
  expect(list.text).toContain('WSL Debian')
  await list.find('aria-label', '啟動 WSL Debian').onClick()
  expect(woken).toEqual(['Debian'])

  given([], { host: { enabled: true, online: true, state: { projects: [], groups: [], unknown: [], containers: [container('blog', { engine: 'podman@Ubuntu' })] } } as never })
  const page = open(<ContainerPage item={(fake.shared as Shared).boxes[0]!} tab="status" />).text
  expect([page.includes('WSL'), page.includes('Ubuntu'), page.includes('@')]).toEqual([true, true, false])
})

it('群組頁的 container：看得到狀態和在等誰，可以停止，失敗的可以重試和關掉說明', async () => {
  const group = projectGroup('網站', { y: { '.': 2 } }, { open: true, containers: [
    supply('shop-db', 'running', 1, { ports: [5433] }),
    supply('cache', 'stopped', 1, { wrong: 'port is already allocated', job: 'j' }),
    supply('', 'stopped', 3, { file: compose, project: 'infra', count: 2, waiting: true, for: 'auth', stuck: true }),
    supply('queue', 'stopped', 1, { waiting: true }),
  ] })
  withGroups([authOf()], group)
  const sent = record()
  const { text, find, count, parts } = open(<GroupPage group={group} tab="status" />)
  for (const word of ['1 個啟動失敗', 'localhost:5433', 'Container（cache）啟動失敗', 'port is already allocated', 'auth 啟動失敗，等待重試', '啟動中', '第 3 步']) expect(text).toContain(word)
  expect(parts.filter((p) => p.type === 'a').map((p) => p.props.href)).toEqual(expect.arrayContaining(['/containers?find=docker-shop-db', '/containers?find=docker-infra%2F']))
  await find('aria-label', '停止 shop-db').onClick()
  await find('aria-label', '啟動 Container（infra）').onClick() // 不等前面的
  await parts.find((p) => p.type === 'button' && open(p).text === '重試')!.props.onClick()
  await find('aria-label', '關閉').onClick()
  expect(sent.map((s) => s.replace(/\\\\/g, '/')).filter((s) => !s.startsWith('GET'))).toEqual([
    'POST host/container/stop {"engine":"docker","name":"shop-db","file":"","project":"","service":""}',
    'POST host/container/start {"engine":"docker","name":"","file":"C:/work/shop/compose.yaml","project":"infra","service":""}',
    'POST host/container/start {"engine":"docker","name":"cache","file":"","project":"","service":""}',
    'DELETE host/failure/j',
  ])
  expect(count('aria-label', '啟動 Container（queue）')).toBe(0) // 正在啟動的不用再按
  expect(open(<OverviewPage />).parts.some((p) => p.type === 'a' && p.props['data-tone'] === 'bad' && p.props.href === '/containers?find=docker-cache')).toBe(true)
})

it('群組選 container：平常選整個 compose，按箭頭才列出裡面的，選了其中一個就不是整個', () => {
  given([], {}, [shop()])
  const crates = [
    crate('shop-db-1', { image: 'postgres', file: compose, project: 'shop', service: 'db' }),
    crate('shop-web-1', { file: compose, project: 'shop', service: 'web' }),
    crate('devdomain', { own: true, file: 'C:\\dev\\compose.yaml', project: 'devdomain' }),
    crate('alone', { image: 'redis' }),
  ]
  const whole = { engine: 'docker', name: '', file: compose, project: 'shop', service: '' }
  const one = { ...whole, name: 'shop-db-1', service: 'db' }
  const picked: Need[][] = []
  const draw = (chosen: Need[], all: Containers | undefined = found(crates)) => {
    const view = open(<CratePicks found={all} wrong="" chosen={chosen} onChange={(next) => picked.push(next)} onWake={() => {}} />)
    return { ...view, boxes: view.parts.filter((p) => p.type === 'input').map((p) => p.props), labels: view.parts.filter((p) => p.type === 'label').map((p) => open(p).text) }
  }
  const none = draw([])
  expect([none.labels, none.text.includes('2 個 container'), none.parts.filter((p) => p.props['aria-expanded'] === false).length]).toEqual([['shop', 'alone'], true, 1]) // DevDomain 自己不能選
  none.boxes[0]!.onChange({ target: { checked: true } })
  const some = draw([one])
  expect([some.labels, some.boxes.map((b) => b.checked)]).toEqual([['shop', 'db', 'web', 'alone'], [false, true, false, false]])
  some.boxes[0]!.onChange({ target: { checked: true } })
  some.boxes[2]!.onChange({ target: { checked: true } })
  expect(picked).toEqual([[whole], [whole], [whole]]) // 裡面的勾到全滿也是選整個
  // docker 沒有開時，選過的照樣列出來才能取消
  const off = draw([whole], found([], { engines: [] }))
  expect([off.labels, off.boxes[0]!.checked]).toEqual([['shop'], true])
  expect(draw([], found([], { engines: [] })).text).toContain('docker 和 podman 都未執行')
})

it('「加到群組」：勾了就放進去，取消就拿掉，沒動過的群組不用存', async () => {
  const whole = supply('', 'running', 1, { file: compose, project: 'shop' })
  const inside = supply('shop-db-1', 'running', 1, { file: compose, project: 'shop', service: 'db' })
  const groups = [projectGroup('網站', { y: { '.': 2 } }, { id: 'a', containers: [whole] }), projectGroup('後台', { y: { '.': 2 } }, { id: 'b', containers: [inside] }), projectGroup('別的', { y: { '.': 1 } }, { id: 'c' })]
  withGroups([authOf()], ...groups)
  const sent = record()
  await saveGroupsWith(whole, groups, ['b'], (fake.shared as Shared).state!.host.state!.projects)
  const saved = sent.map((s) => JSON.parse(s.slice(s.indexOf('{'))))
  expect(saved.map((g) => [g.id, g.containers.map((c: Need) => c.name), g.members[0].steps['.']])).toEqual([['a', [], 1], ['b', [''], 2]]) // 加了整個就不用再留裡面的那一個
})

const compose = 'C:\\work\\shop\\compose.yaml'
const found = (containers: Crate[], over: Partial<Containers> = {}): Containers => ({ containers, engines: ['docker'], asleep: [], stacks: [], lost: [], ...over })

it('Container 頁：podman 沒有回應時照樣列出上次看到的，不能說是尚未建立', () => {
  given([], {}, [shop()])
  const view = (over: Partial<Containers>, containers: Crate[] = []) => open(<CratesView found={found(containers, { engines: [], stacks: [stack('web')], ...over })} look={() => {}} />)
  const silent = view({ lost: [{ engine: 'docker', silent: true, why: '超過 10s 沒有回應' }] }, [crate('redis')])
  expect([silent.text.includes('docker 沒有回應，以下是上次取得的狀態。'), silent.text.includes('redis'), silent.text.includes('無法取得狀態'), silent.text.includes('尚未建立')]).toEqual([true, true, true, false])
  const off = view({ lost: [{ engine: 'docker', silent: false, why: 'Cannot connect' }] })
  expect(off.text).toContain('無法連線到 docker：Cannot connect')
  expect(view({ engines: ['docker'] }).text).toContain('尚未建立')
  expect(view({ stacks: [], lost: [{ engine: 'docker', silent: true, why: '' }] }).text).toContain('docker 沒有回應')
})

it('下載新版 image 之前列出會換掉哪些，資料庫沒有指定版本時提醒', () => {
  const images = [{ name: '', services: ['api'], loose: false, data: false }, { name: 'nginx:1.29', services: ['web'], loose: false, data: false }, { name: 'postgres', services: ['db', 'db2'], loose: true, data: true }]
  const all = open(<ImageList images={images} />)
  for (const word of ['從 Dockerfile 建置', 'api', 'nginx:1.29', 'postgres', 'db、db2', '未指定版本', '可能無法讀取原本的資料']) expect(all.text).toContain(word)
  expect(open(<ImageList images={images.slice(0, 2)} />).text).not.toContain('原本的資料')
  expect(open(<ImageList images={[{ name: 'nginx', services: ['web'], loose: true, data: false }]} />).text).not.toContain('原本的資料')
})

it('Container 頁：一個 compose 專案一塊，看得到網域、port 和在哪個群組裡，整塊可以一起操作', async () => {
  const mine = site('store', { targets: ['localhost:8080'] })
  given([mine], {}, [shop({ folder: 'C:\\work\\shop' })])
  ;(fake.shared as Shared).state!.host.state!.groups = [projectGroup('網站', {}, { containers: [supply('', 'running', 1, { file: compose, project: 'shop' })] })]
  const sent = record()
  const crates = [
    crate('shop-web-1', { file: compose, project: 'shop', service: 'web', ports: [8080], web: 8080 }),
    crate('shop-db-1', { file: compose, project: 'shop', service: 'db', ports: [5433], state: 'stopped', image: 'postgres:18' }),
    crate('redis', { ports: [6379] }),
  ]
  const { text, find, count, parts } = open(<CratesView found={found(crates)} look={() => {}} />)
  for (const word of ['shop', compose, '1 / 2', 'web', 'store.localhost', 'localhost:5433', 'postgres:18', '單獨的 container', '群組網站', 'redis', 'localhost:6379']) expect(text).toContain(word)
  expect(text).not.toContain('localhost:8080') // 有網域就不用再寫 port
  const links = parts.filter((p) => p.type === 'a').map((p) => p.props.href)
  expect(links).toEqual(expect.arrayContaining(['/group/g', '/containers?find=docker-shop%2F', '/containers?find=docker-shop-web-1', 'https://store.localhost']))
  await find('aria-label', '啟動 shop').onClick()
  await find('aria-label', '停止 shop').onClick()
  await find('aria-label', '停止 redis').onClick()
  expect(sent.map((s) => s.replace(/\\\\/g, '/'))).toEqual([
    'POST host/container/start {"engine":"docker","name":"","file":"C:/work/shop/compose.yaml","project":"shop","service":""}',
    'POST host/container/stop {"engine":"docker","name":"","file":"C:/work/shop/compose.yaml","project":"shop","service":""}',
    'POST host/container/stop {"engine":"docker","name":"redis","file":"","project":"","service":""}',
  ])
  expect(count('aria-label', '啟動 redis')).toBe(0)
  const off = open(<CratesView found={found([crate('shop-db-1', { file: compose, project: 'shop', state: 'stopped' })])} look={() => {}} />)
  expect([off.count('aria-label', '啟動 shop'), off.count('aria-label', '停止 shop')]).toEqual([1, 0])
})

it('Containers 的詳細：左邊選到那一項，右邊是它的用量和資料，找不到時會說', () => {
  given([site('store', { targets: ['localhost:8080'] })], {}, [shop()])
  const db = { file: compose, project: 'shop', service: 'db' }
  const state = (fake.shared as Shared).state!.host.state!
  state.groups = [projectGroup('網站', {}, { containers: [supply('', 'running', 1, { file: compose, project: 'shop' })] })]
  state.notes = [{ engine: 'docker', name: 'shop-db-1', ...db, note: '訂單資料' }, { engine: 'docker', name: '', file: compose, project: 'shop', service: '', note: '整組的說明' }]
  const all = found([crate('shop-db-1', { ...db, image: 'docker.io/library/postgres:18', ports: [5433], up: 10_800 }), crate('shop-web-1', { file: compose, project: 'shop', service: 'web', ports: [8080], web: 8080 })])
  const usage = { engine: 'docker', name: 'shop-db-1', cpu: 1.5, memory: 40_000_000, limit: 16e9 }
  const view = (find: string) => open(<CrateDetail find={find} found={all} usages={{ now: { 'docker shop-db-1': usage }, past: { 'docker shop-db-1': [usage, usage] } }} look={() => {}} />)
  const one = view('docker-shop-db-1')
  for (const word of ['訂單資料', '3 小時', '1.5%', '40 MB', 'localhost:5433', 'postgres:18', compose, '暫停更新']) expect(one.text).toContain(word)
  expect([one.text.includes('整組的說明'), one.text.includes('docker.io')]).toEqual([false, false])
  expect(one.parts.filter((p) => p.props['aria-current']).map((p) => p.props.href)).toEqual(['/containers?find=docker-shop-db-1'])
  expect(view('docker-shop-web-1').count('href', '/site/s-store')).toBe(1) // 到網域的設定
  const whole = view('docker-shop/')
  expect([whole.text.includes('整組的說明'), whole.text.includes('群組網站'), whole.count('aria-label', '停止 shop')]).toEqual([true, true, 1])
  expect(whole.parts.filter((p) => p.props['aria-current']).map((p) => p.props.href)).toEqual(['/containers?find=docker-shop%2F'])
  expect(view('docker-gone').text).toContain('找不到這個 container')
})

it('Containers 的詳細：右邊的資訊可以收合，換別的 container 還是收著', () => {
  given([])
  const id = '3b2b954afc6b165fe353208e0faba7f840af58eef61c484cb62cea538ba47468'
  const all = found([crate('db', { image: 'docker.io/library/postgres:18' }), crate('cache')])
  const view = (find: string) => open(<CrateDetail find={find} found={all} look={() => {}} />)
  const shown = view('docker-db')
  expect([shown.count('aria-label', '收合資訊'), shown.count('className', 'crate-info'), shown.text.includes('postgres:18')]).toEqual([1, 1, true])
  shown.parts.find((p) => p.props['aria-label'] === '收合資訊')!.props.onClick()
  for (const find of ['docker-db', 'docker-cache']) {
    const hidden = view(find)
    expect([hidden.count('aria-label', '展開資訊'), hidden.count('className', 'crate-info'), hidden.count('aria-label', '停止 ' + find.slice(7))]).toEqual([1, 0, 1])
  }
  expect([shortId(id), shortId('shop_db')]).toEqual(['3b2b954afc6b…', 'shop_db']) // docker 自己取的編號
})

it('左邊那一欄可以收合：只留圖示，清單要按了才出現，收合會記住', () => {
  given([site('blog')], {}, [shop()])
  const draw = () => open(<Sidebar currentPath="/" page="home" problems={2} />)
  const inert = (screen: ReturnType<typeof draw>, name: string) => Boolean(screen.find('className', name).inert)
  const wide = draw()
  expect([wide.find('className', 'side')['data-narrow'], inert(wide, 'side-list'), inert(wide, 'pages rail')]).toEqual([undefined, false, true])
  expect(wide.find('aria-label', '收合側邊欄')['aria-expanded']).toBe(true)
  wide.find('aria-label', '收合側邊欄').onClick()
  const narrow = draw()
  expect([narrow.find('className', 'side')['data-narrow'], inert(narrow, 'side-list'), inert(narrow, 'pages rail')]).toEqual([true, true, false])
  expect([narrow.count('aria-label', '展開側邊欄'), narrow.count('aria-label', '專案和群組'), narrow.count('aria-label', '搜尋')]).toEqual([1, 1, 1])
  expect(narrow.find('href', '/ports').title).toBe('Port 轉送') // 只剩圖示，滑過去才看得到名稱
  expect(narrow.count('aria-label', '2 項需要處理')).toBe(1)
  narrow.find('aria-label', '展開側邊欄').onClick()
  expect(fake.view.side ?? '').toBe('')
})

it('收起來的專案不留在畫面上，展開的才有網域', () => {
  const inside = (on: boolean) => open(<Slide open={on}>裡面</Slide>)
  expect([inside(true).text, inside(false).text]).toEqual(['裡面', ''])
  expect([inside(true).parts[0]!.props['data-moving'], inside(true).parts[0]!.props.inert]).toEqual([undefined, false]) // 一打開頁面就是展開的，不播動畫
})

it('「⋯」選單：下面放不下、上面放得下才往上開', () => {
  const at = (top: number) => ({ top, bottom: top + 30 })
  expect([opensUp(at(100), 200, 800), opensUp(at(700), 200, 800), opensUp(at(100), 900, 800)]).toEqual([false, true, false])
  expect(opensUp(at(700), 200, 800, 600)).toBe(false) // 只有那一塊會捲，上面被切掉也看不到
})

it('說明寫目前幾個字，太長馬上就說，貼上好幾行會變成一行', () => {
  const typed: string[] = []
  const draw = (value: string) => open(<NoteField value={value} onChange={(v) => typed.push(v)} />)
  expect([draw('賣東西的').text.includes('4 / 100'), draw('字'.repeat(101)).text.includes('說明最多 100 個字')]).toEqual([true, true])
  draw('').parts.find((p) => p.type === 'textarea')!.props.onChange({ target: { value: '第一行\r\n第二行' } })
  expect(typed).toEqual(['第一行 第二行'])
})

it('Container 頁：像網站、還沒有網域的可以直接建立', async () => {
  given([])
  const sent = record()
  const view = (over: Partial<Crate>) => open(<CratesView found={found([crate('blog', { ports: [8080], web: 8080, ...over })])} look={() => {}} />)
  const add = (over: Partial<Crate>) => view(over).menus.find((m) => m.label === '建立網域')
  await add({})!.run()
  expect(sent[0]).toContain('POST sites')
  expect(sent[0]).toContain('"domains":["blog.localhost"]')
  expect(sent[0]).toContain('"targets":["localhost:8080"]')
  expect([add({ web: 0 }), add({ state: 'stopped' })]).toEqual([undefined, undefined]) // 停著的打開之後可能自動就有
})

it('Container 頁：DevDomain 自己也列出來，只能看 log，同一塊的不能整組操作', () => {
  given([], {}, [shop()])
  const view = open(<CratesView found={found([crate('devdomain', { own: true, file: compose, project: 'devdomain' })])} look={() => {}} />)
  expect(view.text).toContain('DevDomain 本身，無法操作')
  expect([view.menus.map((m) => m.label), view.count('aria-label', '停止 devdomain')]).toEqual([['檢視 log'], 0])
})

it('Container 頁：執行中的可以開終端機、複製位址，停掉的才能刪除', async () => {
  given([], {}, [shop()])
  const sent = record()
  const view = (state: Crate['state']) => open(<CratesView found={found([crate('db', { state, ports: [5433], up: state === 'running' ? 10_800 : 0 })])} look={() => {}} />)
  const on = view('running')
  expect([on.text.includes('3 小時'), on.menus.map((m) => m.label), on.menus.find((m) => m.label === '刪除')!.disabled]).toEqual([true, ['重新啟動', '檢視 log', '開啟終端機', '編輯說明', '加到群組', '複製 localhost:5433', '刪除'], true])
  await on.menus.find((m) => m.label === '開啟終端機')!.run()
  expect(sent).toEqual(['POST host/container/terminal {"engine":"docker","name":"db"}'])
  const off = view('stopped')
  expect([off.menus.map((m) => m.label), off.menus.find((m) => m.label === '刪除')!.disabled]).toEqual([['檢視 log', '編輯說明', '加到群組', '複製 localhost:5433', '刪除'], false])
})

it('Container 頁：在很多群組裡時只寫兩個，其他的滑過去看', () => {
  withGroups([], ...['shop', 'auth', 'blog', 'admin'].map((name) => projectGroup(name, {}, { id: name, containers: [supply('db', 'running', 1)] })))
  const view = open(<CratesView found={found([crate('db')])} look={() => {}} />)
  expect([view.count('href', '/group/shop'), view.text.includes('+2'), view.count('title', 'blog、admin')]).toEqual([1, true, 1])
})

it('刪除 container 時選要不要刪 volume，別人在用的不能選', () => {
  const chosen: string[][] = []
  const view = open(<VolumePicks volumes={[{ name: 'shop_db', path: '/var/lib/postgresql/data', users: [] }, { name: 'shared', path: '/cache', users: ['blog-web', 'auth-web'] }]} chosen={[]} onChange={(next) => chosen.push(next)} />)
  const boxes = view.parts.filter((p) => p.type === 'input').map((p) => p.props)
  expect(boxes.map((b) => [b.checked, b.disabled])).toEqual([[false, false], [false, true]])
  expect(view.text).toContain('blog-web、auth-web 也在使用')
  boxes[0].onChange({ target: { checked: true } })
  expect(chosen).toEqual([['shop_db']])
})

it('從檔案建立的：還沒建立、建置中、失敗和改過，各有各的按鈕', async () => {
  given([], {}, [shop()])
  const sent = record()
  const view = (over: Partial<StackState>, containers: Crate[] = []) => open(<CratesView found={found(containers, { stacks: [stack('web', over)] })} look={() => {}} />)
  const fresh = view({})
  expect([fresh.text.includes('尚未建立'), fresh.count('aria-label', '啟動 web'), fresh.menus.map((m) => m.label)]).toEqual([true, 1, ['設定', '重新建置', '下載新版 image', '檢視建置 log', '編輯說明', '加到群組', '開啟資料夾', '從清單移除']])
  const busy = view({ doing: 'build', line: '#7 RUN npm ci' })
  expect([busy.text.includes('建置中'), busy.text.includes('#7 RUN npm ci'), busy.count('aria-label', '啟動 web')]).toEqual([true, true, 0])
  await busy.find('aria-label', '停止 web').onClick()
  const pulls = [{ name: 'postgres:18', done: 5_000_000, total: 20_000_000, part: 0.25, ended: false }]
  const loading = view({ doing: 'pull', line: 'Image postgres:18 Pulling', pulls })
  expect([loading.text.includes('postgres:18'), loading.text.includes('5.0 MB / 20 MB'), loading.text.includes('Pulling'), loading.count('aria-label', '取消下載 web 的 image')]).toEqual([true, true, false, 1])
  const swap = view({ doing: 'renew' }) // 換到一半不能停
  expect([swap.text.includes('重新建立中'), swap.count('aria-label', '停止 web'), swap.count('aria-label', '取消下載 web 的 image')]).toEqual([true, 0, 0])
  const bad = view({ wrong: 'ERROR: npm ci failed' })
  expect([bad.text.includes('web 啟動失敗'), bad.text.includes('ERROR: npm ci failed'), bad.text.includes('重試')]).toEqual([true, true, true])
  const lost = view({ wrong: 'postgres:18: manifest unknown', unloaded: true }) // 原本的 container 還在，重試也是重新下載
  expect([lost.text.includes('web 的 image 下載失敗'), lost.text.includes('啟動失敗')]).toEqual([true, false])
  await lost.parts.find((p) => p.type === 'button' && open(p).text === '重試')!.props.onClick()
  const mine = crate('web', { file: stack('web').file, project: 'web', service: 'app' })
  const old = view({ changed: true }, [mine])
  expect(old.text).toContain('檔案或設定已修改，套用後生效。')
  await old.find('aria-label', '套用 web 的修改').onClick()
  expect(old.menus.filter((m) => m.label === '刪除').map((m) => m.disabled)).toEqual([true, true])
  expect(view({ gone: true, builds: false }).menus.some((m) => m.label === '重新建置')).toBe(false)
  expect(sent).toEqual(['POST host/stack/t-web/cancel {}', 'POST host/stack/t-web/pull {}', 'POST host/stack/t-web/apply {}'])
})

it('從 Dockerfile 建立時只問檔案裡沒有的，compose 檔問服務和變數', () => {
  given([], {}, [shop()])
  const changed: object[] = []
  const draw = (read: StackRead) => open(<StackFields value={filled('/work/x', 'docker', read)} read={read} errors={{}} onChange={(part) => changed.push(part)} />)
  const file = draw({ name: 'web', envFile: true, dockerfile: { ports: [3000], keep: [], stages: ['prod'], args: [{ name: 'API_URL', default: 'http://x', required: false, set: false }] } })
  for (const word of ['環境變數', '讀取 .env', '保留的資料夾', '建置階段', 'API_URL']) expect(file.text).toContain(word)
  expect(file.text).not.toContain('要啟動的服務')
  const compose = draw({ name: 'shop', services: [{ name: 'db', image: 'postgres:18', builds: false, profiles: [] }, { name: 'seed', image: '', builds: true, profiles: ['tools'] }], variables: [{ name: 'DB_PASSWORD', default: '', required: true, set: false }, { name: 'TZ', default: 'UTC', required: false, set: true }] })
  for (const word of ['要啟動的服務', 'postgres:18', 'profile: tools', 'DB_PASSWORD', '必填']) expect(compose.text).toContain(word)
  expect(compose.text).not.toContain('保留的資料夾')
  expect(compose.count('placeholder', '已設定')).toBe(1) // 已經有值的不顯示是什麼
  compose.parts.filter((p) => p.type === 'input' && p.props.type === 'checkbox')[1]!.props.onChange({ target: { checked: true } })
  expect(changed).toEqual([{ services: ['db', 'seed'] }])
})

it('compose 檔的變數：還沒有值的直接列，已經有值的收合起來，填錯時自己打開', () => {
  given([], {}, [shop()])
  const arg = (name: string, over: object = {}) => ({ name, default: '', required: false, set: false, ...over })
  const read = { name: 'shop', services: [], variables: [arg('DB_PASSWORD', { required: true }), arg('EXTRA'), arg('TZ', { set: true }), arg('WEB_PORT', { default: '8080' })] }
  const draw = (values: Record<string, string> = {}, errors: Record<string, string> = {}) => {
    const all = open(<StackFields value={{ ...filled('/work/x', 'docker', read), values }} read={read} errors={errors} onChange={() => {}} />)
    const fold = all.parts.find((p) => p.type === 'details')
    return { all, fold, inside: fold ? open(fold).text : '' }
  }
  const { all, fold, inside } = draw({ WEB_PORT: '9090' })
  expect(['DB_PASSWORD', 'EXTRA', 'TZ', 'WEB_PORT'].map((name) => [all.text.includes(name), inside.includes(name)])).toEqual([[true, false], [true, false], [true, true], [true, true]])
  expect([fold!.props.open, inside.includes('已修改 1 項')]).toEqual([false, true]) // 填過的收起來也看得出來
  expect(draw({}, { 'values.TZ': '只能有一行' }).fold!.props.open).toBe(true)
  const none = { ...read, variables: [arg('DB_PASSWORD')] }
  expect(open(<StackFields value={filled('/work/x', 'docker', none)} read={none} errors={{}} onChange={() => {}} />).count('className', 'section')).toBe(0)
})

it('選到已經新增過的檔案時說是哪一個，也可以另外新增一組', () => {
  given([], {}, [shop()])
  let another = 0
  const note = open(<AlreadyAdded name="shop" onAnother={() => another++} />)
  expect(note.text).toContain('這個檔案已新增為 shop。')
  note.parts.find((p) => p.type === 'button')!.props.onClick()
  expect([note.text.includes('另外新增一組'), another]).toEqual([true, 1])
})

it('總覽的「需要處理」列出建立失敗的 container，正在下載的不算', () => {
  given([site('shop')])
  ;(fake.shared as Shared).state!.host.state!.stacks = [stack('web', { wrong: 'port is already allocated' })]
  const { text } = open(<OverviewPage />)
  expect([text.includes('需要處理'), text.includes('port is already allocated')]).toEqual([true, true])
  ;(fake.shared as Shared).state!.host.state!.stacks = [stack('web', { doing: 'pull' })]
  expect(open(<OverviewPage />).text).not.toContain('需要處理')
})

it('Container 頁：沒有東西時說原因，關著的 WSL 可以打開', async () => {
  given([])
  const view = (what: Containers, look: (distro?: string) => unknown = () => {}) => open(<CratesView found={what} look={look} />)
  expect(view(found([], { engines: [] })).text).toContain('docker 和 podman 都未執行')
  expect(view(found([])).text).toContain('尚無 container')
  const woken: (string | undefined)[] = []
  record()
  const list = view(found([], { engines: [], asleep: ['Debian'] }), (distro) => woken.push(distro))
  await list.find('aria-label', '啟動 WSL Debian').onClick()
  expect([list.text.includes('都未執行'), woken]).toEqual([false, ['Debian']])
})

it('要選的專案很多時才有搜尋，已經勾選的不會因為搜尋而取消', () => {
  const many = Array.from({ length: 9 }, (_, i) => project({ id: `p${i}`, name: i === 3 ? 'auth' : `shop-${i}`, folder: `C:\\work\\p${i}` }))
  given([])
  const chosen: string[][] = []
  const picks = (projects: Project[]) => open(<ProjectPicks projects={projects} chosen={['p1']} onChange={(next) => chosen.push(next)} />)
  expect([picks(many.slice(0, 8)).count('type', 'search'), picks(many).count('type', 'search')]).toEqual([0, 1])
  picks(many).parts.filter((p) => p.type === 'input' && p.props.type === 'checkbox')[3]!.props.onChange({ target: { checked: true } })
  expect(chosen).toEqual([['p1', 'p3']])
})

it('讀不到 log 時過一下再讀，停掉的也一樣，關掉自動更新就不讀', () => {
  expect(readAgain(true, 2000, false)).toBe(2000)
  expect(readAgain(true, null, false)).toBeNull() // 停掉的讀一次就好
  expect(readAgain(true, null, true)).toBe(2000)
  expect(readAgain(false, 2000, true)).toBeNull()
})
