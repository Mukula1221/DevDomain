import { before, copyDomain, currentCopy, hostOf, mainServer, missing, narrow, ours, runningServer, serverDomain, serverTitle } from './projects'
import { describeAction, isLocalTarget, localPorts, siteUrl } from './sites'
import type { Action, AppState, Project, ProjectServer, Reach, Site } from './types'

/** 狀態的圓點要用哪一種：在跑、正在變、沒有在跑、暫停、有問題。 */
type Tone = 'on' | 'moving' | 'off' | 'paused' | 'bad'

export interface Status {
  tone: Tone
  text: string
}

/** 左邊清單的一列：自己新增的網域，或自動接上的專案。 */
export interface Item extends Status {
  /** 存成自己新增的之後，編號不變，移到上面時才接得上動畫。 */
  key: string
  path: string
  domain: string
  url: string
  /** 右邊的小字：用哪個分支，或開在哪個 port。 */
  hint: string
  site?: Site
  /** 接到哪個專案，只看得到這一列管的 server。 */
  project?: Project
  /** 代表整個專案，下面就不再列一次。 */
  whole: boolean
}

/** 開著、但是認不出專案的 server，還沒有網域。 */
export interface Stray {
  pid: number
  port: number
  command: string
  hidden: boolean
  path: string
}

const paused: Status = { tone: 'paused', text: '暫停中' }

/** 專案的某個 server 現在的狀態。分支沒開的會用主資料夾的。 */
export function serverStatus(project: Project, server: ProjectServer): Status {
  if (server.away) return { tone: 'on', text: `用 ${hostOf(server.remote)}` }
  const running = runningServer(project, server.path)
  if (running?.state === 'running') return { tone: 'on', text: '在跑' }
  if (running) return { tone: 'moving', text: running.state === 'starting' ? '啟動中' : '停止中' }
  const failed = project.failures.find((f) => f.copy === project.now && f.path === server.path)
  if (failed) return { tone: 'bad', text: failed.ran ? '自己停掉了' : '沒有啟動成功' }
  return { tone: 'off', text: '沒有在跑' }
}

export function projectStatus(project: Project): Status {
  if (project.off) return paused
  const all = project.servers.map((s) => ({ ...serverStatus(project, s), title: serverTitle(project, s) }))
  // 正在變的最想知道，再來是壞掉的。不是每個 server 都這樣時，寫出是哪一個
  for (const tone of ['moving', 'bad', 'on'] as const) {
    const found = all.filter((s) => s.tone === tone)
    if (found.length > 0) return { tone, text: (found.length < all.length ? before(found.map((s) => s.title).join('、')) : '') + found[0]!.text }
  }
  return { tone: 'off', text: project.gone ? '找不到資料夾' : '沒有在跑' }
}

/** 目標用 https 或有好幾個時，container 自己連這台電腦，server 開在 ::1 就連不到。 */
export const isDirect = (a: Action) => a.type === 'proxy' && a.targets.some(isLocalTarget) && (a.scheme !== 'http' || a.targets.length > 1)

/** 接到這台電腦的一個 port 時，可以改成從 DevDomain 啟動。回傳是哪個 port，不行就是 0。 */
export const launchPort = (site: Site, host: AppState['host']): number =>
  site.id !== '' && host.online && !isDirect(site) && site.targets.length === 1 ? (localPorts({ ...site, rules: [] })[0] ?? 0) : 0

/** 連不到背景程式時 projects 是 undefined，專案還在，只是看不到。 */
function actionStatus(action: Action, reach: Record<string, Reach>, projects: Project[] | undefined): Status {
  if (action.type === 'project') {
    if (!projects) return { tone: 'off', text: '現在看不到狀態' }
    const project = projects.find((p) => p.id === action.project)
    const server = project?.servers.find((s) => s.path === action.server)
    if (!project || !server) return { tone: 'off', text: '專案不在清單上' }
    return project.off ? paused : serverStatus(project, server)
  }
  if (action.type !== 'proxy') return { tone: 'on', text: '正常' }
  const known = action.targets.map((t) => reach[t])
  if (known.includes('ok')) return { tone: 'on', text: '在跑' }
  if (known.some((r) => !r)) return { tone: 'off', text: '檢查中' }
  if (action.targets.some(isLocalTarget)) return { tone: 'off', text: isDirect(action) ? '連不到' : 'server 還沒開' }
  return { tone: 'bad', text: known.every((r) => r === 'unresolved') ? '找不到這台主機' : '連不到' }
}

