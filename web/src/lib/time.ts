import { dateTag, t } from './lang'
const pad = (n: number) => String(n).padStart(2, '0')

export function clock(iso: string): string {
  const d = new Date(iso)
  return `${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`
}

/** 幾點幾分。 */
export const hourMinute = (iso: string) => clock(iso).slice(0, 5)

export const monthDay = (iso: string) => new Intl.DateTimeFormat(dateTag(), { month: 'numeric', day: 'numeric' }).format(new Date(iso))

export function dateTime(iso: string): string {
  return new Intl.DateTimeFormat(dateTag(), { month: 'numeric', day: 'numeric', hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }).format(new Date(iso))
}

/** 日期和幾點幾分幾秒，不寫年。 */
export const dayClock = (iso: string) => `${monthDay(iso)} ${clock(iso)}`

/** 日期和時間，到秒。 */
export function exactTime(iso: string): string {
  return new Intl.DateTimeFormat(dateTag(), { year: 'numeric', month: 'numeric', day: 'numeric', hour: '2-digit', minute: '2-digit', second: '2-digit', hourCycle: 'h23' }).format(new Date(iso))
}

export function fullDate(iso: string): string {
  return new Intl.DateTimeFormat(dateTag(), { year: 'numeric', month: 'numeric', day: 'numeric' }).format(new Date(iso))
}

export function ago(iso: string, now = Date.now()): string {
  const minutes = Math.floor((now - new Date(iso).getTime()) / 60_000)
  if (minutes < 1) return t('剛剛')
  if (minutes < 60) return t('{n}分鐘前', minutes)
  if (minutes < 24 * 60) return t('{n}小時前', Math.floor(minutes / 60))
  return dateTime(iso)
}

/** 大概多久，例如 3 小時。 */
export function lasting(seconds: number): string {
  const [unit, size] = ([['day', 86_400], ['hour', 3600], ['minute', 60]] as const).find(([, size]) => seconds >= size) ?? (['second', 1] as const)
  return new Intl.NumberFormat(dateTag(), { style: 'unit', unit, unitDisplay: 'long' }).format(Math.floor(seconds / size))
}

const units: Record<string, number> = { ms: 1, s: 1000, m: 60_000, h: 3_600_000, d: 86_400_000 }

/** 1h30m 這種寫法是幾毫秒。 */
export const millisOf = (text: string) => [...text.matchAll(/([\d.]+)(ms|s|m|h|d)/g)].reduce((sum, [, n, unit]) => sum + Number(n) * units[unit!]!, 0)

export type LastingUnit = 's' | 'm' | 'h' | 'd'

/** 拆成數字和單位，給輸入框用。空白的沒有單位，數字刪掉還沒填的是 NaN。1h30m 這種，和不能選的單位，換成除得盡的單位。 */
export function lastingOf(value: string, allowed: readonly LastingUnit[] = ['m', 'h', 'd']): { n: number; unit: LastingUnit | '' } {
  if (value === '') return { n: NaN, unit: '' }
  const [, n, unit] = /^([\d.]*)([smhd])$/.exec(value) ?? []
  if (unit && allowed.includes(unit as LastingUnit)) return { n: n ? Number(n) : NaN, unit: unit as LastingUnit }
  const ms = millisOf(value)
  const fits = allowed.findLast((u) => ms > 0 && ms % units[u]! === 0) ?? allowed[0]!
  return { n: ms / units[fits]!, unit: fits }
}

/** 單位的名稱，例如「天」。n 是幾個，英文的單複數不一樣。 */
export const unitName = (unit: LastingUnit, n = 2) =>
  new Intl.NumberFormat(dateTag(), { style: 'unit', unit: { s: 'second', m: 'minute', h: 'hour', d: 'day' }[unit], unitDisplay: 'long' })
    .formatToParts(n)
    .find((part) => part.type === 'unit')!.value

/** Go 用 0001 年代表「沒有這個時間」。 */
export const isZeroTime = (iso: string) => iso.startsWith('0001-')
