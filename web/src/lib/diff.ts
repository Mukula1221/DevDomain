import * as labels from './labels'
import type { Action, Config, HeaderRule, Options, Rule, Settings, Site } from './types'

/** 從一份設定變成另一份，某一筆網域或整體設定會怎樣。details 是改了哪些欄位。 */
export interface Change {
  kind: 'add' | 'remove' | 'change'
  title: string
  details: string[]
}

const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b)
const title = (s: Site) => s.name || s.domains[0] || '還沒取名的網域'

const choices: Record<string, readonly (readonly [string, string])[]> = {
  type: labels.typeNames, scheme: labels.schemes, redirectCode: labels.redirectCodes, https: labels.httpsModes, minTLS: labels.tlsVersions, hostHeader: labels.hostModes,
  verifyTarget: labels.verifyModes, balance: labels.balances, logLevel: labels.logLevels,
}
// 內容很長，或不能給人看的，只說改過了
const quiet = new Set(['body', 'custom', 'globalOptions', 'extraCaddyfile', 'passwordHash', 'project', 'server'])

function show(key: string, value: unknown): string {
  const found = choices[key]?.find(([v]) => v === `${value}`)
  if (found) return found[1]
  if (typeof value === 'boolean') return value ? '開' : '關'
  if (Array.isArray(value)) return value.map((v) => (typeof v === 'string' ? v : (v as HeaderRule).name)).join('、') || '沒有'
  return value === '' ? '沒有填' : `${value}`
}

function fields<T extends object>(names: Record<string, string>, from: T, to: T, prefix = ''): string[] {
  return (Object.keys(names) as (keyof T & string)[]).flatMap((key) => {
    if (same(from[key], to[key])) return []
    const [a, b] = [show(key, from[key]), show(key, to[key])]
    return [`${prefix}${names[key]}${quiet.has(key) || a === b ? '：內容不一樣' : `：${a} → ${b}`}`]
  })
}

/** 只比有在用的欄位。切換類型時留著的舊內容，使用者看不到。 */
const inUse: Record<Action['type'], (keyof Action)[]> = {
  proxy: ['targets', 'scheme'], project: ['project', 'server'], files: ['folder', 'spa', 'browse'], redirect: ['redirectTo', 'redirectCode', 'keepPath'], respond: ['status', 'contentType', 'body'],
}
function actionFields(from: Action, to: Action, prefix = ''): string[] {
  const keys = new Set<keyof Action>(['type', ...inUse[from.type], ...inUse[to.type]])
  return fields(Object.fromEntries(Object.entries(labels.actionLabels).filter(([k]) => keys.has(k as keyof Action))), from, to, prefix)
}

function ruleFields(from: Rule[], to: Rule[]): string[] {
  const out: string[] = []
  for (const r of to) {
    const old = from.find((x) => x.path === r.path)
    if (!old) out.push(`多了路徑規則 ${r.path}`)
    else {
      out.push(...actionFields(old, r, `${r.path} 的`))
      if (old.stripPrefix !== r.stripPrefix) out.push(`${r.path} 的去掉這段路徑再送出：${show('', old.stripPrefix)} → ${show('', r.stripPrefix)}`)
    }
  }
  for (const r of from) if (!to.some((x) => x.path === r.path)) out.push(`少了路徑規則 ${r.path}`)
  return out
}

function siteFields(from: Site, to: Site): string[] {
  return [
    ...(same(from.domains, to.domains) ? [] : [`網域：${from.domains.join('、')} → ${to.domains.join('、')}`]),
    ...(from.name === to.name ? [] : [`名稱：${show('', from.name)} → ${show('', to.name)}`]),
    ...(from.paused === to.paused ? [] : [to.paused ? '會暫停' : '會啟動']),
    ...actionFields(from, to),
    ...ruleFields(from.rules, to.rules),
    ...fields<Options>(labels.optionLabels, from.options, to.options),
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
  const settings = [...(from.paused === to.paused ? [] : [to.paused ? '全部網域會暫停' : '全部網域會啟動']), ...fields<Settings>(labels.settingLabels, from.settings, to.settings)]
  if (settings.length > 0) out.push({ kind: 'change', title: '設定', details: settings })
  const order = (c: Config, other: Config) => c.sites.map((s) => s.id).filter((id) => other.sites.some((s) => s.id === id))
  if (!same(order(from, to), order(to, from))) out.push({ kind: 'change', title: '順序', details: [] })
  return out
}