/** 這筆網域代表哪個專案。接到後端這種次要 server 的只管那一個，整個專案還是留在下面。 */
function projectOf(site: Site, projects: Project[], sites: Site[]): { project?: Project; whole: boolean } {
  const project = site.type === 'project' ? projects.find((p) => p.id === site.project) : undefined
  if (!project?.servers.some((s) => s.path === site.server)) return { whole: false }
  if (mainServer(project)?.path !== site.server) return { project: narrow(project, [site.server]), whole: false }
  // 其他 server 也有自己的網域時，各管各的
  const rest = project.servers.map((s) => s.path).filter((path) => path === site.server || !sites.some((s) => s.type === 'project' && s.project === project.id && s.server === path))
  return { project: rest.length < project.servers.length ? narrow(project, rest) : project, whole: true }
}

/** 代表這個專案的那一列。 */
export const isWhole = (item: Item, id: string) => item.whole && item.project?.id === id

/** 剛開好的是哪一列管的。好幾列都管得到時，選管得最少的。 */
export const itemStarted = (items: Item[], id: string, servers: string[]): Item | undefined =>
  items.filter((i) => i.project?.id === id && servers.every((path) => i.project!.servers.some((s) => s.path === path))).toSorted((a, b) => a.project!.servers.length - b.project!.servers.length)[0] ?? items.find((i) => isWhole(i, id))

const portOf = (site: Site) => (site.type === 'proxy' && isLocalTarget(site.targets[0] ?? '') ? site.targets[0]!.split(':')[1]! : '')

function hintOf(project: Project): string {
  const now = currentCopy(project)
  if (!now) return ''
  if (now.key !== 'main') return now.title
  return `${runningServer(project, mainServer(project)?.path ?? '')?.ports[0] ?? ''}`
}

export function itemsOf(state: AppState): { own: Item[]; auto: Item[]; stray: Stray[] } {
  const { app, config, reach, host } = state
  const known = host.state?.projects
  const projects = known ?? []
  const own = (config?.sites ?? []).map((site): Item => {
    const { project, whole } = projectOf(site, projects, config!.sites)
    const status = config?.paused || site.paused ? paused : project ? projectStatus(project) : actionStatus(site, reach, known)
    return { key: whole ? project!.id : site.id, whole, path: `/site/${site.id}`, domain: site.domains[0] ?? '', url: siteUrl(site, app), hint: project ? hintOf(project) : portOf(site), site, project, ...status }
  })
  const moved = new Set(own.filter((i) => i.whole).map((i) => i.project!.id))
  const auto = projects
    .filter((p) => !moved.has(p.id))
    .map((project): Item => {
      const domain = serverDomain(project, mainServer(project))
      return { key: project.id, whole: true, path: `/project/${project.id}`, domain, url: secureUrl(domain, app.httpsPort), hint: hintOf(project), project, ...(config?.paused ? paused : projectStatus(project)) }
    })
  const done = new Set((config?.sites ?? []).flatMap(localPorts)) // 已經有網域接過去了
  const stray = (host.state?.unknown ?? []).filter((u) => !done.has(u.port)).map((u) => ({ ...u, path: `/server/${u.port}` }))
  return { own, auto, stray }
}

/** 在跑的會排前面，但是頁面開著時順序不變。不然按下「啟動」的瞬間，滑鼠底下會變成別的專案。 */
export function steady(old: Item[], fresh: Item[]): Item[] {
  const at = (i: Item) => {
    const known = old.findIndex((o) => o.key === i.key)
    return known < 0 ? old.length : known
  }
  return fresh.toSorted((a, b) => at(a) - at(b))
}

/** 剛開好的那一份要打開哪個網址。目前使用的用平常的網域，其他分支用固定接到那一份的。 */
export function launchUrl(project: Project, copy: string, servers: string[], item: Item | undefined, httpsPort: number): string {
  const main = mainServer(project)
  const server = servers.includes(main?.path ?? '') ? main : project.servers.find((s) => s.path === servers[0])
  if (copy !== project.now) return secureUrl(copyDomain(project, copy, server), httpsPort)
  return item && server === main ? item.url : secureUrl(serverDomain(project, server), httpsPort)
}

export const secureUrl = (domain: string, httpsPort: number) => `https://${domain}${httpsPort === 443 ? '' : `:${httpsPort}`}`

/** 清單上只寫 shop，其他結尾才寫完整。 */
export const shortName = (domain: string) => domain.replace(/\.localhost$/, '')

