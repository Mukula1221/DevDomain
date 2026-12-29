import type { Group, Lists } from './groups'
import type { Item, Items } from './items'
import { missing } from './projects'
import type { Failure, Project } from './types'

/** 要處理的一件事：沒有開成功，或平常的 port 被佔住。 */
export interface Trouble {
  key: string
  item: Item
  failure?: Failure
  conflict?: Project['conflicts'][number]
}

/** 總覽的一列。up 是已經開著的：有東西在跑的專案，或沒有暫停的網域。 */
export interface Line extends Group {
  up: boolean
}

interface Zones {
  troubles: Trouble[]
  projects: Line[]
  /** 沒有專案的網域。 */
  sites: Line[]
}

/** 專案看有沒有東西在跑，一個伺服器在跑、另一個失敗時也算。網域看有沒有暫停，跟目標連不連得到無關。 */
const isUp = ({ tone, project }: Item) => tone !== 'paused' && (!project || tone === 'on' || tone === 'moving' || project.copies.length > 0 || project.servers.some((s) => s.away))

/** 已經開著的排前面，其他照原本的順序。 */
const arrange = (rows: Group[]): Line[] => rows.map((row) => ({ ...row, up: isUp(row.item) })).toSorted((a, b) => Number(b.up) - Number(a.up))

const troublesOf = (item: Item): Trouble[] => {
  if (item.tone === 'paused') return []
  const { id, failures, conflicts } = item.project!
  return [...failures.map((failure) => ({ key: failure.job, item, failure })), ...conflicts.map((conflict) => ({ key: `${id}:${conflict.port}`, item, conflict }))]
}

/** 總覽的三區。 */
export const zonesOf = ({ groups, loose }: Lists): Zones => ({
  troubles: groups.flatMap((g) => troublesOf(g.item)),
  projects: arrange(groups),
  sites: arrange(loose.map((item) => ({ item, domains: [item] }))),
})

/** 有幾個在跑，啟動中的也算。連不到目標的網域不算。 */
export const countRunning = ({ groups, loose, boxes }: Lists & Pick<Items, 'boxes'>): number => groups.filter((g) => isUp(g.item)).length + [...loose, ...boxes].filter((i) => i.tone === 'on').length

/** 猜不出怎麼啟動，使用者也還沒填指令。 */
export function needsCommand({ tone, project }: Item): boolean {
  const need = tone === 'paused' || !project || project.gone ? [] : missing(project)
  return need.length > 0 && !need.some((s) => s.command !== '' || Boolean(project!.guesses[s.path]))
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

/** 恢復之後還要不要啟動。都在跑了，或都改用別台主機的，只要恢復。 */
const waits = (project: Project) => missing(project).length > 0 || (project.copies.length === 0 && project.servers.some((s) => !s.away))

/** 要分別啟動哪些專案。已經會順便開起來的不能再啟動一次，不然會說已經在跑了。啟動不了的也照樣送出去，背景程式會說明原因。 */
export function launches(items: Item[], projects: Project[]): Launch[] {
  const along = new Set<string>()
  return items.flatMap(({ project }) => {
    if (!project || along.has(project.id) || !waits(project)) return []
    for (const other of together(project.id, projects)) along.add(other.id)
    return [{ project: project.id, copy: project.now }]
  })
}
