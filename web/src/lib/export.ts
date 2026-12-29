import { t } from './lang'

/** 代碼、名稱、給誰用。代碼要跟後端的 internal/export 一樣。 */
type Format = readonly [code: string, name: string, about: string]

const csv = (): Format => ['csv', t('CSV（Excel）'), t('用試算表打開，一列一筆。')]
const jsonl = (): Format => ['jsonl', 'JSON Lines', t('一行一筆 JSON，給自己寫的程式讀。')]

export const requestFormats = (): Format[] => [
  csv(),
  ['combined', t('Combined（Apache、nginx）'), t('最通用的記錄格式，GoAccess 這類分析工具都讀得懂。')],
  ['common', t('Common（Apache）'), t('比較舊的工具用的，沒有瀏覽器和來源頁。')],
  ['vcombined', t('Combined，前面加上網域'), t('好幾個網域一起分析時用。')],
  ['w3c', t('W3C（IIS）'), t('給讀 IIS 記錄的工具。這種格式沒有網域，一次選一個比較清楚。')],
  jsonl(),
  ['har', t('HAR（瀏覽器）'), t('瀏覽器的開發者工具可以匯入。有記下完整內容的，會帶標頭和內容。')],
  ['ecs', t('ECS（Elastic）'), t('給 Elasticsearch 和 Kibana。')],
  ['otlp', t('OTLP（OpenTelemetry）'), t('給 OpenTelemetry Collector。')],
]
/** 事件和 Caddy 訊息的。 */
export const noteFormats = (): Format[] => [csv(), jsonl(), ['syslog', t('syslog（RFC 5424）'), t('給收集系統記錄的工具。')]]

export interface ExportChoice {
  format: string
  /** 只要哪幾個網域，空的是全部。 */
  hosts: readonly string[]
  /** 1h 這種多久以內，custom 是看 since 和 until，空白是全部。 */
  time: string
  since: string
  until: string
  status: string
  search: string
  /** 遮掉密碼、token 和個資。 */
  hide: boolean
}

const moment = (text: string) => (Number.isNaN(Date.parse(text)) ? '' : new Date(text).toISOString())

/** 下載連線的網址。 */
export function exportUrl({ format, hosts, time, since, until, status, search, hide }: ExportChoice): string {
  const custom = time === 'custom'
  const all: [string, string][] = [
    ['format', format], ...hosts.map((h): [string, string] => ['host', h]), ['since', custom ? moment(since) : time], ['until', custom ? moment(until) : ''], ['status', status], ['search', search.trim()], ['raw', hide ? '' : '1'],
  ]
  return `/api/logs/export?${new URLSearchParams(all.filter(([, value]) => value))}`
}
