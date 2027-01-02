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

/** Go 用 0001 年代表「沒有這個時間」。 */
export const isZeroTime = (iso: string) => iso.startsWith('0001-')
