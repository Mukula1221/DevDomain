import { t } from './lang'
import type { Forward, ForwardOptions, TLSMode } from './edge'
import type { Action, ActionType, HeaderRule, Options, Settings } from './types'

// 欄位和選項的稱呼。設定的表單和還原前列出的差異用同一份，兩邊的說法才會一樣。
// 寫成函式是因為使用者會換語言，不能在載入時就決定。

type Choices<T extends string> = readonly (readonly [T, string])[]

export const typeNames = (): Choices<ActionType> => [
  ['project', t('專案')],
  ['proxy', t('伺服器')],
  ['files', t('資料夾')],
  ['php', 'PHP'],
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
export const limitKeys = (): Choices<Options['limitBy']> => [
  ['ip', t('每個來源位址各算')],
  ['header', t('照某個標頭的內容')],
  ['all', t('全部一起算')],
]
/** 模擬網路失敗時瀏覽器會看到什麼。 */
export const failures = () => [['0', t('直接斷線')] as const, ...[500, 502, 503, 504].map((status) => [`${status}`, t('回應{status}', status)] as const)]
/** 現成的網路。數字跟 Chrome 開發人員工具的一樣。 */
export const networks = () => [
  { name: '3G', networkDelay: '2s', networkDownload: '50KB', networkUpload: '50KB' },
  { name: t('慢速 4G'), networkDelay: '562.5ms', networkDownload: '180KB', networkUpload: '84.375KB' },
  { name: t('快速 4G'), networkDelay: '165ms', networkDownload: '1012.5KB', networkUpload: '168.75KB' },
]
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
/** port 轉送看不懂內容，不能照 cookie、標頭這些分。 */
export const forwardBalances = (): Choices<string> => {
  const usable = ['first', 'round_robin', 'random', 'least_conn', 'ip_hash']
  return balances().filter(([value]) => usable.includes(value))
}
export const forwardProtocols = [
  ['tcp', 'TCP'],
  ['udp', 'UDP'],
] as const
export const tlsModes = (): Choices<TLSMode> => [
  ['off', t('關')],
  ['on', t('開')],
  ['postgres', t('PostgreSQL 的方式')],
]
export const proxyVersions = (): Choices<ForwardOptions['proxyProtocol']> => [
  ['off', t('關')],
  ['v1', 'v1'],
  ['v2', 'v2'],
]
export const logLevels = () => [
  ['ERROR', t('只記錯誤')],
  ['WARN', t('錯誤和注意')],
  ['INFO', t('一般')],
  ['DEBUG', t('全部細節')],
] as const

export const alertPlaces = (): Choices<Settings['alertTo']> => [
  ['', t('不通知')],
  ['slack', 'Slack'],
  ['teams', 'Microsoft Teams'],
  ['discord', 'Discord'],
  ['json', t('自己的網址')],
]
export const alertKinds = () => [
  ['crash', t('伺服器自己停掉')],
  ['fail', t('伺服器沒有啟動成功')],
  ['caddy', t('Caddy 停掉')],
  ['down', t('目標壞掉')],
  ['up', t('目標恢復')],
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
  phpRoot: t('PHP 看到的資料夾'),
  redirectTo: t('轉去哪裡'),
  redirectCode: t('轉址方式'),
  keepPath: t('保留後面的路徑'),
  body: t('內容'),
  status: t('狀態碼'),
  contentType: t('內容類型'),
})

export const optionLabels = (): Record<keyof Options, string> => ({
  https: 'HTTPS',
  cert: t('憑證'),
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
  authURL: t('登入服務'),
  authHeaders: t('帶給目標的標頭'),
  authSkip: t('不用問的路徑'),
  authSignIn: t('沒登入時轉去'),
  accessLog: t('留下連線記錄'),
  custom: t('Caddyfile 指令'),
  mocks: t('假回應'),
  network: t('模擬網路'),
  networkDelay: t('延遲'),
  networkJitter: t('延遲每次加減'),
  networkDownload: t('下載速度'),
  networkUpload: t('上傳速度'),
  networkFail: t('失敗的比例'),
  networkFailStatus: t('失敗的時候'),
  networkPaths: t('模擬哪些路徑'),
  limit: t('限制次數'),
  limitCount: t('最多幾次'),
  limitPer: t('多久之內'),
  limitBy: t('次數怎麼算'),
  limitHeader: t('照哪個標頭'),
  limitPaths: t('限制哪些路徑'),
  cache: t('快取'),
  cacheFor: t('快取存多久'),
  cacheObey: t('照伺服器的 Cache-Control'),
  cacheLogin: t('登入後的內容也存'),
  cachePaths: t('快取哪些路徑'),
  mirror: t('複製請求'),
  mirrorTarget: t('複製到哪裡'),
  mirrorTimeout: t('複製的最多等多久'),
  mirrorPaths: t('複製哪些路徑'),
  replace: t('取代文字'),
  errorPages: t('自訂錯誤頁'),
})

export const forwardLabels = (): Record<'name' | 'protocol' | 'port' | 'targets' | keyof ForwardOptions, string> & Partial<Record<keyof Forward, string>> => ({
  name: t('名稱'),
  protocol: t('協定'),
  port: t('這台電腦的 port'),
  targets: t('目標'),
  balance: t('多個目標怎麼分'),
  retryAfter: t('連不到的目標多久後再試'),
  dialTimeout: t('連線逾時'),
  idleTimeout: t('閒置連線多久關掉'),
  maxConns: t('最多幾條連線'),
  delay: t('模擬延遲'),
  allow: t('只收這些來源'),
  proxyProtocol: t('告訴目標真正的來源'),
  tls: t('收 TLS'),
  certDomain: t('憑證的網域'),
  targetTLS: t('用 TLS 連目標'),
  verifyTarget: t('檢查目標的憑證'),
  ssh: t('透過 SSH 主機'),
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
  alertTo: t('通知到'),
  alertUrl: t('網址'),
  alertOn: t('什麼時候通知'),
  alertGroup: t('一樣的事多久合成一則'),
  alertTries: t('送不出去時試幾次'),
  benchClients: t('最多同時幾個人'),
  benchTime: t('最久量多久'),
  benchTimeout: t('一次最多等多久'),
  benchKeep: t('每個網域留最近幾次'),
  updateCheckHours: t('幾小時檢查一次新版'),
  autoDownload: t('自動下載新版'),
  hostAddress: t('連回這台電腦的位址'),
  globalOptions: t('全域選項'),
  extraCaddyfile: t('其他網域'),
  forwardRecent: t('port 轉送保留幾條最近的連線'),
  issuedLifetime: t('port 轉送的憑證多久換一次'),
  downloadLifetime: t('簽給別的程式的憑證有效多久'),
  certWarn: t('自己的憑證剩多久時提醒'),
  mailOn: t('收信'),
  mailPort: t('收信的 port'),
  mailKeep: t('保留幾封信'),
  mailMaxSize: t('一封信最大'),
  mailTLS: t('可以加密（STARTTLS）'),
  mailNotify: t('收到信時跳通知'),
  shareFor: t('用手機看多久之後關掉'),
  shareAddress: t('用手機看時開在哪個位址'),
  loginFor: t('多久要重新登入'),
  inspectFor: t('記下完整內容多久後關掉'),
  inspectKeep: t('最多記幾個請求'),
  inspectBody: t('每個內容最多記多大'),
  inspectMemory: t('記下的內容全部最多多大'),
  cacheSize: t('快取全部最多多大'),
  mockSize: t('每個假回應的內容最多多大'),
  holdSize: t('先收在記憶體的內容最多多大'),
})
