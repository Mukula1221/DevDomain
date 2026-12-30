import type { OS } from './browser'
import { leftToRight, t } from './lang'
import type { LogEntry } from './types'

const meanings = (): Record<number, string> => ({
  101: t('切換為 WebSocket'), 201: t('已建立'), 204: t('成功，沒有內容'), 206: t('部分內容'),
  301: t('永久轉址'), 304: t('內容未變更，使用瀏覽器快取'), 308: t('永久轉址'),
  400: t('請求格式錯誤'), 401: t('尚未登入'), 403: t('沒有權限'), 404: t('找不到'), 405: t('不支援這個方法'), 409: t('與目前狀態衝突'), 413: t('內容過大'), 415: t('不支援的內容類型'), 422: t('欄位驗證失敗'),
  429: t('請求次數過多'), 499: t('用戶端中斷連線'), 501: t('不支援這個功能'), 502: t('無法連線到伺服器'), 503: t('暫時無法使用'), 504: t('伺服器回應逾時'),
})

/** 狀態碼是什麼意思。沒列到的照第一位數字說。 */
export function statusText(status: number): string {
  const exact = meanings()[status]
  if (exact) return exact
  if (status >= 500) return t('伺服器錯誤')
  if (status >= 400) return t('請求錯誤')
  if (status >= 300) return t('轉址到其他網址')
  return status === 0 ? t('中斷') : t('成功')
}

export const toneOf = (status: number) => (status >= 500 || status === 0 ? 'bad' : status >= 400 ? 'warn' : 'ok')

/** 「只顯示錯誤」會留下的。還沒有回應的不算。 */
export const isFailed = ({ status, running }: { status: number; running?: true }) => status >= 400 || (status === 0 && !running)

/** 傳到一半斷線。這時候不知道花了多久，一律是 0。 */
export const isCut = ({ millis }: Pick<LogEntry, 'millis'>) => millis === 0

export const duration = (ms: number) => leftToRight(ms >= 1000 ? `${(ms / 1000).toFixed(1)} s` : `${Math.max(1, Math.round(ms))} ms`)

/** 1 KB 是 1000 個 byte，跟設定裡填的「512KB」一樣。 */
export function bytes(n: number): string {
  let size = n
  for (const unit of ['B', 'KB', 'MB', 'GB']) {
    if (size < 1000 || unit === 'GB') return leftToRight(`${unit === 'B' || size >= 10 ? Math.round(size) : size.toFixed(1)} ${unit}`)
    size /= 1000
  }
  return ''
}

/** 沒有接到伺服器，照網域的哪一項設定回答的。 */
export const byText = (by: NonNullable<LogEntry['by']>): string => ({ mock: t('假回應｜這一筆是假回應回答的'), cache: t('快取'), limit: t('限制次數'), network: t('模擬網路') })[by]

/** 以前的記錄看不出有沒有用 https，當成有。 */
export const urlOf = ({ host, port, uri, tls, uuid }: LogEntry) => `${tls || !uuid ? 'https' : 'http'}://${host}${port ? `:${port}` : ''}${uri}`

/** 貼到終端機就能重送一次。標頭和內容沒有記，只有方法和網址。 */
export function curlOf(request: LogEntry, os: OS): string {
  const url = urlOf(request).replaceAll("'", '%27').replaceAll('"', '%22')
  const windows = os === 'windows'
  // PowerShell 和 cmd 都認得雙引號，但是 PowerShell 會把裡面的 $ 和 ` 換掉
  const quoted = windows && !/[$\x60]/.test(url) ? `"${url}"` : `'${url}'`
  const { method } = request
  return [
    windows ? 'curl.exe' : 'curl', // Windows PowerShell 的 curl 是別的指令
    windows && url.startsWith('https:') && '--ssl-no-revoke', // 自己簽的憑證，查不到有沒有被撤銷
    method === 'HEAD' ? '--head' : method !== 'GET' && /^[A-Z]+$/.test(method) && `-X ${method}`,
    quoted,
  ]
    .filter(Boolean)
    .join(' ')
}

// 順序不能換：Edge 和 Chrome 的裡面也有 Safari，iPhone 的裡面也有 Mac OS X
const browsers: [RegExp, string][] = [[/Edg(?:e|A|iOS)?\/(\d+)/, 'Edge'], [/OPR\/(\d+)/, 'Opera'], [/(?:Firefox|FxiOS)\/(\d+)/, 'Firefox'], [/(?:Chrome|CriOS)\/(\d+)/, 'Chrome'], [/Version\/(\d+)[\d.]* (?:Mobile\/\S+ )?Safari/, 'Safari']]
const systems: [RegExp, string][] = [[/iPhone|iPad/, 'iOS'], [/Android/, 'Android'], [/Windows/, 'Windows'], [/Mac OS X/, 'macOS'], [/Linux/, 'Linux']]

/** 並列的幾項，中間空一個全形的格子。空的跳過。 */
export const apart = (...items: (string | false | undefined)[]) => items.filter(Boolean).join('　') // i18n-ignore

/** 從 User-Agent 看是什麼瀏覽器，例如 Chrome 143　Windows。不是瀏覽器的寫程式自己報的名稱。 */
export function browserOf(agent = ''): string {
  for (const [look, name] of browsers) {
    const version = look.exec(agent)?.[1]
    if (version) return apart(`${name} ${version}`, systems.find(([os]) => os.test(agent))?.[1])
  }
  return agent.split(' ')[0]!.replace('/', ' ')
}

// 跟提示頁一樣的幾種
const pages = (): Record<string, string> => ({
  unreachable: t('目標沒有回應'), nohost: t('背景程式未執行'), stopped: t('伺服器未執行'), starting: t('伺服器啟動中'), off: t('已暫停'), paused: t('已暫停'), missing: t('沒有設定這個網域'),
  away: t('無法連線到其他主機'), untrusted: t('不信任其他主機的憑證'), nofolder: t('找不到這個資料夾'), nofile: t('找不到這個檔案'), container: t('container 未執行'),
})

/** 為什麼出錯。伺服器自己回的錯誤，這裡不知道原因，是空白。 */
export const reasonOf = (request: Pick<LogEntry, 'page' | 'error' | 'millis'>): string =>
  pages()[request.page ?? ''] ?? (request.error || (isCut(request) ? t('傳輸中斷，可能已離開頁面或伺服器停止。') : ''))

/** 搜尋會比對的內容。 */
export const wordsOf = ({ method, host, uri, status, target = '', branch = '', agent = '' }: LogEntry) => `${method} ${host}${uri} ${status} ${target} ${branch} ${agent}`.toLowerCase()
