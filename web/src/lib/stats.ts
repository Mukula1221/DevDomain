import { t } from './lang'
import { hourMinute, monthDay } from './time'
import type { StatsRange } from './types'

/** 每種範圍一格有幾分鐘。要跟後端的 stats.Span 一樣。 */
const minutes: Record<StatsRange, number> = { '1h': 1, '24h': 15, '7d': 180, '30d': 1440 }

export const ranges = (): [StatsRange, string][] => [
  ['1h', t('最近一小時')],
  ['24h', t('24 小時')],
  ['7d', t('7 天')],
  ['30d', t('30 天')],
]
export const rangeOf = (text: string): StatsRange => (text in minutes ? (text as StatsRange) : '1h')

/** 狀態碼的分類，由下往上疊，順序跟 StatsRow.codes 一樣。key 是顏色。 */
export const codeSeries = () => [
  { key: 'ok', name: '2xx' },
  { key: 'moved', name: '3xx' },
  { key: 'refused', name: '4xx' },
  { key: 'broken', name: '5xx' },
  { key: 'gone', name: t('中斷') },
]

/** 這一格是哪一段時間。 */
export function cellTitle(range: StatsRange, at: string): string {
  if (range === '30d') return monthDay(at)
  if (range === '1h') return hourMinute(at)
  const end = new Date(new Date(at).getTime() + minutes[range] * 60_000).toISOString()
  return `${range === '7d' ? `${monthDay(at)} ` : ''}${hourMinute(at)}–${hourMinute(end)}`
}

/** 橫軸這一格要寫什麼，不用每一格都寫。 */
export function tickOf(range: StatsRange, at: string): string | undefined {
  const time = new Date(at)
  const [hour, minute] = [time.getHours(), time.getMinutes()]
  if (range === '1h') return minute % 10 === 0 ? hourMinute(at) : undefined
  if (range === '24h') return minute === 0 && hour % 3 === 0 ? hourMinute(at) : undefined
  return range === '30d' || hour === 0 ? monthDay(at) : undefined
}

/** 有錯就不寫 0%，有對的就不寫 100%。 */
export function percent(part: number, all: number): string {
  if (part === 0 || part === all) return part === 0 ? '0%' : '100%'
  const n = Math.min(99.9, Math.max(0.1, (part / all) * 100))
  return `${n < 10 || n > 99 ? n.toFixed(1) : Math.round(n)}%`
}
