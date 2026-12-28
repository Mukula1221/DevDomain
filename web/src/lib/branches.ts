import type { Group } from './groups'
import { secureUrl, stateOf, type Status, sumUp } from './items'
import { copyDomain, hostOf, openPort, serverDomain, serverTitle } from './projects'
import { siteUrl } from './sites'
import type { AppState, Project, ProjectCopy, ProjectServer, RunningServer } from './types'

/** 一個可以打開的網址。 */
export interface Address {
  text: string
  url: string
  /** 會跟著使用中的分支換。不會的是固定打開這個分支。 */
  follows: boolean
  paused: boolean
}

/** 某個分支的一個伺服器。 */
export interface BranchServer extends Status {
  server: ProjectServer
  title: string
  running?: RunningServer
  addresses: Address[]
}

/** 主資料夾，或一個 worktree。 */
export interface Branch extends Status {
  key: string
  title: string
  /** git 的分支名稱，跟上面的名稱一樣時是空白。 */
  branch: string
  used: boolean
  /** 在跑或正在變的才有。 */
  copy?: ProjectCopy
  servers: BranchServer[]
}

/** 改用別台主機的伺服器，網址打開的是那一台。 */
export interface Remote {
  server: ProjectServer
  host: string
  /** 只有一個伺服器時不用寫是哪一個。 */
  title: string
  addresses: Address[]
}

/** 這幾個分支裡，網址會打開哪一個。使用中的沒有開就用主資料夾的，再沒有就用任何一個有開的，跟背景程式一樣。 */
const first = (project: Project, up: ProjectCopy[]): string | undefined => ([project.now, 'main'].find((key) => up.some((c) => c.key === key)) ?? up[0]?.key)

/** 某個伺服器的網址現在打開的是哪個分支的。還在啟動的，等到打得開才換過去。 */
function servedBy(project: Project, path: string): string | undefined {
  const up = (ready: boolean) => project.copies.filter((c) => c.servers.some((s) => s.path === path && !(ready && s.state === 'starting')))
  return first(project, up(true)) ?? first(project, up(false))
}

/** 一個專案的每個分支，和會打開它的網址。 */
export function branchesOf({ item, domains }: Group, { app, config }: AppState): { remotes: Remote[]; branches: Branch[] } {
  const project = item.project!
  // 剛開好的分支，可能還不在資料夾的清單上
  const rows = [...project.folders, ...project.copies.filter((c) => !project.folders.some((f) => f.key === c.key))]
  // 都沒有在跑時，網址算在使用中的那一個。只有 worktree 的專案沒有主資料夾，算在第一個
  const home = rows.find((r) => r.key === project.now)?.key ?? rows[0]?.key
  const used = first(project, project.copies) ?? home
  const taken = (domain: string) => config?.sites.some((s) => s.domains.includes(domain)) ?? false
  const blocked = (port: number) => project.conflicts.some((c) => c.port === port)
  const local = (port: number, follows: boolean): Address => ({ text: `localhost:${port}`, url: `http://localhost:${port}`, follows, paused: false })
  const automatic = (domain: string, follows: boolean): Address[] => (taken(domain) ? [] : [{ text: domain, url: secureUrl(domain, app.httpsPort), follows, paused: project.off }])

  /** 自己取的網域在前面，再來是自動的。 */
  const named = (server: ProjectServer): Address[] => [
    ...domains.flatMap(({ site }) => (site?.server === server.path ? site.domains.map((d) => ({ text: d, url: siteUrl(site, app, d), follows: true, paused: site.paused })) : [])),
    ...automatic(serverDomain(project, server), true),
  ]
  const addressesOf = (server: ProjectServer, key: string, running: RunningServer | undefined): Address[] => {
    const out = !server.away && (servedBy(project, server.path) ?? home) === key ? named(server) : []
    if (!running) return out
    const port = out.length > 0 ? openPort(project, server, running) : 0
    if (port > 0) out.push(local(port, true))
    if (out.length === 0 && blocked(server.port) && running.ports.includes(server.port)) out.push(local(server.port, false))
    // 改用別台主機時，主資料夾固定的網址也會轉過去
    if (rows.length > 1 && !(server.away && key === 'main')) out.push(...automatic(copyDomain(project, key, server), false))
    return out
  }

  return {
    remotes: project.servers
      .filter((s) => s.away)
      .map((server) => ({
        server,
        host: hostOf(server.remote),
        title: project.servers.length > 1 ? serverTitle(project, server) : '',
        addresses: [...named(server), ...(server.port && !project.off && !blocked(server.port) ? [local(server.port, true)] : [])],
      })),
    branches: rows.map(({ key, title, branch }): Branch => {
      const copy = project.copies.find((c) => c.key === key)
      const servers = project.servers.flatMap((server): BranchServer[] => {
        const running = copy?.servers.find((s) => s.path === server.path)
        if (server.away && !running) return []
        const failed = project.failures.find((f) => f.copy === key && f.path === server.path)
        return [{ server, title: serverTitle(project, server), running, addresses: addressesOf(server, key, running), ...stateOf(running, failed) }]
      })
      return { key, title, branch: branch === title ? '' : branch, used: key === used, copy, servers, ...sumUp(servers) }
    }),
  }
}
