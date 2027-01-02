import { idOf } from './crates'
import { isWhole, type Item, itemOfHost } from './items'
import { localPorts } from './sites'

/** 專案裡面的分頁，第一個是打開就看到的。 */
export const tabs = ['status', 'log', 'requests', 'bench', 'settings'] as const
export type Tab = (typeof tabs)[number]
/** 網域頁的分頁。啟動、停止和 log 都在專案裡面。targets 只有好幾個目標的才有。 */
export const domainTabs = ['settings', 'targets', 'requests', 'bench', 'try'] as const
export type DomainTab = (typeof domainTabs)[number]
/** container 頁的分頁。 */
export const containerTabs = ['status', 'requests', 'bench'] as const
export type ContainerTab = (typeof containerTabs)[number]

/** 群組頁的分頁。 */
export const groupTabs = ['status', 'settings'] as const
export type GroupTab = (typeof groupTabs)[number]

export const portTabs = ['status', 'settings'] as const
export type PortTab = (typeof portTabs)[number]

export const sections = ['look', 'auto', 'start', 'alerts', 'cert', 'password', 'version', 'storage', 'backup', 'advanced'] as const
export type Section = (typeof sections)[number]

/** 「說明」頁的分類，第一個是打開就看到的。 */
export const helpTopics = ['check', 'uses', 'troubles', 'ai', 'commands'] as const
export type HelpTopic = (typeof helpTopics)[number]

/** 「記錄」頁的分類。 */
export const logViews = ['requests', 'stats', 'events', 'messages'] as const
export type LogView = (typeof logViews)[number]

/** 現在在哪一頁。 */
export type Place =
  | { page: 'home' | 'overview' | 'new' }
  /** id 是要修改哪一個從檔案建立的，空白是清單。 */
  | { page: 'containers'; id: string }
  | { page: 'help'; topic: HelpTopic }
  /** view 是 null 就打開上次看的那一個。 */
  | { page: 'logs'; view: LogView | null }
  /** site 是存過的網域，auto 是專案自動的網域。 */
  | { page: 'site' | 'auto'; id: string; tab: DomainTab }
  | { page: 'project'; id: string; tab: Tab }
  | { page: 'group'; id: string; tab: GroupTab }
  /** id 是 container 的名稱。 */
  | { page: 'container'; id: string; tab: ContainerTab }
  | { page: 'server'; port: number }
  | { page: 'settings'; section: Section }
  /** id 是哪一筆轉送，空白是清單，new 是新增。 */
  | { page: 'ports'; id: string; tab: PortTab }
  /** id 是哪一封信，空白是清單，settings 是收信的設定。 */
  | { page: 'mail'; id: string }

const oneOf = <T extends string>(all: readonly T[], value: string | undefined): T => all.find((x) => x === value) ?? all[0]!

export function parsePlace(path: string): Place {
  const [, page = '', id = '', rest] = path.split('/')
  switch (page) {
    case 'site':
    case 'auto':
      return id ? { page, id, tab: oneOf(domainTabs, rest) } : { page: 'home' }
    case 'project':
      return id ? { page, id, tab: oneOf(tabs, rest) } : { page: 'home' }
    case 'group':
      return id ? { page, id, tab: oneOf(groupTabs, rest) } : { page: 'home' }
    case 'container':
      return id ? { page, id, tab: oneOf(containerTabs, rest) } : { page: 'home' }
    case 'server':
      return { page, port: Number(id) }
    case 'settings':
      return { page, section: oneOf(sections, id) }
    case 'ports':
      return { page, id, tab: oneOf(portTabs, rest) }
    case 'mail':
      return { page, id }
    case 'logs':
      return { page, view: logViews.find((v) => v === id) ?? null }
    case 'help':
      return { page, topic: oneOf(helpTopics, id) }
    case 'containers':
      return { page, id }
    case 'overview':
    case 'new':
      return { page }
  }
  return { page: 'home' }
}

/** 打開就看到的那個分頁，用最短的網址。 */
export const tabPath = ({ path }: Pick<Item, 'path'>, tab: Tab | DomainTab) => (tab === (/^\/(project|container)\//.test(path) ? tabs : domainTabs)[0] ? path : `${path}/${tab}`)

/** 打開的是哪一個網域。before 是剛才打開的：自動的網域存起來之後網址會變，還是同一個。 */
export function itemAt(place: Place, items: Item[], before: string | null): Item | undefined {
  if (place.page === 'container') return items.find((i) => i.container && idOf(i.container) === place.id)
  if (place.page !== 'site' && place.page !== 'auto') return undefined
  return items.find((i) => (place.page === 'site' ? i.site?.id === place.id : isWhole(i, place.id))) ?? items.find((i) => i.key === before)
}

/** 0.7 以前的網址、提示頁給的 ?domain=，和已經有網域的 server，換成現在的位置。不用換的回傳 null。 */
export function movedTo(path: string, search: string, items: Item[]): string | null {
  const old: Record<string, string> = { '/cert': '/settings/cert', '/version': '/settings/version', '/settings/caddy': '/settings/version', '/history': '/settings/backup', '/settings/history': '/settings/backup' }
  if (old[path]) return old[path]
  const q = new URLSearchParams(search)
  const known = (id: string | null) => items.some((i) => i.project?.id === id)
  if (path === '/logs' && (q.has('site') || q.has('project'))) {
    const id = q.get('site') ?? ''
    if (q.get('view') === 'server') {
      const project = q.get('project')
      return known(project) ? `/project/${project}/log?${new URLSearchParams({ server: q.get('server') ?? '', copy: q.get('copy') ?? '' })}` : '/logs'
    }
    if (id.startsWith('p:')) return known(id.slice(2)) ? `/project/${id.slice(2)}/requests` : '/logs'
    const item = items.find((i) => i.site?.id === id)
    return item ? tabPath(item, 'requests') : '/logs'
  }
  const place = parsePlace(path)
  if (place.page === 'server') return items.find((i) => i.site && localPorts(i.site).includes(place.port))?.path ?? null
  const domain = q.get('domain')
  if (path === '/' && domain) return itemOfHost(items, domain)?.path ?? '/'
  return null
}
