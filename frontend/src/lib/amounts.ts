import { dateTag } from './lang'

// 數字加單位的寫法，跟 backend/internal/config/units.go 一樣：時間是 30s、5m，大小是 512KB、1GB。

export type Unit = 'ms' | 's' | 'm' | 'h' | 'd' | 'KB' | 'MB' | 'GB'

const times: Record<string, number> = { ms: 1, s: 1000, m: 60_000, h: 3_600_000, d: 86_400_000 }
const sizes: Record<string, number> = { B: 1, KB: 1e3, MB: 1e6, GB: 1e9, KIB: 2 ** 10, MIB: 2 ** 20, GIB: 2 ** 30 }
const worth = (unit: Unit) => times[unit] ?? sizes[unit]!

/** 1h30m 這種寫法是幾毫秒。 */
export const millisOf = (text: string) => [...text.matchAll(/([\d.]+)(ms|s|m|h|d)/g)].reduce((sum, [, n, unit]) => sum + Number(n) * times[unit!]!, 0)

/** 5MB 這種寫法是幾個 byte，看不懂是 0。 */
export function bytesOf(text: string): number {
  const [, n, unit] = /^([\d.]+)\s*([KMG]?I?B)?$/i.exec(text.trim()) ?? []
  return n ? Number(n) * sizes[(unit ?? 'B').toUpperCase()]! : 0
}

/** 拆成數字和單位，給輸入框用。空白的沒有單位，數字刪掉還沒填的是 NaN。
 * 1h30m 這種，和不能選的單位，換成除得盡的最大單位，都除不盡就用最小的。 */
export function amountOf(value: string, units: readonly Unit[]): { n: number; unit: Unit | '' } {
  if (value === '') return { n: NaN, unit: '' }
  const [, n, unit] = /^([\d.]*)([a-zA-Z]+)$/.exec(value) ?? []
  if (units.includes(unit as Unit)) return { n: n ? Number(n) : NaN, unit: unit as Unit }
  const total = units[0]! in times ? millisOf(value) : bytesOf(value)
  const fits = units.findLast((u) => total > 0 && total % worth(u) === 0) ?? units[0]!
  return { n: total / worth(fits), unit: fits }
}

/** 換成另一個單位是多少，例如 3s 是 3000 毫秒。 */
export const inUnit = (value: string, unit: Unit) => (unit in times ? millisOf(value) : bytesOf(value)) / worth(unit)

const names: Partial<Record<Unit, string>> = { ms: 'millisecond', s: 'second', m: 'minute', h: 'hour', d: 'day' }

/** 單位的名稱，例如「天」。n 是幾個，英文的單複數不一樣。大小的每種語言都寫 KB、MB。 */
export function unitName(unit: Unit, n = 2): string {
  const name = names[unit]
  if (!name) return unit
  return new Intl.NumberFormat(dateTag(), { style: 'unit', unit: name, unitDisplay: 'long' }).formatToParts(n).find((part) => part.type === 'unit')!.value
}
