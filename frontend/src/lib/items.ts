import { idOf } from './crates'
import { list, t } from './lang'
import { copyDomain, hostOf, mainServer, missing, narrow, openPort, runningServer, serverDomain, serverTitle } from './projects'
import { dials, hasFolder, isLocalTarget, isOnComputer, localPorts, siteUrl } from './sites'
import { activeTargets } from './targets'
import type { Action, AppState, Container, Failure, Project, ProjectServer, Reach, RunningServer, Site } from './types'

/** 狀態的圓點要用哪一種：在跑、正在變、沒有在跑、暫停、有問題。 */
type Tone = 'on' | 'moving' | 'off' | 'paused' | 'bad'

export interface Status {
  tone: Tone
  text: string
  /** 有地方不對，text 寫了是哪裡，例如哪個目標沒有回應。 */
  wrong?: true
}

/** 一個網域：存過的，專案自動的，或 container 的。 */
export interface Item extends Status {
  /** 自動的網域存起來之後，編號不變。 */
  key: string
  path: string
  domain: string
  url: string
  /** 右邊的小字，開在哪個 port，例如 :3000。 */
  hint: string
  site?: Site
  /** 接到哪個專案，只看得到這一列管的 server。 */
  project?: Project
  /** 代表整個專案，不用再列自動的網域。 */
  whole: boolean
  container?: Container
  /** 伺服器自動有的網域，左邊的清單上沒有自己的一列。改了設定才會存成一筆。 */
  derived?: true
}

export interface Items {
  own: Item[]
  auto: Item[]
  /** docker 和 podman 開的。 */
  boxes: Item[]
}

/** 全部的網域。看記錄時要都看過，才知道是誰的。 */
export const allOf = ({ own, auto, boxes }: Items): Item[] => [...own, ...auto, ...boxes]

/** 開著、但是認不出專案的 server，還沒有網域。 */
export interface Stray {
  pid: number
  port: number
  command: string
  hidden: boolean
  path: string
}

export const paused = (): Status => ({ tone: 'paused', text: t('已暫停') })

const stopped = (): Status => ({ tone: 'off', text: t('未執行') })

/** 一個伺服器現在怎樣。failed 是上一次沒開成功。 */
export function stateOf(running: RunningServer | undefined, failed: Failure | undefined): Status {
  if (running?.state === 'running') return { tone: 'on', text: t('執行中') }
  if (running) return { tone: 'moving', text: running.state === 'starting' ? t('啟動中') : t('停止中') }
  return failed ? { tone: 'bad', text: failed.ran ? t('異常停止') : t('啟動失敗') } : stopped()
}

/** 好幾個伺服器合起來怎麼說。正在變的最想知道，再來是壞掉的。不是每個都這樣時，寫出是哪一個。 */
export function sumUp(all: (Status & { title: string })[]): Status {
  for (const tone of ['moving', 'bad', 'on'] as const) {
    const found = all.filter((s) => s.tone === tone)
    if (found.length > 0) return { tone, text: found.length < all.length ? t('{names}{state}｜例如 web 啟動中', list(found.map((s) => s.title)), found[0]!.text) : found[0]!.text }
  }
  return stopped()
}

/** 專案的某個 server 現在的狀態。分支沒開的會用主資料夾的。 */
export function serverStatus(project: Project, server: ProjectServer): Status {
  if (server.away) return { tone: 'on', text: t('使用{host}', hostOf(server.remote)) }
  return stateOf(runningServer(project, server.path), project.failures.find((f) => f.copy === project.now && f.path === server.path))
}

export function projectStatus(project: Project): Status {
  if (project.off) return paused()
  const all = sumUp(project.servers.map((s) => ({ ...serverStatus(project, s), title: serverTitle(project, s) })))
  return all.tone === 'off' && project.gone ? { tone: 'off', text: t('找不到資料夾') } : all
}

/** 目標用 https 時，container 自己連這台電腦，server 開在 ::1 就連不到。 */
const isDirect = (a: Action) => a.type === 'proxy' && a.targets.some(isLocalTarget) && a.scheme !== 'http'

/** 接到這台電腦的一個 port 時，可以改成從 DevDomain 啟動。回傳是哪個 port，不行就是 0。 */
export const launchPort = (site: Site, host: AppState['host']): number =>
  site.id !== '' && host.online && !isDirect(site) && site.targets.length === 1 ? (localPorts({ ...site, rules: [] })[0] ?? 0) : 0

const wrong = (tone: Tone, text: string): Status => ({ tone, text, wrong: true })
const checking = (): Status => ({ tone: 'off', text: t('檢查中') })

