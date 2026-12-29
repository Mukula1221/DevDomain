import { t } from './lang'
import type { Action, ActionType, HeaderRule, Options, Settings } from './types'

// 欄位和選項的稱呼。設定的表單和還原前列出的差異用同一份，兩邊的說法才會一樣。
// 寫成函式是因為使用者會換語言，不能在載入時就決定。

type Choices<T extends string> = readonly (readonly [T, string])[]

export const typeNames = (): Choices<ActionType> => [
  ['project', t('專案')],
  ['proxy', t('伺服器')],
  ['files', t('資料夾')],
  ['redirect', t('轉址')],
  ['respond', t('固定回應')],
]
export const schemes = () => [
  ['http', 'http'],
  ['https', 'https'],
  ['h2c', t('h2c（gRPC）')],
] as const
export const redirectCodes = () => [
  ['302', t('暫時（302）')],
  ['301', t('永久（301）')],
  ['307', t('暫時，保留方法（307）')],
  ['308', t('永久，保留方法（308）')],
] as const
export const contentTypes = () => [
  ['text/plain; charset=utf-8', t('純文字（text/plain）')],
  ['text/html; charset=utf-8', t('網頁（text/html）')],
  ['application/json', t('JSON（application/json）')],
] as const
export const httpsModes = (): Choices<Options['https']> => [
  ['redirect', t('自動轉到 HTTPS')],
  ['both', t('HTTP 和 HTTPS 都開')],
  ['off', t('只開 HTTP')],
]
export const tlsVersions = [
  ['', '1.2'],
  ['tls1.3', '1.3'],
] as const
export const hostModes = (): Choices<Options['hostHeader']> => [
  ['auto', t('自動')],
  ['keep', t('保留網域')],
  ['target', t('改成目標位址')],
  ['custom', t('自訂')],
]
export const verifyModes = (): Choices<Options['verifyTarget']> => [
  ['auto', t('自動')],
  ['on', t('要檢查')],
  ['off', t('不檢查')],
]
export const balances = () => [
  ['first', t('照順序，前面的沒開才用下一個')],
  ['round_robin', t('輪流')],
  ['random', t('隨機')],
  ['least_conn', t('連線最少的')],
  ['ip_hash', t('同一個來源固定同一個')],
  ['cookie', t('用 cookie 固定')],
  ['header', t('照標頭固定')],
  ['query', t('照網址參數固定')],
] as const
export const headerOps = (): Choices<HeaderRule['op']> => [
  ['set', t('設定｜標頭的動作')],
  ['add', t('新增')],
  ['remove', t('移除')],
]
export const protocolNames = [
  ['h1', 'HTTP/1.1'],
  ['h2', 'HTTP/2'],
  ['h3', 'HTTP/3'],
] as const
export const logLevels = () => [
  ['ERROR', t('只記錯誤')],
  ['WARN', t('錯誤和注意')],
  ['INFO', t('一般')],
  ['DEBUG', t('全部細節')],
] as const

export const actionLabels = (): Record<keyof Action, string> => ({
  type: t('類型'),
  targets: t('目標'),
  shares: t('比重和先不用'),
  scheme: t('目標的協定'),
  project: t('專案'),
  server: t('專案的伺服器'),
  folder: t('資料夾'),
  spa: t('找不到檔案時改給 index.html'),
  browse: t('沒有 index.html 時列出檔案'),
  redirectTo: t('轉去哪裡'),
  redirectCode: t('轉址方式'),
  keepPath: t('保留後面的路徑'),
  body: t('內容'),
  status: t('狀態碼'),
  contentType: t('內容類型'),
})

export const optionLabels = (): Record<keyof Options, string> => ({
  https: 'HTTPS',
  minTLS: t('TLS 最低版本'),
  hostHeader: t('傳給目標的 Host'),
  hostHeaderValue: t('自訂的 Host'),
  verifyTarget: t('檢查目標的憑證'),
  balance: t('多個目標怎麼分'),
  balanceKey: t('照哪個名稱固定'),
  dialTimeout: t('連線逾時'),
  responseTimeout: t('回應逾時'),
  streamCloseDelay: t('WebSocket 延後中斷'),
  waitFor: t('伺服器重開時先等'),
  retryAfter: t('多久之後再試'),
  maxFails: t('幾次才算壞掉'),
  failStatus: t('哪些狀態碼也算壞掉'),
  healthPath: t('定時檢查的路徑'),
  healthEvery: t('多久檢查一次'),
  healthTimeout: t('檢查最多等多久'),
  healthStatus: t('哪些狀態碼算正常'),
  compress: t('壓縮回應'),
  cors: t('允許其他網域呼叫（CORS）'),
  corsOrigins: t('允許的來源'),
  maxBody: t('上傳大小上限'),
  requestHeaders: t('送給目標的標頭'),
  responseHeaders: t('送回瀏覽器的標頭'),
  username: t('帳號'),
  passwordHash: t('密碼'),
  accessLog: t('留下連線記錄'),
  custom: t('Caddyfile 指令'),
})

export const settingLabels = (): Record<keyof Settings, string> => ({
  protocols: t('通訊協定'),
  readHeaderTimeout: t('讀標頭逾時'),
  readBodyTimeout: t('讀內容逾時'),
  writeTimeout: t('寫回應逾時'),
  idleTimeout: t('閒置連線多久關掉'),
  maxHeaderSize: t('標頭大小上限'),
  gracePeriod: t('改設定時最多等舊連線多久'),
  caName: t('憑證名稱'),
  certLifetime: t('網站憑證多久換一次'),
  intermediateLifetime: t('中繼憑證多久換一次'),
  logLevel: t('記多細'),
  logMaxSize: t('一個檔案最大'),
  logKeep: t('舊檔案保留幾份'),
  historyKeep: t('變更紀錄保留幾筆'),
  statsDays: t('統計保留幾天'),
  statsPaths: t('統計裡每個網域最多幾個路徑'),
  eventMaxSize: t('事件的檔案最大'),
  eventKeep: t('事件的舊檔案保留幾份'),
  updateCheckHours: t('幾小時檢查一次新版'),
  autoDownload: t('自動下載新版'),
  hostAddress: t('連回這台電腦的位址'),
  globalOptions: t('全域選項'),
  extraCaddyfile: t('其他網域'),
})
