import { rebase } from './draft'
import type { Project, ProjectCopy, ProjectServer, RunningServer } from './types'

/** 專案的設定可以改的欄位。狀態一直在變，不能混在草稿裡。 */
export const editable = ({ name, redirect, with: together, servers }: Project) => ({ name, redirect, with: together, servers })
type Editable = ReturnType<typeof editable>

/** 改到一半時，從「更多操作」改用別台主機，或別的地方改過這個專案，草稿要跟著換。伺服器用路徑對應，各自合併。 */
export const followProject = (draft: Editable, before: Editable, after: Editable): Editable => ({
  ...rebase(draft, before, after),
  servers: after.servers.map((s) => {
    const [mine, old] = [draft, before].map((d) => d.servers.find((x) => x.path === s.path))
    return mine && old ? rebase(mine, old, s) : s
  }),
})

/** 伺服器的稱呼。只有一個就叫伺服器，有好幾個時用資料夾名稱，一樣的寫完整的路徑。規則跟背景程式的 ServerTitle 一樣。 */
export function serverTitle(project: Pick<Project, 'servers' | 'all' | 'folder'>, server: ProjectServer): string {
  const all = project.all ?? project.servers
  if (all.length < 2) return '伺服器'
  const nameOf = (s: ProjectServer) => (s.path === '.' ? project.folder : s.path).split(/[\\/]/).at(-1)!
  const name = nameOf(server)
  return all.some((s) => s.path !== server.path && nameOf(s) === name) ? server.path : name
}

export const hostOf = (url: string) => (URL.canParse(url) ? new URL(url).host : url)

/** 只看其中幾個 server。接到後端的網域用這個，按「啟動」才不會把前端也開起來。 */
export function narrow(project: Project, only: string[]): Project {
  const keep = <T extends { path: string }>(list: T[]) => list.filter((s) => only.includes(s.path))
  const servers = keep(project.servers)
  const [one] = servers
  // 只剩一個時一定可以啟動，就算設成不要跟專案一起啟動
  const missing = servers.length === 1 ? (one!.away || runningServer(project, one!.path) ? [] : only) : project.missing.filter((p) => only.includes(p))
  return {
    ...project, only, all: project.all ?? project.servers, servers, missing, failures: keep(project.failures), conflicts: project.conflicts.filter((c) => servers.some((s) => s.port === c.port)),
    copies: project.copies.map((c) => ({ ...c, servers: keep(c.servers) })).filter((c) => c.servers.length > 0),
  }
}

/** 用專案網域的那個 server，通常是前端。 */
export const mainServer = (project: Pick<Project, 'servers'>): ProjectServer | undefined => project.servers.find((s) => s.label === '') ?? project.servers[0]

export const serverDomain = (project: Pick<Project, 'name'>, server: ProjectServer | undefined) => `${server?.label ? `${server.label}.` : ''}${project.name}.localhost`

/** 固定接到某一份的網域，切換之後也不會變。 */
export const copyDomain = (project: Pick<Project, 'name'>, copy: string, server: ProjectServer | undefined) => serverDomain({ name: `${project.name}-${copy}` }, server)

export const currentCopy = (project: Project): ProjectCopy | undefined => project.copies.find((c) => c.key === project.now)

/** 網域現在接到哪一個。目前使用的那一份沒有開時，用主資料夾的。 */
export function runningServer(project: Project, path: string): RunningServer | undefined {
  const of = (key: string) => project.copies.find((c) => c.key === key)?.servers.find((s) => s.path === path)
  return of(project.now) ?? of('main')
}

/** 按「啟動」會開起來的 server。暫停中的專案，背景程式不會列出缺哪些，自己算。 */
export const missing = (project: Project): ProjectServer[] =>
  project.servers.filter((s) => project.missing.includes(s.path) || (project.off && !s.skip && !s.away && !runningServer(project, s.path)))

/** 沒有任何分支在用專案的網址。正在停的不算。 */
export const isIdle = (project: Project) => !project.copies.some((c) => c.servers.some((s) => s.state !== 'stopping'))

/** 使用中的伺服器從哪個 port 打得開。平常的 port 接得過來就是平常的，不然是它自己開的那一個。還不知道是 0。 */
export function openPort(project: Project, server: ProjectServer, running: RunningServer): number {
  const blocked = project.conflicts.some((c) => c.port === server.port)
  const usual = running.ports.includes(server.port) || (project.picked && !project.off && !blocked)
  return (server.port && usual ? server.port : running.ports[0]) ?? 0
}

/** 總覽寫在專案名稱後面的：哪個分支、開在哪裡。好幾個分支在跑時只寫幾個，要看哪一個的話點進去。 */
export function whereText(project: Project): string {
  const [copy, ...more] = project.copies
  if (more.length > 0) return `${project.copies.length} 個分支`
  const many = project.servers.length > 1
  const places = project.servers.flatMap((server) => {
    const name = many ? before(serverTitle(project, server)) : ''
    if (server.away) return [`${name}用 ${hostOf(server.remote)}`]
    const running = copy?.servers.find((s) => s.path === server.path)
    const port = running ? openPort(project, server, running) : 0
    return port > 0 ? [many ? name + port : `localhost:${port}`] : []
  })
  return [copy && copy.key !== 'main' ? copy.title : '', places.join('、')].filter(Boolean).join('　')
}

/** 目前使用的那一份，有哪些是從 DevDomain 啟動的。 */
export const ours = (project: Project): RunningServer[] => (currentCopy(project)?.servers ?? []).filter((s) => s.ours)

/** 某一份還沒開的 server。together 是按「啟動」會不會一起開。 */
export function startable(project: Project, key: string) {
  const up = project.copies.find((c) => c.key === key)?.servers.map((s) => s.path) ?? []
  return project.servers.filter((s) => !up.includes(s.path)).map((s) => ({ path: s.path, title: serverTitle(project, s), together: !s.skip && !s.away }))
}

/** 目前使用的那一份，有哪些 server 不是開在平常的 port。選過之後會自動接過去，不用再提。 */
export function offUsual(project: Project): number[] {
  if (project.picked) return []
  return (currentCopy(project)?.servers ?? []).flatMap((running) => {
    const usual = project.servers.find((s) => s.path === running.path)?.port
    return usual && running.state === 'running' && !running.ports.includes(usual) ? [usual] : []
  })
}

/** 每個專案的每個 server，給選單用。 */
export const serverOptions = (projects: Project[]): (readonly [string, string])[] =>
  projects.flatMap((p) => p.servers.map((s) => [encodeServer(p.id, s.path), p.servers.length > 1 ? `${p.name} 的${after(serverTitle(p, s))}` : p.name] as const))

export const encodeServer = (project: string, server: string) => JSON.stringify([project, server])
export const decodeServer = (value: string) => JSON.parse(value) as [project: string, server: string]

/** 接在中文後面的名稱。英文和數字開頭的，前面要空一格。 */
export const after = (name: string) => (/^[\x21-\x7e]/.test(name) ? ` ${name}` : name)
/** 放在中文前面的名稱。英文和數字結尾的，後面要空一格。 */
export const before = (name: string) => (/[\x21-\x7e]$/.test(name) ? `${name} ` : name)
