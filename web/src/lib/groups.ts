import { hintOf, type Item, paused, projectStatus } from './items'
import type { AppState, Project, ProjectServer, Site } from './types'

/** 左邊清單的一組：一個專案，和接到它的網域。 */
export interface Group {
  /** 整個專案，看得到全部的伺服器。網址用的是第一個網域的。 */
  item: Item
  domains: Item[]
}

export interface Lists {
  /** 有存過網域的照網域的順序，其他的排在後面。 */
  groups: Group[]
  /** 沒有接到專案的網域。背景程式沒開時看不到專案，全部都在這裡。 */
  loose: Item[]
}

export function groupsOf({ own, auto }: { own: Item[]; auto: Item[] }, state: AppState): Lists {
  const linked = [...own, ...auto].filter((i) => i.project)
  const groups = [...new Set(linked.map((i) => i.project!.id))].map((id): Group => {
    const project = state.host.state!.projects.find((p) => p.id === id)!
    const domains = linked.filter((i) => i.project!.id === id).toSorted((a, b) => Number(b.whole) - Number(a.whole)) // 代表整個專案的在最前面，其他照原本的順序
    const { domain, url } = domains[0]!
    const status = domains.every((d) => d.tone === 'paused') ? paused : projectStatus(project)
    return { item: { key: `p-${id}`, path: `/project/${id}`, domain, url, hint: hintOf(project), project, whole: true, ...status }, domains }
  })
  return { groups, loose: own.filter((i) => !i.project) }
}

/** 可以調整順序的單位，內容是網域的編號：先是每個專案，再來是沒有專案的網域。專案的網域都沒有存過時不能調整。 */
export const orderOf = ({ groups, loose }: Lists): string[][] => [...groups.map((g) => g.domains).filter((all) => all.some((d) => d.site)), ...loose.map((i) => [i])].map((all) => all.flatMap((d) => d.site?.id ?? []))

/** 把第 from 個搬到 to，回傳全部網域的新順序。 */
export function moved(order: string[][], from: number, to: number): string[] {
  const next = [...order]
  next.splice(to, 0, ...next.splice(from, 1))
  return next.flat()
}

/** 按下刪除之後會發生的事，先列給使用者看。 */
export interface Removal {
  sites: Site[]
  project?: Project
  /** 一起移除的伺服器，包括啟動指令和 log。空的代表只刪網域。 */
  servers: ProjectServer[]
  /** 伺服器全部移除了，專案也不在了。 */
  whole: boolean
  /** 別的網域有哪些路徑規則會接不到。 */
  broken: string[]
  /** 要先停掉的。沒停的話，移除之後馬上又會自己出現。 */
  running: { copy: string; servers: string[] }[]
  /** 要停的裡面，有不是從 DevDomain 啟動的。 */
  others: boolean
}

const reaches = (a: { type: string; project: string; server: string }, project: Project, servers: ProjectServer[]) => a.type === 'project' && a.project === project.id && servers.some((s) => s.path === a.server)

/** 刪除一個網域，或整個專案。only 是只移除專案裡的這幾個伺服器。 */
export function removalOf(item: Item, { own, groups }: { own: Item[]; groups: Group[] }, only?: ProjectServer[]): Removal {
  const all = own.map((i) => i.site!)
  const group = groups.find((g) => g.item.project!.id === item.project?.id)
  if (!group) return { sites: item.site ? [item.site] : [], servers: [], whole: false, broken: [], running: [], others: false }
  const project = group.item.project!
  const picked = only ?? (item.key === group.item.key ? project.servers : undefined)
  // 選的是網域時，別的網域還在用的伺服器要留著
  const servers = picked ?? item.project!.servers.filter((s) => !all.some((site) => site.id !== item.site?.id && [site, ...site.rules].some((a) => reaches(a, project, [s]))))
  const sites = picked ? all.filter((site) => reaches(site, project, picked)) : item.site ? [item.site] : []
  const broken = all.filter((site) => !sites.includes(site)).flatMap((site) => site.rules.filter((r) => reaches(r, project, servers)).map((r) => site.domains[0] + r.path))
  const doomed = project.copies.map((c) => ({ copy: c.key, servers: c.servers.filter((s) => servers.some((x) => x.path === s.path)) })).filter((c) => c.servers.length > 0)
  return {
    sites, project, servers, broken,
    whole: servers.length === project.servers.length,
    running: doomed.map((c) => ({ copy: c.copy, servers: c.servers.map((s) => s.path) })),
    others: doomed.some((c) => c.servers.some((s) => !s.ours)),
  }
}

/** 伺服器的完整路徑，照那台電腦的寫法。 */
export function serverFolder({ folder }: Pick<Project, 'folder'>, { path }: Pick<ProjectServer, 'path'>): string {
  if (path === '.') return folder
  const slash = folder.includes('\\') ? '\\' : '/'
  return [folder, ...path.split('/')].join(slash)
}
