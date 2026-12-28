import type { Action, ActionType, HeaderRule, Options, Settings } from './types'

// 欄位和選項的稱呼。設定的表單和還原前列出的差異用同一份，兩邊的說法才會一樣。

type Choices<T extends string> = readonly (readonly [T, string])[]

export const typeNames: Choices<ActionType> = [
  ['project', '專案'],
  ['proxy', '伺服器'],
  ['files', '資料夾'],
  ['redirect', '轉址'],
  ['respond', '固定回應'],
]
export const schemes = [
  ['http', 'http'],
  ['https', 'https'],
  ['h2c', 'h2c（gRPC）'],
] as const
export const redirectCodes = [
  ['302', '暫時（302）'],
  ['301', '永久（301）'],
  ['307', '暫時，保留方法（307）'],
  ['308', '永久，保留方法（308）'],
] as const
export const contentTypes = [
  ['text/plain; charset=utf-8', '純文字（text/plain）'],
  ['text/html; charset=utf-8', '網頁（text/html）'],
  ['application/json', 'JSON（application/json）'],
] as const
export const httpsModes: Choices<Options['https']> = [
  ['redirect', '自動轉到 HTTPS'],
  ['both', 'HTTP 和 HTTPS 都開'],
  ['off', '只開 HTTP'],
]
export const tlsVersions = [
  ['', '1.2'],
  ['tls1.3', '1.3'],
] as const
export const hostModes: Choices<Options['hostHeader']> = [
  ['auto', '自動'],
  ['keep', '保留網域'],
  ['target', '改成目標位址'],
  ['custom', '自訂'],
]
export const verifyModes: Choices<Options['verifyTarget']> = [
  ['auto', '自動'],
  ['on', '要檢查'],
  ['off', '不檢查'],
]
export const balances = [
  ['first', '照順序，前面的沒開才用下一個'],
  ['round_robin', '輪流'],
  ['random', '隨機'],
  ['least_conn', '連線最少的'],
  ['ip_hash', '同一個來源固定同一個'],
  ['cookie', '用 cookie 固定'],
] as const
export const headerOps: Choices<HeaderRule['op']> = [
  ['set', '設定'],
  ['add', '新增'],
  ['remove', '移除'],
]
export const protocolNames = [
  ['h1', 'HTTP/1.1'],
  ['h2', 'HTTP/2'],
  ['h3', 'HTTP/3'],
] as const
export const logLevels = [
  ['ERROR', '只記錯誤'],
  ['WARN', '錯誤和注意'],
  ['INFO', '一般'],
  ['DEBUG', '全部細節'],
] as const

export const actionLabels: Record<keyof Action, string> = {
  type: '類型',
  targets: '目標',
  scheme: '目標的協定',
  project: '專案',
  server: '專案的伺服器',
  folder: '資料夾',
  spa: '找不到檔案時改給 index.html',
  browse: '沒有 index.html 時列出檔案',
  redirectTo: '轉去哪裡',
  redirectCode: '轉址方式',
  keepPath: '保留後面的路徑',
  body: '內容',
  status: '狀態碼',
  contentType: '內容類型',
}

export const optionLabels: Record<keyof Options, string> = {
  https: 'HTTPS',
  minTLS: 'TLS 最低版本',
  hostHeader: '傳給目標的 Host',
  hostHeaderValue: '自訂的 Host',
  verifyTarget: '檢查目標的憑證',
  balance: '多個目標怎麼分',
  dialTimeout: '連線逾時',
  responseTimeout: '回應逾時',
  streamCloseDelay: 'WebSocket 延後中斷',
  compress: '壓縮回應',
  cors: '允許其他網域呼叫（CORS）',
  corsOrigins: '允許的來源',
  maxBody: '上傳大小上限',
  requestHeaders: '送給目標的標頭',
  responseHeaders: '送回瀏覽器的標頭',
  username: '帳號',
  passwordHash: '密碼',
  accessLog: '留下連線記錄',
  custom: 'Caddyfile 指令',
}

export const settingLabels: Record<keyof Settings, string> = {
  protocols: '通訊協定',
  readHeaderTimeout: '讀標頭逾時',
  readBodyTimeout: '讀內容逾時',
  writeTimeout: '寫回應逾時',
  idleTimeout: '閒置連線多久關掉',
  maxHeaderSize: '標頭大小上限',
  gracePeriod: '改設定時最多等舊連線多久',
  caName: '憑證名稱',
  certLifetime: '網站憑證多久換一次',
  intermediateLifetime: '中繼憑證多久換一次',
  logLevel: '記多細',
  logMaxSize: '一個檔案最大',
  logKeep: '舊檔案保留幾份',
  historyKeep: '變更紀錄保留幾筆',
  updateCheckHours: '幾小時檢查一次新版',
  hostAddress: '連回這台電腦的位址',
  globalOptions: '全域選項',
  extraCaddyfile: '其他網域',
}
