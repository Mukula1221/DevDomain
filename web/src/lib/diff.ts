import { type Forward, type ForwardOptions, forwardTitle } from './edge'
import * as labels from './labels'
import { same } from './same'
import { list, t } from './lang'
import { ruleName } from './targets'
import type { Action, Config, ErrorPage, HeaderRule, Mock, Options, Replace, Rule, Settings, Site } from './types'

/** 從一份設定變成另一份，某一筆網域或整體設定會怎樣。details 是改了哪些欄位。 */
export interface Change {
  kind: 'add' | 'remove' | 'change'
  title: string
  details: string[]
}

const title = (s: Site) => s.name || s.domains[0] || t('未命名的網域')

const choices = (): Record<string, readonly (readonly [string, string])[]> => ({
  type: labels.typeNames(), scheme: labels.schemes(), redirectCode: labels.redirectCodes(), https: labels.httpsModes(), minTLS: labels.tlsVersions, hostHeader: labels.hostModes(),
  verifyTarget: labels.verifyModes(), balance: labels.balances(), logLevel: labels.logLevels(), limitBy: labels.limitKeys(), networkFailStatus: labels.failures(), alertTo: labels.alertPlaces(),
  protocol: labels.forwardProtocols, tls: labels.tlsModes(), targetTLS: labels.tlsModes(), proxyProtocol: labels.proxyVersions(),
})
// 內容很長，或不能給人看的，只說改過了
const quiet = new Set(['body', 'custom', 'globalOptions', 'extraCaddyfile', 'passwordHash', 'project', 'server', 'alertUrl'])

/** 清單裡的一個要怎麼稱呼。 */
function nameOf(one: string | HeaderRule | Mock | Replace | ErrorPage): string {
  if (typeof one === 'string') return one
  if ('status' in one && !('method' in one)) return one.status
  if ('path' in one) return `${one.method} ${one.path}`.trim()
  return 'from' in one ? one.from : one.name
}

const showShares = (shares: Action['shares']) =>
  Object.entries(shares)
    .map(([target, s]) => [target, s.weight === 1 ? '' : s.weight, s.off ? t('停用') : ''].filter(Boolean).join(' '))
    .join(t('、')) || t('無')

function show(key: string, value: unknown): string {
  if (key === 'shares') return showShares(value as Action['shares'])
  if (key === 'alertOn') return list(labels.alertKinds().flatMap(([kind, name]) => ((value as string[]).includes(kind) ? name : []))) || t('無')
  const found = choices()[key]?.find(([v]) => v === `${value}`)
  if (found) return found[1]
  if (typeof value === 'boolean') return value ? t('開啟｜選項') : t('關閉｜選項')
  if (Array.isArray(value)) return value.map(nameOf).join(t('、')) || t('無')
  return value === '' ? t('未填寫') : `${value}`
}

function fields<T extends object>(names: Record<string, string>, from: T, to: T, prefix = ''): string[] {
  return (Object.keys(names) as (keyof T & string)[]).flatMap((key) => {
    if (same(from[key], to[key])) return []
    const [a, b] = [show(key, from[key]), show(key, to[key])]
    const what = prefix ? t('{path}的{what}', prefix, names[key]!) : names[key]!
    return [quiet.has(key) || a === b ? t('{what}：內容不同', what) : t('{what}：{before} → {after}', what, a, b)]
  })
}

/** 只比有在用的欄位。切換類型時留著的舊內容，使用者看不到。 */
const inUse: Record<Action['type'], (keyof Action)[]> = {
  proxy: ['targets', 'shares', 'scheme'], project: ['project', 'server'], files: ['folder', 'spa', 'browse'], php: ['targets', 'shares', 'folder', 'phpRoot'], redirect: ['redirectTo', 'redirectCode', 'keepPath'], respond: ['status', 'contentType', 'body'],
}
function actionFields(from: Action, to: Action, prefix = ''): string[] {
  const keys = new Set<keyof Action>(['type', ...inUse[from.type], ...inUse[to.type]])
  return fields(Object.fromEntries(Object.entries(labels.actionLabels()).filter(([k]) => keys.has(k as keyof Action))), from, to, prefix)
}

