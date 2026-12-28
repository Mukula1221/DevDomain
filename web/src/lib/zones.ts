import type { Group } from './groups'
import type { Item } from './items'
import { missing } from './projects'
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
  running: Group[]
  idle: Group[]
}

/** 有東西可以打開的。一個伺服器在跑、另一個失敗時也算。 */
const isUp = ({ tone, project }: Item) => tone !== 'paused' && (tone === 'on' || tone === 'moving' || (project ? project.copies.length > 0 || project.servers.some((s) => s.away) : false))

/** 總覽的三區。 */
export function zonesOf(rows: Group[]): Zones {
  const troubles = rows.flatMap(({ item }): Trouble[] => {
    if (item.tone === 'paused') return []
    const { id, failures, conflicts } = item.project ?? { id: '', failures: [], conflicts: [] }
    const all = [...failures.map((failure) => ({ key: failure.job, item, failure })), ...conflicts.map((conflict) => ({ key: `${id}:${conflict.port}`, item, conflict }))]
    return item.tone === 'bad' && failures.length === 0 ? [...all, { key: item.key, item }] : all
  })
  return { troubles, running: rows.filter((r) => isUp(r.item)), idle: rows.filter((r) => !isUp(r.item) && r.item.tone !== 'bad') }
}

/** 還沒開、也知道怎麼啟動的 server。 */
const ready = (project: Project) => missing(project).some((s) => s.command !== '' || Boolean(project.guesses[s.path]))

/** 有 server 還沒開，而且沒有暫停、資料夾也還在。 */
const waiting = ({ tone, project }: Item): Project | undefined => (tone !== 'paused' && project && !project.gone && missing(project).length > 0 ? project : undefined)

/** 按播放鍵會跑起來的：還沒開的 server，或暫停中的網域。全部暫停時要先恢復全部，只恢復一個沒有用。 */
export function canStart(item: Item, allPaused = false): boolean {
  if (item.tone === 'paused') return !allPaused
  const project = waiting(item)
  return project !== undefined && ready(project)
}

/** 猜不出怎麼啟動，使用者也還沒填指令。 */
export function needsCommand(item: Item): boolean {
  const project = waiting(item)
  return project !== undefined && !ready(project)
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
}

/** 勾了好幾個時，要分別啟動哪些專案。已經會順便開起來的不能再啟動一次，不然會說已經在跑了。 */
export function launches(items: Item[], projects: Project[]): Launch[] {
  const along = new Set<string>()
  return items.flatMap(({ project }) => {
    if (!project || project.gone || along.has(project.id) || !ready(project)) return []
    for (const other of together(project.id, projects)) along.add(other.id)
    return [{ project: project.id, copy: project.now }]
  })
}