export const matches = (item: Item, words: string) =>
  [item.domain, item.site?.name, ...(item.site?.domains ?? []), item.hint, item.project?.name, item.project?.title, ...(item.project?.folders ?? []).flatMap((f) => [f.title, f.branch])].join(' ').toLowerCase().includes(words)

/** 線路圖的一條線：從網域或路徑，接到哪個 server。 */
export interface Line extends Status {
  key: string
  from: string
  /** 從上一條線分出去的路徑規則，沒有自己的網址。 */
  url?: string
  /** 同一條線的其他網域。 */
  also: string[]
  to: string
  detail: string
  /** 這條線接到專案的哪個 server。 */
  server?: ProjectServer
}

export function linesOf(item: Item, state: AppState): Line[] {
  const { app, config, reach } = state
  const projects = state.host.state?.projects ?? []
  const lines: Line[] = []
  const toServer = (project: Project, server: ProjectServer) => ({
    to: serverTitle(project, server),
    detail: server.away ? '' : (runningServer(project, server.path)?.ports.join('、') ?? ''),
    server,
    ...(project.off ? paused : serverStatus(project, server)),
  })
  const target = (a: Action) => {
    const mine = item.project?.id === a.project && item.project.servers.some((s) => s.path === a.server)
    const project = mine ? item.project : projects.find((p) => p.id === a.project)
    const server = project?.servers.find((s) => s.path === a.server)
    if (a.type === 'project' && project && server) return item.project?.id === project.id ? toServer(project, server) : { ...toServer(project, server), to: `${project.name} 的${serverTitle(project, server)}` }
    return { to: describeAction(a), detail: '', ...actionStatus(a, reach, state.host.state?.projects) }
  }
  const { site, project } = item
  if (site) {
    lines.push({ key: site.id, from: item.domain, url: item.url, also: site.domains.slice(1), ...target(site) })
    for (const r of site.rules) lines.push({ key: site.id + r.path, from: r.path, also: [], ...target(r) })
  }
  for (const server of project?.servers ?? []) {
    const domain = serverDomain(project!, server)
    if (site?.domains.includes(domain)) continue
    lines.push({ key: `${project!.id}/${server.path}`, from: domain, url: secureUrl(domain, app.httpsPort), also: [], ...toServer(project!, server) })
  }
  return config?.paused || site?.paused ? lines.map((l) => ({ ...l, ...paused })) : lines
}

/** 一個請求走哪一條線。路徑規則比較長的優先，跟後端一樣。 */
export function lineOf(item: Item, { host, uri }: { host: string; uri: string }): string | null {
  const { site, project } = item
  if (site && ownsHost(site, host)) {
    const path = uri.replace(/[?#].*$/, '')
    const rule = site.rules.filter((r) => path === r.path || path.startsWith(`${r.path}/`)).sort((a, b) => b.path.length - a.path.length)[0]
    return site.id + (rule?.path ?? '')
  }
  const server = project?.servers.find((s) => serverDomain(project, s) === host)
  return server ? `${project!.id}/${server.path}` : null
}

const ownsHost = (site: Site, host: string) => site.domains.some((d) => d === host || (d.startsWith('*.') && host.endsWith(d.slice(1))))

/** 連線記錄裡的網域是哪一列的。完全一樣的優先，分支的網域也算專案的。 */
export function itemOfHost(items: Item[], host: string): Item | undefined {
  return (
    items.find((i) => i.site?.domains.includes(host)) ??
    items.toSorted((a, b) => Number(b.whole) - Number(a.whole)).find((i) => i.project?.servers.some((s) => serverDomain(i.project!, s) === host)) ??
    items.find((i) => i.site && ownsHost(i.site, host)) ??
    items.find((i) => i.whole && i.project!.folders.some((f) => i.project!.servers.some((s) => copyDomain(i.project!, f.key, s) === host)))
  )
}

/** 左邊那一列和標題旁邊的按鈕：還有沒開的就能啟動，從這裡啟動的才能停。 */
export function powerOf(project: Project): 'start' | 'stop' | null {
  if (missing(project).length > 0) return 'start'
  return ours(project).length > 0 ? 'stop' : null
}

/** 還有目標沒檢查過，或有 server 正在啟動。畫面要問得勤一點，狀態才會早點出來。 */
export function isSettling(state: AppState): boolean {
  const projects = state.host.state?.projects ?? []
  if (projects.some((p) => p.copies.some((c) => c.servers.some((s) => s.state !== 'running')))) return true
  if (!state.config || state.config.paused) return false
  return state.config.sites.some((s) => !s.paused && [s, ...s.rules].some((a) => a.type === 'proxy' && a.targets.some((t) => !state.reach[t])))
}
