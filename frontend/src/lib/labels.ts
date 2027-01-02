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
  ['redirect', t('自動轉址到 HTTPS')],
  ['both', t('同時提供 HTTP 和 HTTPS')],
  ['off', t('只提供 HTTP')],
]
export const tlsVersions = [
  ['', '1.2'],
  ['tls1.3', '1.3'],
] as const
export const hostModes = (): Choices<Options['hostHeader']> => [
  ['auto', t('自動')],
  ['keep', t('保留網域')],
  ['target', t('使用目標位址')],
  ['custom', t('自訂')],
]
export const verifyModes = (): Choices<Options['verifyTarget']> => [
  ['auto', t('自動')],
  ['on', t('驗證｜憑證')],
  ['off', t('不驗證｜憑證')],
]
export const balances = () => [
  ['first', t('依序，無法連線時使用下一個')],
  ['round_robin', t('輪流')],
  ['random', t('隨機')],
  ['least_conn', t('連線數最少')],
  ['ip_hash', t('依來源 IP 固定')],
  ['cookie', t('依 cookie 固定')],
  ['header', t('依標頭固定')],
  ['query', t('依網址參數固定')],
] as const
export const limitKeys = (): Choices<Options['limitBy']> => [
  ['ip', t('依來源 IP')],
  ['header', t('依標頭內容')],
  ['all', t('全部合併計算')],
]
/** 模擬網路失敗時瀏覽器會看到什麼。 */
export const failures = () => [['0', t('中斷連線')] as const, ...[500, 502, 503, 504].map((status) => [`${status}`, t('回應{status}', status)] as const)]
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
export const forwardProtocols = [
  ['tcp', 'TCP'],
  ['udp', 'UDP'],
] as const
export const tlsModes = (): Choices<TLSMode> => [
  ['off', t('關閉｜選項')],
  ['on', t('開啟｜選項')],
  ['postgres', t('PostgreSQL 模式')],
]
export const proxyVersions = (): Choices<ForwardOptions['proxyProtocol']> => [
  ['off', t('關閉｜選項')],
  ['v1', 'v1'],
  ['v2', 'v2'],
]
export const logLevels = () => [
  ['ERROR', t('錯誤')],
  ['WARN', t('警告')],
  ['INFO', t('資訊｜記錄等級')],
  ['DEBUG', t('偵錯')],
] as const

export const alertPlaces = (): Choices<Settings['alertTo']> => [
  ['', t('不通知')],
  ['slack', 'Slack'],
  ['teams', 'Microsoft Teams'],
  ['discord', 'Discord'],
  ['json', t('自訂網址')],
]
export const alertKinds = () => [
  ['crash', t('伺服器異常停止')],
  ['fail', t('伺服器啟動失敗')],
  ['caddy', t('Caddy 停止')],
  ['down', t('目標無法連線')],
  ['up', t('目標恢復')],
  ['disk', t('磁碟空間不足')],
] as const

/** 連到目標的設定，網域和 port 轉送都有。 */
const connecting = () => ({ verifyTarget: t('驗證目標的憑證'), balance: t('負載平衡'), dialTimeout: t('連線逾時'), retryAfter: t('重試間隔') })
const pool = () => ({ targets: t('目標'), shares: t('比重和停用') })
export const dialLabels = () => ({ ...pool(), ...connecting() })

export const actionLabels = (): Record<keyof Action, string> => ({
  ...pool(),
  type: t('類型'),
  scheme: t('目標的通訊協定'),
  project: t('專案'),
  server: t('專案的伺服器'),
  folder: t('資料夾'),
  spa: t('找不到檔案時傳回 index.html'),
  browse: t('沒有 index.html 時列出檔案'),
  phpRoot: t('PHP 端的資料夾路徑'),
  redirectTo: t('轉址目標'),
  redirectCode: t('轉址方式'),
  keepPath: t('保留原路徑'),
  body: t('內容'),
  status: t('狀態碼'),
  contentType: t('內容類型'),
})

