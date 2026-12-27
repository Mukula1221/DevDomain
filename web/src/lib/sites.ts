import type { Action, AppState, Config, Reach, Site } from './types'

type Ports = Pick<AppState['app'], 'httpPort' | 'httpsPort'>

/** 使用者還在打字時，先算出最後會變成哪個網域。規則跟後端一樣，存檔時以後端為準。 */
export function completeDomain(raw: string): string {
  let s = raw.trim().toLowerCase()
  const scheme = s.indexOf('://')
  if (scheme >= 0) s = s.slice(scheme + 3)
  s = s.replace(/[/?#].*$/, '').replace(/:\d*$/, '').replace(/\.$/, '')
  if (!s || s === 'localhost' || s === '*') return s
  return s.replace(/^\*\./, '').includes('.') ? s : `${s}.localhost`
}

/** 只有 .localhost 結尾的網域不用改 hosts 檔。萬用網域沒辦法寫進 hosts 檔，所以不列。 */
export function domainsNeedingHosts(domains: string[]): string[] {
  return domains
    .map(completeDomain)
    .filter((d) => d && !d.startsWith('*.') && d !== 'localhost' && !d.endsWith('.localhost'))
}

export function siteUrl(site: Pick<Site, 'domains' | 'options'>, app: Ports, domain = site.domains[0] ?? ''): string {
  const plain = site.options.https === 'off'
  const port = plain ? app.httpPort : app.httpsPort
  const suffix = port === (plain ? 80 : 443) ? '' : `:${port}`
  return `${plain ? 'http' : 'https'}://${domain.replace(/^\*\./, 'www.')}${suffix}`
}

export function describeAction(a: Action): string {
  switch (a.type) {
    case 'files':
      return a.folder ? `sites/${a.folder}` : 'sites'
    case 'redirect':
      return a.redirectTo.replace(/^https?:\/\//, '')
    case 'respond':
      return `固定回應 ${a.status}`
    default:
      return (a.scheme === 'http' ? '' : `${a.scheme}://`) + a.targets.join('、')
  }
}

export type LineState = 'ok' | 'down' | 'paused' | 'checking'

/** 線的狀態。有多個目標時，只要一個連得到就算正常。 */
export function lineState(a: Action, paused: boolean, reach: Record<string, Reach>): LineState {
  if (paused) return 'paused'
  if (a.type !== 'proxy') return 'ok'
  const known = a.targets.map((t) => reach[t]).filter(Boolean)
  if (known.includes('ok')) return 'ok'
  return known.length === a.targets.length ? 'down' : 'checking'
}

/** 還有線沒檢查過。畫面要問得勤一點，狀態才會早點出來。 */
export function hasUnchecked(config: Config, reach: Record<string, Reach>): boolean {
  if (config.paused) return false
  return config.sites.some((s) => !s.paused && [s, ...s.rules].some((a) => lineState(a, false, reach) === 'checking'))
}

export const isLocalTarget = (target: string) => target.startsWith('localhost:')

/** 看連線記錄裡的網域屬於哪一筆，*.shop.localhost 會對到所有子網域。 */
export function siteOfHost(sites: Site[], host: string): Site | undefined {
  return (
    sites.find((s) => s.domains.includes(host)) ??
    sites.find((s) => s.domains.some((d) => d.startsWith('*.') && host.endsWith(d.slice(1))))
  )
}
