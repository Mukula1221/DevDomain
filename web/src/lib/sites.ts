import { list, t } from './lang'
import type { Action, AppState, Project, Proposal, Site } from './types'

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

/** 電腦上的完整位置，不是 sites 裡面的。 */
export const isOnComputer = (folder: string) => /^([A-Za-z]:[\\/]|\/)/.test(folder)

/** 會連到 targets 的類型。 */
export const dials = (a: Action) => a.type === 'proxy' || a.type === 'php'
/** 會給資料夾裡的檔案的類型。 */
export const hasFolder = (a: Action) => a.type === 'files' || a.type === 'php'

export function describeAction(a: Action): string {
  switch (a.type) {
    case 'project':
      return t('自動接上的專案')
    case 'files':
      if (isOnComputer(a.folder)) return a.folder
      return a.folder ? `sites/${a.folder}` : 'sites'
    case 'php':
      return `PHP ${list(a.targets)}`
    case 'redirect':
      return a.redirectTo.replace(/^https?:\/\//, '')
    case 'respond':
      return t('固定回應{status}', a.status)
    default:
      return (a.scheme === 'http' ? '' : `${a.scheme}://`) + list(a.targets)
  }
}

export const isLocalTarget = (target: string) => target.startsWith('localhost:')

/** 新專案加進來之後的網域。name 是使用者填的，空白就用建議的。 */
export const proposedDomain = ({ name, domain }: Pick<Proposal, 'name' | 'domain'>, typed: string) =>
  `${domain.slice(0, domain.length - name.length)}${typed.trim().toLowerCase().replace(/\.localhost$/, '') || name}.localhost`

/** 接到這台電腦的哪些 port，包含路徑規則。 */
export const localPorts = (site: Site) => [site, ...site.rules].flatMap((a) => (a.type === 'proxy' ? a.targets.filter(isLocalTarget).map((t) => Number(t.split(':')[1])) : []))

/** 專案自動的網域要存成一筆時的樣子。 */
export const siteOfProject = (defaults: Site, { id, off }: Project, server: string, domain: string): Site => ({ ...structuredClone(defaults), domains: [domain], type: 'project', project: id, server, paused: off })

const content = ({ rev: _, paused: __, ...rest }: Site) => JSON.stringify(rest)

/** 填到一半時按了開關，草稿也要換成新的版本，不然會當成別的地方改過而存不進去。內容真的被改過的照樣擋下來。 */
export function keepUp<T extends { site: Site }>(draft: T, before: T, after: T): T {
  const { rev, paused } = after.site
  return content(before.site) === content(after.site) ? { ...draft, site: { ...draft.site, rev, paused } } : draft
}
