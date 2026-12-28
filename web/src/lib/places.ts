import { isWhole, type Item, itemOfHost } from './items'
import { localPorts } from './sites'

export const tabs = ['status', 'log', 'requests', 'settings'] as const
export type Tab = (typeof tabs)[number]

export const sections = ['look', 'auto', 'cert', 'caddy', 'history', 'backup', 'advanced'] as const
export type Section = (typeof sections)[number]

/** 現在在哪一頁。 */
export type Place =
  | { page: 'home' | 'overview' | 'new' | 'logs' | 'help' }
  | { page: 'site' | 'project'; id: string; tab: Tab }
  | { page: 'server'; port: number }
  | { page: 'settings'; section: Section }

const oneOf = <T extends string>(all: readonly T[], value: string | undefined): T => all.find((x) => x === value) ?? all[0]!

export function parsePlace(path: string): Place {
  const [, page = '', id = '', rest] = path.split('/')
  switch (page) {
    case 'site':
    case 'project':
      return id ? { page, id, tab: oneOf(tabs, rest) } : { page: 'home' }
    case 'server':
      return { page, port: Number(id) }
    case 'settings':
      return { page, section: oneOf(sections, id) }
    case 'overview':
    case 'new':
    case 'logs':
    case 'help':
      return { page }
  }
  return { page: 'home' }
}

export const tabPath = (item: Pick<Item, 'path'>, tab: Tab) => (tab === 'status' ? item.path : `${item.path}/${tab}`)

/** 打開的是哪一列。before 是剛才打開的：存成自己新增的或放回去之後編號會變，還是同一列。 */
export function itemAt(place: Place, items: Item[], before: string | null): Item | undefined {
  if (place.page !== 'site' && place.page !== 'project') return undefined
  return items.find((i) => (place.page === 'site' ? i.site?.id === place.id : isWhole(i, place.id))) ?? items.find((i) => i.key === before)
}

/** 0.7 以前的網址、提示頁給的 ?domain=，和已經有網域的 server，換成現在的位置。不用換的回傳 null。 */
export function movedTo(path: string, search: string, items: Item[]): string | null {
  const old: Record<string, string> = { '/cert': '/settings/cert', '/version': '/settings/caddy', '/history': '/settings/history' }
  if (old[path]) return old[path]
  const q = new URLSearchParams(search)
  const byProject = (id: string | null) => items.find((i) => isWhole(i, id ?? ''))
  if (path === '/logs' && (q.has('site') || q.has('project'))) {
    const id = q.get('site') ?? ''
    if (q.get('view') === 'server') {
      const item = byProject(q.get('project'))
      return item ? `${tabPath(item, 'log')}?${new URLSearchParams({ server: q.get('server') ?? '', copy: q.get('copy') ?? '' })}` : '/logs'
    }
    const item = id.startsWith('p:') ? byProject(id.slice(2)) : items.find((i) => i.site?.id === id)
    return item ? tabPath(item, 'requests') : '/logs'
  }
  const place = parsePlace(path)
  if (place.page === 'server') return items.find((i) => i.site && localPorts(i.site).includes(place.port))?.path ?? null
  const domain = q.get('domain')
  if (path === '/' && domain) return itemOfHost(items, domain)?.path ?? '/'
  return null
}