export const optionLabels = (): Record<keyof Options, string> => ({
  ...connecting(),
  https: 'HTTPS',
  cert: t('憑證'),
  minTLS: t('TLS 最低版本'),
  hostHeader: t('傳給目標的 Host'),
  hostHeaderValue: t('自訂 Host'),
  balanceKey: t('固定依據的名稱'),
  responseTimeout: t('回應逾時'),
  streamCloseDelay: t('WebSocket 延後中斷'),
  waitFor: t('等待伺服器重新啟動'),
  maxFails: t('判定異常的失敗次數'),
  failStatus: t('視為失敗的狀態碼'),
  healthPath: t('健康檢查路徑'),
  healthEvery: t('健康檢查間隔'),
  healthTimeout: t('健康檢查逾時'),
  healthStatus: t('視為正常的狀態碼'),
  compress: t('壓縮回應'),
  cors: t('允許跨來源請求（CORS）'),
  corsOrigins: t('允許的來源'),
  maxBody: t('上傳大小上限'),
  requestHeaders: t('請求標頭'),
  responseHeaders: t('回應標頭'),
  username: t('帳號'),
  passwordHash: t('密碼'),
  authURL: t('登入服務'),
  authHeaders: t('轉送給目標的標頭'),
  authSkip: t('略過驗證的路徑'),
  authSignIn: t('登入頁網址'),
  accessLog: t('記錄連線'),
  custom: t('Caddyfile 指令'),
  mocks: t('假回應'),
  network: t('模擬網路'),
  networkDelay: t('延遲'),
  networkJitter: t('延遲變動範圍'),
  networkDownload: t('下載速度'),
  networkUpload: t('上傳速度'),
  networkFail: t('失敗率'),
  networkFailStatus: t('失敗時的回應'),
  networkPaths: t('模擬網路的路徑'),
  limit: t('限制次數'),
  limitCount: t('次數上限'),
  limitPer: t('計算期間'),
  limitBy: t('計算方式'),
  limitHeader: t('依據的標頭'),
  limitPaths: t('限制次數的路徑'),
  cache: t('快取'),
  cacheFor: t('快取時間'),
  cacheObey: t('遵循伺服器的 Cache-Control'),
  cacheLogin: t('快取登入後的內容'),
  cachePaths: t('快取的路徑'),
  mirror: t('複製請求'),
  mirrorTarget: t('複製目標'),
  mirrorTimeout: t('複製請求逾時'),
  mirrorPaths: t('複製請求的路徑'),
  replace: t('取代文字'),
  errorPages: t('自訂錯誤頁'),
})

export const forwardLabels = (): Record<'name' | 'protocol' | 'port' | 'targets' | 'shares' | keyof ForwardOptions, string> & Partial<Record<keyof Forward, string>> => ({
  name: t('名稱'),
  protocol: t('通訊協定'),
  port: t('本機 port'),
  ...dialLabels(),
  idleTimeout: t('閒置逾時'),
  maxConns: t('連線數上限'),
  delay: t('模擬延遲'),
  allow: t('允許的來源 IP'),
  proxyProtocol: t('傳送來源 IP'),
  tls: t('接收 TLS 連線'),
  certDomain: t('憑證網域'),
  targetTLS: t('使用 TLS 連線到目標'),
  ssh: t('透過 SSH 主機'),
})

export const settingLabels = (): Record<keyof Settings, string> => ({
  protocols: t('通訊協定'),
  readHeaderTimeout: t('讀取標頭逾時'),
  readBodyTimeout: t('讀取內容逾時'),
  writeTimeout: t('傳送回應逾時'),
  idleTimeout: t('閒置逾時'),
  maxHeaderSize: t('標頭大小上限'),
  gracePeriod: t('套用設定時等待舊連線的時間'),
  caName: t('根憑證名稱'),
  certLifetime: t('網站憑證效期'),
  intermediateLifetime: t('中繼憑證效期'),
  logLevel: t('記錄等級'),
  logMaxSize: t('連線記錄檔案大小上限'),
  logKeep: t('連線記錄舊檔案保留份數'),
  historyKeep: t('變更紀錄保留筆數'),
  statsDays: t('統計保留天數'),
  statsPaths: t('每個網域的統計路徑上限'),
  eventMaxSize: t('事件檔案大小上限'),
  eventKeep: t('事件舊檔案保留份數'),
  alertTo: t('通知方式'),
  alertUrl: t('網址'),
  alertOn: t('通知時機'),
  alertGroup: t('相同事件的合併時間'),
  alertTries: t('傳送失敗的重試次數'),
  benchClients: t('同時連線數上限'),
  benchTime: t('測試時間上限'),
  benchTimeout: t('單一請求逾時'),
  benchKeep: t('每個網域保留的測試次數'),
  updateCheckHours: t('檢查新版的間隔（小時）'),
  autoDownload: t('自動下載新版'),
  hostAddress: t('container 連線到本機的位址'),
  globalOptions: t('全域選項'),
  extraCaddyfile: t('自訂網域設定'),
  forwardRecent: t('port 轉送保留的連線筆數'),
  issuedLifetime: t('port 轉送的憑證效期'),
  downloadLifetime: t('下載憑證的效期'),
  certWarn: t('自訂憑證到期前提醒'),
  mailOn: t('收信'),
  mailPort: t('收信 port'),
  mailKeep: t('信件保留封數'),
  mailMaxSize: t('單封信件大小上限'),
  mailTLS: t('支援加密（STARTTLS）'),
  mailNotify: t('收到信件時通知'),
  shareFor: t('手機預覽的有效時間'),
  shareAddress: t('手機預覽使用的位址'),
  loginFor: t('登入有效時間'),
  inspectFor: t('記錄完整內容的時間'),
  inspectBody: t('單一內容大小上限'),
  inspectHold: t('記錄內容的保存時間'),
  inspectFile: t('單一檔案大小上限'),
  inspectDisk: t('記錄內容的總大小上限'),
  inspectSync: t('寫入磁碟的間隔'),
  inspectWait: t('等待磁碟寫入的時間上限'),
  diskWarn: t('磁碟空間不足時提醒'),
  cacheSize: t('快取的總大小上限'),
  mockSize: t('假回應的大小上限'),
  holdSize: t('暫存內容的大小上限'),
})
