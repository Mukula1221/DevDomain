import type { Project, ProjectCopy, ProjectServer, RunningServer } from './types'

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

/** 說明每個 server 開在哪裡。還在啟動、停止中、改用別台主機的也寫出來。 */
export function portsText(project: Project, copy: Pick<ProjectCopy, 'servers'> | undefined): string {
  return project.servers
    .flatMap((server) => {
      const name = project.servers.length > 1 ? serverTitle(project, server) : ''
      if (server.away) return [`${before(name)}用 ${hostOf(server.remote)}`]
      return (copy?.servers ?? [])
        .filter((s) => s.path === server.path)
        .map((s) => [name, { running: s.ports.join('、'), starting: '啟動中', stopping: '停止中' }[s.state]].filter(Boolean).join(' '))
    })
    .join('、')
}

/** 按「啟動」會開起來的 server。暫停中的專案，背景程式不會列出缺哪些，自己算。 */
export const missing = (project: Project): ProjectServer[] =>
  project.servers.filter((s) => project.missing.includes(s.path) || (project.off && !s.skip && !s.away && !runningServer(project, s.path)))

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