/** 哪幾個目標不對，原因一樣的寫在一起。 */
function troubleOf(targets: string[], reach: Record<string, Reach>): string {
  const say = (states: Reach[], words: (names: string, several: boolean) => string) => {
    const found = targets.filter((t) => states.includes(reach[t]!))
    return found.length > 0 ? words(list(found), found.length > 1) : ''
  }
  return [
    say(['unresolved'], (names, several) => (several ? t('找不到主機{names}', names.replace(/:\d+/g, '')) : t('找不到主機{names}', names.replace(/:\d+/g, '')))),
    say(['hidden'], (names) => t('無法連線到{names}', names)),
    say(['refused', 'timeout'], (names, several) => (several ? t('{names}都沒有回應', names) : t('{names}沒有回應', names))), // 少了「都」，看起來像只有最後一個
  ]
    .filter(Boolean)
    .join(t('，'))
}

/** 連不到背景程式時 projects 是 undefined，專案還在，只是看不到。 */
function actionStatus(action: Action, reach: Record<string, Reach>, projects: Project[] | undefined): Status {
  if (action.type === 'project') {
    if (!projects) return wrong('off', t('無法取得狀態'))
    const project = projects.find((p) => p.id === action.project)
    const server = project?.servers.find((s) => s.path === action.server)
    if (!project || !server) return wrong('off', t('專案不在清單中'))
    return project.off ? paused() : serverStatus(project, server)
  }
  if (hasFolder(action) && isOnComputer(action.folder)) {
    const state = reach[action.folder]
    if (!projects) return wrong('off', t('無法取得狀態'))
    if (state !== 'ok') return state ? wrong('off', t('找不到{folder}', action.folder)) : checking()
  }
  if (!dials(action)) return { tone: 'on', text: t('正常') }
  const targets = activeTargets(action)
  const known = targets.map((t) => reach[t])
  const trouble = troubleOf(targets, reach)
  if (known.includes('ok')) return trouble ? wrong('on', t('執行中，{trouble}', trouble)) : { tone: 'on', text: t('執行中') }
  if (known.some((r) => !r)) return checking()
  return wrong(known.includes('unresolved') ? 'bad' : 'off', trouble)
}

/** 這筆網域代表哪個專案。接到後端這種次要 server 的只管那一個，整個專案還是留在下面。 */
function projectOf(site: Site, projects: Project[], sites: Site[]): { project?: Project; whole: boolean } {
  const project = site.type === 'project' ? projects.find((p) => p.id === site.project) : undefined
  if (!project?.servers.some((s) => s.path === site.server)) return { whole: false }
  const first = sites.find((s) => s.type === 'project' && s.project === project.id && s.server === site.server)
  if (mainServer(project)?.path !== site.server || first!.id !== site.id) return { project: narrow(project, [site.server]), whole: false }
  // 其他 server 也有自己的網域時，各管各的
  const rest = project.servers.map((s) => s.path).filter((path) => path === site.server || !sites.some((s) => s.type === 'project' && s.project === project.id && s.server === path))
  return { project: rest.length < project.servers.length ? narrow(project, rest) : project, whole: true }
}

/** 代表這個專案的那一列。 */
export const isWhole = (item: Item, id: string) => item.whole && item.project?.id === id

/** 剛開好的是哪一列管的。好幾列都管得到時，選管得最少的。 */
export const itemStarted = (items: Item[], id: string, servers: string[]): Item | undefined =>
  items.filter((i) => i.project?.id === id && servers.every((path) => i.project!.servers.some((s) => s.path === path))).toSorted((a, b) => a.project!.servers.length - b.project!.servers.length)[0] ?? items.find((i) => isWhole(i, id))

const siteHint = (site: Site) => localPorts({ ...site, rules: [] }).map((port) => `:${port}`).join(t('、'))

export function hintOf(project: Project): string {
  const main = mainServer(project)
  const running = main && runningServer(project, main.path)
  const port = running && !main.away ? openPort(project, main, running) : 0
  return port > 0 ? `:${port}` : ''
}

function boxStatus({ domain, running, note }: Container, own: Item[]): Status {
  if (!domain) return wrong('off', note)
  if (own.some((i) => i.site!.domains.includes(domain))) return wrong('off', t('{domain}已由自訂網域使用', domain))
  return running ? { tone: 'on', text: t('執行中') } : stopped()
}

