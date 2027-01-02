import { t } from './lang'

/** 代碼、名稱、給誰用。代碼要跟 backend/internal/export 一樣。 */
export type Format = readonly [code: string, name: string, about: string]

const xlsx = (): Format => ['xlsx', t('Excel（.xlsx）'), t('用 Excel 或其他試算表軟體開啟。')]
const csv = (): Format => ['csv', 'CSV', t('純文字表格，適合匯入其他系統。')]
const jsonl = (): Format => ['jsonl', 'JSON Lines', t('每行一筆 JSON，適合程式讀取。')]

export const requestFormats = (): Format[] => [
  xlsx(),
  csv(),
  jsonl(),
  ['combined', t('Combined（Apache、nginx）'), t('通用的記錄格式，適合 GoAccess 等分析工具。')],
  ['common', t('Common（Apache）'), t('適合較舊的分析工具，不含瀏覽器和來源頁。')],
  ['vcombined', t('Combined，前面加上網域'), t('適合一次分析多個網域。')],
  ['w3c', t('W3C（IIS）'), t('適合讀取 IIS 記錄的工具，不含網域。')],
  ['har', t('HAR（瀏覽器）'), t('可匯入瀏覽器的開發者工具，包含已記錄的標頭和內容。')],
  ['ecs', t('ECS（Elastic）'), t('適合 Elasticsearch 和 Kibana。')],
  ['otlp', t('OTLP（OpenTelemetry）'), t('適合 OpenTelemetry Collector。')],
]
/** 事件和 Caddy 訊息的。 */
export const noteFormats = (): Format[] => [xlsx(), csv(), jsonl(), ['syslog', t('syslog（RFC 5424）'), t('適合收集系統記錄的工具。')]]
/** 統計的。 */
export const tableFormats = (): Format[] => [xlsx(), csv(), jsonl()]
