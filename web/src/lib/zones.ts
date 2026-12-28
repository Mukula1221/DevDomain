import type { Item } from './items'
import { missing, runningServer } from './projects'
import type { Failure, Project } from './types'

/** 要處理的一件事。兩個都沒有的，是自己新增的網域連不到別台主機。 */
export interface Trouble {
  key: string
  item: Item
  failure?: Failure
  conflict?: Project['conflicts'][number]
}

interface Zones {
  troubles: Trouble[]
  running: Item[]
  idle: Item[]
}

/** 有東西可以打開的。前端在跑、後端失敗時也算。 */
const isUp = ({ tone, project }: Item) => tone === 'on' || tone === 'moving' || (tone === 'bad' && (project?.servers.some((s) => s.away || runningServer(project, s.path)) ?? false))

/** 總覽的三區。後端有自己的網域時，同一個失敗在兩列都看得到，只列一次。 */
export function zonesOf(items: Item[]): Zones {
  const troubles = new Map<string, Trouble>()
  const add = (t: Trouble) => {
    if (!troubles.has(t.key)) troubles.set(t.key, t)
  }
  for (const item of items) {
    if (item.tone === 'paused') continue
    const { id, failures, conflicts } = item.project ?? { id: '', failures: [], conflicts: [] }
    for (const failure of failures) add({ key: failure.job, item, failure })
    for (const conflict of conflicts) add({ key: `${id}:${conflict.port}`, item, conflict })
    if (item.tone === 'bad' && failures.length === 0) add({ key: item.key, item })
  }
  return { troubles: [...troubles.values()], running: items.filter(isUp), idle: items.filter((i) => !isUp(i) && i.tone !== 'bad') }
}

/** 還沒開、也知道怎麼啟動的 server。 */
const ready = (project: Project): string[] => missing(project).filter((s) => s.command !== '' || Boolean(project.guesses[s.path])).map((s) => s.path)

/** 有 server 還沒開，而且沒有暫停、資料夾也還在。 */
const waiting = ({ tone, project }: Item): Project | undefined => (tone !== 'paused' && project && !project.gone && missing(project).length > 0 ? project : undefined)

/** 按播放鍵會跑起來的：還沒開的 server，或暫停中的網域。全部暫停時要先恢復全部，只恢復一個沒有用。 */
export function canStart(item: Item, allPaused = false): boolean {
  if (item.tone === 'paused') return !allPaused
  const project = waiting(item)
  return project !== undefined && ready(project).length > 0
}

/** 猜不出怎麼啟動，使用者也還沒填指令。 */
export function needsCommand(item: Item): boolean {
  const project = waiting(item)
  return project !== undefined && ready(project).length === 0
}

/** 啟動這個專案時，會順便開起來的其他專案。對方也有設定的話，一路算下去，跟背景程式一樣。 */
function together(id: string, projects: Project[]): Project[] {
  const all = projects.filter((p) => p.id === id)
  for (const p of all) all.push(...projects.filter((o) => p.with.includes(o.id) && !all.includes(o)))
  return all.slice(1)
}

export interface Launch {
  project: string
  copy: string
  /** 沒寫就是缺的全部。 */
  servers?: string[]
}

/** 勾了好幾個時，要分別啟動哪些 server。已經會順便開起來的不能再啟動一次，不然會說已經在跑了。 */
export function launches(items: Item[], projects: Project[]): Launch[] {
  const along = new Map<string, string[]>()
  return items.flatMap(({ project }) => {
    if (!project || project.gone) return []
    const { id, now, only } = project
    const left = ready(project).filter((path) => !along.get(id)?.includes(path))
    if (left.length === 0) return []
    if (!only) for (const other of together(id, projects)) along.set(other.id, missing(other).map((s) => s.path))
    return [{ project: id, copy: now, servers: only && left }]
  })
}