export function itemsOf(state: AppState): Items & { stray: Stray[] } {
  const { app, config, reach, host } = state
  const known = host.state?.projects
  const projects = known ?? []
  const own = (config?.sites ?? []).map((site): Item => {
    const { project, whole } = projectOf(site, projects, config!.sites)
    const status = config?.paused || site.paused ? paused() : project ? projectStatus(project) : actionStatus(site, reach, known)
    return { key: whole ? project!.id : site.id, whole, path: `/site/${site.id}`, domain: site.domains[0] ?? '', url: siteUrl(site, app), hint: project ? hintOf(project) : siteHint(site), site, project, ...status }
  })
  const moved = new Set(own.filter((i) => i.whole).map((i) => i.project!.id))
  const auto = projects
    .filter((p) => !moved.has(p.id))
    .map((project): Item => {
      const domain = serverDomain(project, mainServer(project))
      return { key: project.id, whole: true, path: `/auto/${project.id}`, domain, url: secureUrl(domain, app.httpsPort), hint: hintOf(project), project, ...(config?.paused ? paused() : projectStatus(project)) }
    })
  const done = new Set((config?.sites ?? []).flatMap(localPorts)) // 已經有網域接過去了
  const stray = (host.state?.unknown ?? []).filter((u) => !done.has(u.port)).map((u) => ({ ...u, path: `/server/${u.port}` }))
  const boxes = (host.state?.containers ?? []).filter((c) => !done.has(c.port)).map((container): Item => {
    const { name, engine, domain, port } = container
    return {
      key: `c-${engine}-${name}`, whole: false, path: `/container/${idOf({ engine, name })}`, domain: domain || name, url: domain ? secureUrl(domain, app.httpsPort) : '', hint: port > 0 ? `:${port}` : '', container,
      ...(config?.paused ? paused() : boxStatus(container, own)),
    }
  })
  return { own, auto, boxes, stray }
}

/** 專案的伺服器自動有的網域。已經有人用同一個名稱時是那一筆。id 是專案的編號和伺服器，中間用冒號。 */
export function serverPage(id: string, { app, config, host }: AppState, own: Item[]): Item | undefined {
  const at = id.indexOf(':')
  const project = at > 0 ? host.state?.projects.find((p) => p.id === id.slice(0, at)) : undefined
  const server = project?.servers.find((s) => s.path === decodeURIComponent(id.slice(at + 1)))
  if (!project || !server) return undefined
  const domain = serverDomain(project, server)
  const alone = narrow(project, [server.path])
  return (
    own.find((i) => i.site!.domains.includes(domain)) ??
    { key: `${project.id}:${server.path}`, whole: false, path: serverPath(project, server), domain, url: secureUrl(domain, app.httpsPort), hint: hintOf(alone), project: alone, derived: true, ...(config?.paused || project.off ? paused() : serverStatus(project, server)) }
  )
}

export const serverPath = (project: Project, server: ProjectServer) => `/auto/${project.id}:${encodeURIComponent(server.path)}`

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

/** 畫面上怎麼稱呼。整個專案用專案的名稱，不一定跟網域一樣。 */
export const nameOf = (item: Item) => (item.path.startsWith('/project/') ? item.project!.name : shortName(item.domain))

/** 使用者寫的說明。代表整個專案的是專案的，其他是網域自己的。 */
export const noteOf = (item: Item): string => (item.path.startsWith('/project/') ? item.project!.note : item.site?.name) ?? ''

export const matches = (item: Item, words: string) =>
  [item.domain, item.container?.name, item.container?.image, item.site?.name, item.project?.note, ...(item.site?.domains ?? []), item.hint, item.project?.name, item.project?.title, ...(item.project?.folders ?? []).flatMap((f) => [f.title, f.branch])].join(' ').toLowerCase().includes(words)

export const ownsHost = (site: Site, host: string) => site.domains.some((d) => d === host || (d.startsWith('*.') && host.endsWith(d.slice(1))))

/** 連線記錄裡的網域是哪一列的。完全一樣的優先，分支的網域也算專案的。 */
export function itemOfHost(items: Item[], host: string): Item | undefined {
  return (
    items.find((i) => i.site?.domains.includes(host)) ??
    items.find((i) => i.container?.domain === host) ??
    items.toSorted((a, b) => Number(b.whole) - Number(a.whole)).find((i) => i.project?.servers.some((s) => serverDomain(i.project!, s) === host)) ??
    items.find((i) => i.site && ownsHost(i.site, host)) ??
    items.find((i) => i.whole && i.project!.folders.some((f) => i.project!.servers.some((s) => copyDomain(i.project!, f.key, s) === host)))
  )
}

/** 左邊那一列的按鈕：還有沒開的就能啟動，從這裡啟動的才能停。 */
export function powerOf(project: Project): 'start' | 'stop' | null {
  if (missing(project).length > 0) return 'start'
  return project.copies.some((c) => c.servers.some((s) => s.ours)) ? 'stop' : null
}

/** 還有目標沒檢查過，或有 server 正在啟動。畫面要問得勤一點，狀態才會早點出來。 */
export function isSettling(state: AppState): boolean {
  const projects = state.host.state?.projects ?? []
  if (projects.some((p) => p.copies.some((c) => c.servers.some((s) => s.state !== 'running' && !s.stuck)))) return true // 等使用者處理的不會自己變
  if (!state.config || state.config.paused) return false
  const asked = (a: Action) => [...(dials(a) ? a.targets : []), ...(hasFolder(a) && state.host.online && isOnComputer(a.folder) ? [a.folder] : [])]
  return state.config.sites.some((s) => !s.paused && [s, ...s.rules].flatMap(asked).some((what) => !state.reach[what]))
}
