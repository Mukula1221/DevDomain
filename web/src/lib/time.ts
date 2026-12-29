import { dateTag, t } from './lang'
const pad = (n: number) => String(n).padStart(2, '0')

export function clock(iso: string): string {
  const d = new Date(iso)
  return `${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`
}

export function dateTime(iso: string): string {
  return new Intl.DateTimeFormat(dateTag(), { month: 'numeric', day: 'numeric', hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }).format(new Date(iso))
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

/** Go 用 0001 年代表「沒有這個時間」。 */
export const isZeroTime = (iso: string) => iso.startsWith('0001-')
