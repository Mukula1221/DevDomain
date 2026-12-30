import type { Capture } from './types'
import { t } from './lang'
import { isFailed, wordsOf } from './requests'

/** 連線、事件和 Caddy 訊息的篩選。空白是不限制。 */
export interface LogFilter {
  /** problems 是有錯誤的，也可以是 4xx 這種。 */
  status: string
  method: string
  /** 1h 這種是最近多久，old:7d 是多久以前，custom 是看 since 和 until。 */
  time: string
  since: string
  until: string
  search: string
}

export const noFilter: LogFilter = { status: '', method: '', time: '', since: '', until: '', search: '' }

type Choices = readonly (readonly [string, string])[]

export const statuses = (): Choices => [['', t('全部')], ['problems', t('只顯示錯誤')], ...['2xx', '3xx', '4xx', '5xx'].map((x) => [x, x] as const)]
export const methods = (): Choices => [['', t('全部')], ...['GET', 'POST', 'PUT', 'PATCH', 'DELETE', 'HEAD', 'OPTIONS'].map((x) => [x, x] as const)]
export const times = (): Choices => [['', t('全部')], ['1h', t('最近 1 小時')], ['24h', t('最近 24 小時')], ['7d', t('最近 7 天')], ['custom', t('自訂')]]
/** 清除時才有的。 */
export const olderTimes = (): Choices => [['old:1d', t('1 天以前')], ['old:7d', t('7 天以前')]]

const HOUR = 3_600_000
const spans: Record<string, number> = { '1h': HOUR, '24h': 24 * HOUR, '1d': 24 * HOUR, '7d': 7 * 24 * HOUR }

const moment = (text: string) => (Number.isNaN(Date.parse(text)) ? '' : new Date(text).toISOString())

/** 從什麼時候到什麼時候，寫成固定的時間。畫面、筆數和匯出的檔案用同一個時間，結果才會一樣。 */
export function periodOf({ time, since, until }: LogFilter, now: number): { since: string; until: string } {
  if (time === 'custom') return { since: moment(since), until: moment(until) }
  const old = time.startsWith('old:')
  const span = spans[old ? time.slice(4) : time]
  const at = span === undefined ? '' : new Date(now - span).toISOString()
  return old ? { since: '', until: at } : { since: at, until: '' }
}

/** 篩選寫成網址上的樣子。more 是另外要加的，例如網域。 */
export function queryOf(filter: LogFilter, now: number, more: [string, string][] = []): string {
  const { since, until } = periodOf(filter, now)
  const all: [string, string][] = [...more, ['status', filter.status], ['method', filter.method], ['since', since], ['until', until], ['search', filter.search.trim()]]
  return new URLSearchParams(all.filter(([, value]) => value)).toString()
}

/** 跟後端的 accesslog.Filter 同一套規則。連線記錄後端篩過了，這裡只看不在記錄裡的：進行中和重送的。 */
export function matches(query: string, row: Capture & { running?: true }): boolean {
  const q = new URLSearchParams(query)
  const [status = '', method = '', since, until, search = ''] = ['status', 'method', 'since', 'until', 'search'].map((name) => q.get(name) ?? undefined)
  const at = Date.parse(row.time)
  return (
    (!status || (status === 'problems' ? isFailed(row) : `${row.status}`.startsWith(status[0]!) && row.status >= 100)) &&
    (!method || row.method.toUpperCase() === method.toUpperCase()) &&
    (!since || at >= Date.parse(since)) &&
    (!until || at < Date.parse(until)) &&
    wordsOf(row).includes(search.toLowerCase())
  )
}

const nameOf = (choices: Choices, value: string) => choices.find(([v]) => v === value)?.[1] ?? value

/** 目前設了哪些條件，和拿掉的時候要改什麼。搜尋的字就在搜尋框裡，不用再寫一次。 */
export function chipsOf({ status, method, time }: LogFilter): { text: string; off: Partial<LogFilter> }[] {
  return [
    ...(status ? [{ text: nameOf(statuses(), status), off: { status: '' } }] : []),
    ...(method ? [{ text: method, off: { method: '' } }] : []),
    ...(time ? [{ text: nameOf(times(), time), off: { time: '', since: '', until: '' } }] : []),
  ]
}

export const isFiltered = (filter: LogFilter) => chipsOf(filter).length > 0 || filter.search.trim() !== ''
