import { list, t } from './lang'
import { duration } from './requests'
import type { BenchInput, BenchPlan, BenchResult } from './types'

export const methods = ['GET', 'HEAD', 'POST', 'PUT', 'PATCH', 'DELETE', 'OPTIONS'] as const
/** 這幾種不會改到資料，也不帶內容。 */
export const isSafe = (method: string) => ['GET', 'HEAD', 'OPTIONS'].includes(method)

export const usual = { path: '/', method: 'GET', clients: 10, time: '10s', count: 0, rate: 0, body: '' }

/** 接著用上一次的量法，改完程式按一下就能再量。帶內容的和遮過的網址看不到原本的，不能接著用。 */
export function againOf(runs: BenchResult[], hosts: string[]): BenchInput {
  const last = runs.find((r) => hosts.includes(r.host))
  const start = { ...usual, host: last?.host ?? hosts[0] ?? '' }
  if (!last || last.body > 0 || /[<>]|%3C/i.test(last.path)) return start
  return { ...start, path: last.path, method: last.method, clients: last.clients, time: last.count > 0 ? '' : `${last.seconds}s`, count: last.count, rate: last.rate }
}

/** 三位一逗號。 */
export const grouped = (n: number) => n.toLocaleString('en')

/** 很快的也要分得出來，所以 10 毫秒以內多寫一位。 */
export const exact = (ms: number) => (ms < 10 ? `${ms.toFixed(1)} ms` : duration(ms))
export const perSecond = (n: number) => (n < 100 ? n.toFixed(1) : grouped(Math.round(n)))

/** 4xx、5xx 和沒有回應的。 */
export const failedOf = ({ codes, errors }: Pick<BenchResult, 'codes' | 'errors'>) =>
  Object.entries(codes).reduce((sum, [code, n]) => (Number(code) >= 400 ? sum + n : sum), 0) + (errors.timeout ?? 0) + (errors.closed ?? 0)

/** 同時幾個人、多久、幾次。 */
export const planText = ({ clients, seconds, count, rate }: BenchPlan) =>
  list([t('{n}個人', clients), count > 0 ? t('{n}次', count) : t('{seconds}秒', seconds), ...(rate > 0 ? [t('每秒{count}次', grouped(rate))] : [])])

/** 網址前面有方法時才寫，大多是 GET。 */
export const pathText = ({ method, path }: Pick<BenchPlan, 'method' | 'path'>) => (method === 'GET' ? path : `${method} ${path}`)

/** 量法一樣，直接比得出來。跟後端的 Plan.Comparable 一樣。 */
export const isAlike = (a: BenchPlan, b: BenchPlan) => a.host === b.host && a.path === b.path && a.method === b.method && a.clients === b.clients && a.rate === b.rate && a.body === b.body

/** 差多少以內算差不多，跟指令一樣。同樣的程式量兩次本來就會差一點。 */
const near = 0.1

/** 從 before 變成 now 差多少。less 是變少時的說法，more 是變多時的。 */
function change(before: number, now: number, less: (percent: string) => string, more: (percent: string) => string): string {
  if (before === 0) return ''
  const by = now / before - 1
  if (Math.abs(by) < near) return t('差不多')
  const percent = `${Math.round(Math.abs(by) * 100)}%`
  return by < 0 ? less(percent) : more(percent)
}
export const rateChange = (before: number, now: number) => change(before, now, (percent) => t('少了{percent}', percent), (percent) => t('多了{percent}', percent))
export const speedChange = (before: number, now: number) => change(before, now, (percent) => t('快了{percent}', percent), (percent) => t('慢了{percent}', percent))

export const bucketName = ({ over, to }: BenchResult['buckets'][number]) => (to === 0 ? t('超過{time}', duration(over)) : t('{time}以內', duration(to)))

export const endedText = (ended: BenchResult['ended']): string =>
  ({ '': '', stopped: t('量到一半停下來了，這是到停下來為止的。'), silent: t('伺服器一直沒有回應，所以停下來了。'), away: t('有一部分會接到別人的網站，所以停下來了。') })[ended]