/** 路徑和條件都一樣，才是同一條規則。 */
const sameRule = (a: Rule, b: Rule) => same([a.path, a.exact, a.when], [b.path, b.exact, b.when])
const sentPath = (r: Rule) => (r.rewrite ? t('改為{path}', r.rewrite) : r.stripPrefix ? t('移除{path}', r.path) : t('保留原樣'))

function ruleFields(from: Rule[], to: Rule[]): string[] {
  const out: string[] = []
  for (const r of to) {
    const [old, name] = [from.find((x) => sameRule(x, r)), ruleName(r)]
    if (!old) out.push(t('新增路徑規則{path}', name))
    else {
      out.push(...actionFields(old, r, name))
      if (sentPath(old) !== sentPath(r)) out.push(t('{what}：{before} → {after}', t('{path}的{what}', name, t('送出的路徑')), sentPath(old), sentPath(r)))
    }
  }
  for (const r of from) if (!to.some((x) => sameRule(x, r))) out.push(t('移除路徑規則{path}', ruleName(r)))
  return out
}

const pausing = (from: { paused: boolean }, to: { paused: boolean }) => (from.paused === to.paused ? [] : [to.paused ? t('將暫停') : t('將啟動')])

function forwardFields(from: Forward, to: Forward): string[] {
  const names = labels.forwardLabels()
  const own = { name: names.name, protocol: names.protocol, port: names.port, targets: names.targets }
  return [...pausing(from, to), ...fields<Forward>(own, from, to), ...fields<ForwardOptions>(Object.fromEntries(Object.entries(names).filter(([k]) => !(k in own))), from.options, to.options)]
}

function siteFields(from: Site, to: Site): string[] {
  return [
    ...(same(from.domains, to.domains) ? [] : [t('網域：{before} → {after}', list(from.domains), list(to.domains))]),
    ...(from.name === to.name ? [] : [t('名稱：{before} → {after}', show('', from.name), show('', to.name))]),
    ...pausing(from, to),
    ...actionFields(from, to),
    ...ruleFields(from.rules, to.rules),
    ...fields<Options>(labels.optionLabels(), from.options, to.options),
  ]
}

/** 用編號對應，找出多的、少的和改過的。舊版匯出的檔案可能沒有這一種。 */
function compare<T extends { id: string }>(from: T[] = [], to: T[] = [], title: (x: T) => string, detailsOf: (from: T, to: T) => string[]): Change[] {
  const out: Change[] = to.filter((x) => !from.some((y) => y.id === x.id)).map((x) => ({ kind: 'add', title: title(x), details: [] }))
  for (const x of from) {
    const next = to.find((y) => y.id === x.id)
    const details = next ? detailsOf(x, next) : []
    if (!next) out.push({ kind: 'remove', title: title(x), details })
    else if (details.length > 0) out.push({ kind: 'change', title: title(x), details })
  }
  return out
}

/** 從 from 換成 to 會有哪些不一樣。都一樣時是空的。 */
export function changes(from: Config, to: Config): Change[] {
  const out = [...compare(from.sites, to.sites, title, siteFields), ...compare(from.forwards, to.forwards, forwardTitle, forwardFields)]
  const settings = [...(from.paused === to.paused ? [] : [to.paused ? t('全部網域將暫停') : t('全部網域將啟動')]), ...fields<Settings>(labels.settingLabels(), from.settings, to.settings)]
  if (settings.length > 0) out.push({ kind: 'change', title: t('設定'), details: settings })
  const order = (c: Config, other: Config) => c.sites.map((s) => s.id).filter((id) => other.sites.some((s) => s.id === id))
  if (!same(order(from, to), order(to, from))) out.push({ kind: 'change', title: t('順序'), details: [] })
  return out
}
