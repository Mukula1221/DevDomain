import type { Status } from './items'
import { t } from './lang'
import { dials } from './sites'
import type { Action, AppState, Condition, Pool, Rule, Share, Site, StatsReport, StatsRow } from './types'

const plain: Share = { weight: 1, off: false }

/** 某個目標怎麼分，沒有填的照平常的。 */
export const shareOf = (a: Pick<Pool, 'shares'>, target: string): Share => a.shares[target] ?? plain

/** 現在要送過去的，不含停用的。 */
export const activeTargets = (a: Pool): string[] => a.targets.filter((target) => !shareOf(a, target).off)

/** 填了兩個以上的目標，要決定怎麼分。 */
export const isSeveral = (a: Pick<Pool, 'targets'>): boolean => a.targets.filter((target) => target.trim()).length > 1

export const isSplit = (a: Action): boolean => dials(a) && isSeveral(a)

/** 有好幾個目標的每一組：整個網域，和路徑規則。rule 是第幾條規則，整個網域是 -1。 */
export const splits = (site: Site): { action: Action; rule: number }[] => [site, ...site.rules].map((action, i) => ({ action, rule: i - 1 })).filter(({ action }) => isSplit(action))

/** 改一個目標。跟平常一樣的就不用留著。 */
export function withShare(a: Pick<Pool, 'shares'>, target: string, part: Partial<Share>): Pool['shares'] {
  const next = { ...shareOf(a, target), ...part }
  const { [target]: _, ...rest } = a.shares
  return next.off || next.weight !== 1 ? { ...rest, [target]: next } : rest
}

/** 改某一格的位址。比重和停用跟著走。 */
export function retarget(a: Pool, at: number, to: string): Pool {
  const from = a.targets[at] ?? ''
  const targets = (a.targets.length > 0 ? a.targets : ['']).map((old, i) => (i === at ? to : old))
  if (!a.shares[from] || targets.includes(from)) return { targets, shares: a.shares }
  const { [from]: share, ...rest } = a.shares
  return { targets, shares: { ...rest, [to]: share! } }
}

/** 一個目標現在怎樣。 */
export function targetStatus(state: Pick<AppState, 'reach' | 'targets'>, site: string, action: Action, target: string): Status {
  if (shareOf(action, target).off) return { tone: 'paused', text: t('已停用') }
  const reach = state.reach[target]
  if (!reach) return { tone: 'off', text: t('檢查中') }
  if (reach !== 'ok') return { tone: 'off', text: t('未執行') }
  if (state.targets[site]?.[target]?.skipped) return { tone: 'bad', text: t('異常，暫時略過') }
  return { tone: 'on', text: t('正常') }
}

/** 這個目標最近一小時的數字。好幾個網域都接到它時次數加起來，速度看最常打開的那個網域。 */
export function targetStats(report: Pick<StatsReport, 'targets'> | undefined, target: string): Pick<StatsRow, 'count' | 'failed' | 'p50'> {
  const rows = (report?.targets ?? []).filter((r) => r.target === target)
  const sum = (key: 'count' | 'failed') => rows.reduce((n, r) => n + r[key], 0)
  return { count: sum('count'), failed: sum('failed'), p50: rows.toSorted((a, b) => b.count - a.count)[0]?.p50 ?? null }
}

export const conditionKinds = () =>
  [
    ['method', t('方法')],
    ['header', t('標頭｜條件的種類')],
    ['query', t('網址參數')],
    ['cookie', 'cookie'],
  ] as const

/** 方法只有等於和不等於。 */
export const conditionOps = (kind: Condition['kind']) => {
  const basic = [
    ['is', t('等於')],
    ['not', t('不等於')],
  ] as const
  if (kind === 'method') return basic
  return [...basic, ['has', t('包含')], ['match', t('符合正規表示式')], ['exists', t('有｜有這個標頭')], ['missing', t('沒有｜沒有這個標頭')]] as const
}

/** 有沒有這個名稱就好，不用填內容。 */
export const needsValue = (c: Condition) => c.op !== 'exists' && c.op !== 'missing'

/** 一條規則怎麼稱呼：路徑，後面是條件。 */
export function ruleName(r: Rule): string {
  const when = r.when.map((c) => {
    const kind = conditionKinds().find(([k]) => k === c.kind)?.[1] ?? c.kind
    const op = conditionOps(c.kind).find(([o]) => o === c.op)?.[1] ?? c.op
    return [kind, c.name, op, needsValue(c) ? c.value : ''].filter(Boolean).join(' ')
  })
  const path = r.path && r.path !== '/' ? r.path : r.exact ? '/' : t('整個網域')
  return when.length > 0 ? t('{path}（{when}）', path, when.join(t('、'))) : path
}
