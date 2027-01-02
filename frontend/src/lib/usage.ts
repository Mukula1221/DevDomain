import type { Crate, Usage } from './types'

/** 現在用了多少，和這次打開頁面之後的紀錄。 */
export interface Usages {
  now: Record<string, Usage>
  past: Record<string, Usage[]>
}

export const usageKey = ({ engine, name }: Pick<Usage, 'engine' | 'name'>): string => `${engine} ${name}`

/** 線圖最多畫幾點。 */
const POINTS = 60

/** 多一次的結果。已經停掉的不留。 */
export function addUsages(old: Usages, list: Usage[]): Usages {
  const now = Object.fromEntries(list.map((u) => [usageKey(u), u]))
  return { now, past: Object.fromEntries(list.map((u) => [usageKey(u), [...(old.past[usageKey(u)] ?? []), u].slice(-POINTS)])) }
}

/** 好幾個加起來。一個都問不到的是 undefined。 */
export function totalOf(crates: Crate[], now: Usages['now']): Pick<Usage, 'cpu' | 'memory'> | undefined {
  const known = crates.flatMap((c) => now[usageKey(c)] ?? [])
  return known.length > 0 ? { cpu: known.reduce((sum, u) => sum + u.cpu, 0), memory: known.reduce((sum, u) => sum + u.memory, 0) } : undefined
}

export const percent = (n: number): string => `${n >= 10 ? Math.round(n) : n.toFixed(1)}%`

/** 線圖的形狀，寬是 0 到 100，高是 0 到 1，0 在上面。最高的留一點空間，都一樣時畫在中間。 */
export function curve(values: number[]): [x: number, y: number][] {
  const top = Math.max(...values)
  return values.map((v, i) => [(i / Math.max(1, values.length - 1)) * 100, top > 0 ? 1 - (v / top) * 0.7 : 1])
}
