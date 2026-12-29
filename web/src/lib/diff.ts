import * as labels from './labels'
import { list, t } from './lang'
import { ruleName } from './targets'
import type { Action, Config, HeaderRule, Mock, Options, Replace, Rule, Settings, Site } from './types'

/** 從一份設定變成另一份，某一筆網域或整體設定會怎樣。details 是改了哪些欄位。 */
export interface Change {
  kind: 'add' | 'remove' | 'change'
  title: string
  details: string[]
}

const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b)
const title = (s: Site) => s.name || s.domains[0] || t('還沒取名的網域')

const choices = (): Record<string, readonly (readonly [string, string])[]> => ({
  type: labels.typeNames(), scheme: labels.schemes(), redirectCode: labels.redirectCodes(), https: labels.httpsModes(), minTLS: labels.tlsVersions, hostHeader: labels.hostModes(),
  verifyTarget: labels.verifyModes(), balance: labels.balances(), logLevel: labels.logLevels(), limitBy: labels.limitKeys(), networkFailStatus: labels.failures(),
})
// 內容很長，或不能給人看的，只說改過了
const quiet = new Set(['body', 'custom', 'globalOptions', 'extraCaddyfile', 'passwordHash', 'project', 'server'])

/** 清單裡的一個要怎麼稱呼。 */
function nameOf(one: string | HeaderRule | Mock | Replace): string {
  if (typeof one === 'string') return one
  if ('path' in one) return `${one.method} ${one.path}`.trim()
  return 'from' in one ? one.from : one.name
}

const showShares = (shares: Action['shares']) =>
  Object.entries(shares)
    .map(([target, s]) => [target, s.weight === 1 ? '' : s.weight, s.off ? t('先不用') : ''].filter(Boolean).join(' '))
    .join(t('、')) || t('沒有')

function show(key: string, value: unknown): string {
  if (key === 'shares') return showShares(value as Action['shares'])
  const found = choices()[key]?.find(([v]) => v === `${value}`)
  if (found) return found[1]
  if (typeof value === 'boolean') return value ? t('開') : t('關')
  if (Array.isArray(value)) return value.map(nameOf).join(t('、')) || t('沒有')
  return value === '' ? t('沒有填') : `${value}`
}

function fields<T extends object>(names: Record<string, string>, from: T, to: T, prefix = ''): string[] {
  return (Object.keys(names) as (keyof T & string)[]).flatMap((key) => {
    if (same(from[key], to[key])) return []
    const [a, b] = [show(key, from[key]), show(key, to[key])]
    const what = prefix ? t('{path}的{what}', prefix, names[key]!) : names[key]!
    return [quiet.has(key) || a === b ? t('{what}：內容不一樣', what) : t('{what}：{before} → {after}', what, a, b)]
  })
}

/** 只比有在用的欄位。切換類型時留著的舊內容，使用者看不到。 */
const inUse: Record<Action['type'], (keyof Action)[]> = {
  proxy: ['targets', 'shares', 'scheme'], project: ['project', 'server'], files: ['folder', 'spa', 'browse'], redirect: ['redirectTo', 'redirectCode', 'keepPath'], respond: ['status', 'contentType', 'body'],
}
function actionFields(from: Action, to: Action, prefix = ''): string[] {
  const keys = new Set<keyof Action>(['type', ...inUse[from.type], ...inUse[to.type]])
  return fields(Object.fromEntries(Object.entries(labels.actionLabels()).filter(([k]) => keys.has(k as keyof Action))), from, to, prefix)
}

/** 路徑和條件都一樣，才是同一條規則。 */
const sameRule = (a: Rule, b: Rule) => same([a.path, a.exact, a.when], [b.path, b.exact, b.when])
const sentPath = (r: Rule) => (r.rewrite ? t('換成{path}', r.rewrite) : r.stripPrefix ? t('去掉{path}', r.path) : t('照原樣'))

function ruleFields(from: Rule[], to: Rule[]): string[] {
  const out: string[] = []
  for (const r of to) {
    const [old, name] = [from.find((x) => sameRule(x, r)), ruleName(r)]
    if (!old) out.push(t('多了路徑規則{path}', name))
    else {
      out.push(...actionFields(old, r, name))
      if (sentPath(old) !== sentPath(r)) out.push(t('{what}：{before} → {after}', t('{path}的{what}', name, t('送出的路徑')), sentPath(old), sentPath(r)))
    }
  }
  for (const r of from) if (!to.some((x) => sameRule(x, r))) out.push(t('少了路徑規則{path}', ruleName(r)))
  return out
}

function siteFields(from: Site, to: Site): string[] {
  return [
    ...(same(from.domains, to.domains) ? [] : [t('網域：{before} → {after}', list(from.domains), list(to.domains))]),
    ...(from.name === to.name ? [] : [t('名稱：{before} → {after}', show('', from.name), show('', to.name))]),
    ...(from.paused === to.paused ? [] : [to.paused ? t('會暫停') : t('會啟動')]),
    ...actionFields(from, to),
    ...ruleFields(from.rules, to.rules),
    ...fields<Options>(labels.optionLabels(), from.options, to.options),
  ]
}

/** 從 from 換成 to 會有哪些不一樣。都一樣時是空的。 */
export function changes(from: Config, to: Config): Change[] {
  const out: Change[] = []
  for (const s of to.sites) if (!from.sites.some((x) => x.id === s.id)) out.push({ kind: 'add', title: title(s), details: [] })
  for (const s of from.sites) {
    const next = to.sites.find((x) => x.id === s.id)
    if (!next) out.push({ kind: 'remove', title: title(s), details: [] })
    else {
      const details = siteFields(s, next)
      if (details.length > 0) out.push({ kind: 'change', title: title(s), details })
    }
  }
  const settings = [...(from.paused === to.paused ? [] : [to.paused ? t('全部網域會暫停') : t('全部網域會啟動')]), ...fields<Settings>(labels.settingLabels(), from.settings, to.settings)]
  if (settings.length > 0) out.push({ kind: 'change', title: t('設定'), details: settings })
  const order = (c: Config, other: Config) => c.sites.map((s) => s.id).filter((id) => other.sites.some((s) => s.id === id))
  if (!same(order(from, to), order(to, from))) out.push({ kind: 'change', title: t('順序'), details: [] })
  return out
}
