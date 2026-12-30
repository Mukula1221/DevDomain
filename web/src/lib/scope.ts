import type { Lists } from './groups'
import { allOf, type Item, itemOfHost, type Items } from './items'
import { t } from './lang'
import { copyDomain, serverDomain } from './projects'

/** 只看哪些網域的記錄：選單上的一列或一個專案，或單獨一個網域。沒有就是全部。 */
export type Scope = { items: Item[] } | { host: string }

/** of 是網址上寫的。編號裡不會有點，有點的是網域。container 的名稱可能有點，所以先找。 */
export function scopeOf(of: string, all: Lists & Items): Scope | undefined {
  const items = all.groups.find((g) => g.item.key === of)?.domains ?? allOf(all).filter((i) => i.key === of)
  if (items.length === 0 && of.includes('.')) return { host: of }
  return items.length > 0 ? { items } : undefined
}

/** 選單。專案只有一個網域時不用再列整個專案。現在選的 of 平常不在選單上時，也要加上去。 */
export function scopeOptions({ groups, loose, boxes }: Lists & Pick<Items, 'boxes'>, of: string): (readonly [string, string])[] {
  const one = (i: Item) => [i.key, i.domain] as const
  return [
    ['', t('全部網域')],
    ...loose.map(one),
    ...groups.flatMap((g) => [...(g.domains.length > 1 || g.item.key === of ? [[g.item.key, t('專案{name}', g.item.project!.name)] as const] : []), ...g.domains.map(one)]),
    ...boxes.map(one),
    ...(of.includes('.') && !boxes.some((b) => b.key === of) ? [[of, t('只有{host}', of)] as const] : []),
  ]
}

/** host 在不在範圍裡。all 是全部的網域，要都看過才知道是誰的。 */
export function inScope(scope: Scope | undefined, all: Item[]): (host: string) => boolean {
  if (!scope) return () => true
  if ('host' in scope) return (host) => host === scope.host
  return (host) => {
    const key = itemOfHost(all, host)?.key
    return scope.items.some((i) => i.key === key)
  }
}

/** 同樣的範圍，寫成後端看得懂的網域，可以有 *.。空的是全部。 */
export function hostsOf(scope: Scope | undefined, all: Item[]): string[] {
  if (!scope) return []
  if ('host' in scope) return [scope.host]
  const hosts = scope.items.flatMap(({ site, project, whole, domain, key }) => {
    const servers = project?.servers ?? []
    const mine = [...servers.map((s) => serverDomain(project!, s)), ...(whole ? project!.folders.flatMap((f) => servers.map((s) => copyDomain(project!, f.key, s))) : [])]
    return [...(site?.domains ?? [domain]), ...mine.filter((host) => itemOfHost(all, host)?.key === key)]
  })
  // *.shop.localhost 也會對到另外設了的 api.shop.localhost，要說不算
  const wild = hosts.filter((h) => h.startsWith('*'))
  const others = all.flatMap(({ site, domain }) => site?.domains ?? [domain]).filter((d) => !d.startsWith('*') && wild.some((h) => d.endsWith(h.slice(1))) && !hosts.includes(d))
  return [...new Set([...hosts, ...others.map((d) => `!${d}`)])]
}

/** 同樣的範圍，用在事件：哪幾筆網域、哪幾個專案。整個專案的事，只有代表整個專案的那一列看得到。 */
export function eventsOf(scope: Scope | undefined, all: Item[]): [string, string][] {
  if (!scope) return []
  const items = 'items' in scope ? scope.items : [itemOfHost(all, scope.host)].filter((i) => i !== undefined)
  const out = items.flatMap((i): [string, string][] => [...(i.site?.id ? [['site', i.site.id] as [string, string]] : []), ...(i.whole && i.project ? [['project', i.project.id] as [string, string]] : [])])
  return out.length > 0 ? out : [['site', '-']] // 什麼都對不到，不能變成全部
}
