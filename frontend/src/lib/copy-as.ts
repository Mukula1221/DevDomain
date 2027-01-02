import type { HeaderPair } from './types'

/** 要變成指令的請求。 */
export interface Copied {
  method: string
  url: string
  headers: HeaderPair[]
  body: string
}

// 這些由 curl 或瀏覽器自己決定，X-Forwarded-* 由 DevDomain 再加一次
const automatic = /^(host|content-length|connection|proxy-connection|keep-alive|transfer-encoding|te|trailer|upgrade|accept-encoding|forwarded|via|x-forwarded-(for|host|proto))$/i

const wanted = (headers: HeaderPair[]) => headers.filter((h) => !automatic.test(h.name))

/** 單引號裡面什麼都不用處理，只有單引號要另外寫。貼上時 Enter 以外的控制字元會不見，要用別的寫法。 */
function bash(text: string): string {
  if (!/[\0-\x08\x0b-\x1f\x7f]/.test(text)) return `'${text.replaceAll("'", `'\\''`)}'`
  const code = (c: string) => `\\x${c.charCodeAt(0).toString(16).padStart(2, '0')}`
  return `$'${text.replace(/[\\']/g, '\\$&').replaceAll('\n', '\\n').replace(/[\0-\x1f\x7f!]/g, code)}'`
}

/** cmd 先處理一次 ^ 和 %，curl 再處理一次 \ 和雙引號，所以要包兩層。反斜線只有在雙引號前面才要多寫一次。 */
function cmd(text: string): string {
  const inside = text.replace(/(\\*)\x22/g, '$1$1\\"').replace(/\\+$/, '$&$&')
  return `^"${inside.replace(/[!"#$%&<>@[\\\]^{|}]/g, '^$&').replace(/%(?=\w)/g, '%^').replace(/\r?\n/g, '^\n\n')}^"`
}

function curlWith({ method, url, headers, body }: Copied, quote: (text: string) => string, join: string, extra: string, piped = false): string {
  const parts = [`curl ${quote(url)}`]
  if (method === 'HEAD') parts.push('-I')
  else if (method !== (body ? 'POST' : 'GET')) parts.push(`-X ${quote(method)}`)
  parts.push(extra)
  if (/[[\]{}]/.test(url)) parts.push('--globoff') // 不加的話，中括號和大括號會被當成一次抓好幾個
  if (headers.some((h) => /^accept-encoding$/i.test(h.name))) parts.push('--compressed')
  for (const { name, value } of wanted(headers)) parts.push(`-H ${quote(value.trim() ? `${name}: ${value}` : `${name};`)}`) // 沒有內容的要寫分號，寫冒號會變成不送
  if (body) parts.push(piped ? '--data-binary @-' : `--data-raw ${quote(body)}`)
  return parts.join(join)
}

/** Git Bash 和 WSL 不看 Windows 的憑證清單，連的又是自己電腦上的網域，所以加 -k。 */
export function curl(request: Copied): string {
  // Windows 的 curl 會把指令裡的中文換成 Big5 這類舊的編碼，從 stdin 送才不會變
  const piped = /[^\0-\x7f]/.test(request.body)
  return `${piped ? `printf '%s' ${bash(request.body)} | ` : ''}${curlWith(request, bash, ' \\\n  ', '-k', piped)}`
}

/** Windows 的 curl 會去問憑證有沒有撤銷，自己產生的憑證沒有地方可以問，所以不檢查這一項。 */
export const curlCmd = (request: Copied) => curlWith(request, cmd, ' ^\n  ', '--ssl-no-revoke')

/** 彎的引號對 PowerShell 來說也是單引號。 */
const shell = (text: string) => `'${text.replace(/['\u2018\u2019\u201a\u201b]/g, '$&$&')}'`

/** Windows 內建的 5.1 不認得 .localhost 的網域，所以照 7 的寫法。 */
export function powerShell({ method, url, headers, body }: Copied): string {
  const parts = [`Invoke-WebRequest -SkipHeaderValidation -Uri ${shell(url)}`]
  if (method !== 'GET') parts.push(`-Method ${shell(method)}`)
  if (wanted(headers).length > 0) parts.push(`-Headers @{\n${wanted(headers).map((h) => `    ${shell(h.name)} = ${shell(h.value)}\n`).join('')}  }`)
  if (body) parts.push(`-Body ${/[^\0-\x7f]/.test(body) ? `([Text.Encoding]::UTF8.GetBytes(${shell(body)}))` : shell(body)}`)
  return parts.join(' `\n  ')
}
// 瀏覽器不讓網頁自己設定的
const forbidden = /^(cookie|user-agent|origin|referer|date|dnt|expect|sec-.*|proxy-.*|access-control-request-.*)$/i

export function fetchCode({ method, url, headers, body }: Copied): string {
  const sent: Record<string, string> = {}
  for (const { name, value } of wanted(headers).filter((h) => !forbidden.test(h.name))) sent[name] = name in sent ? `${sent[name]}, ${value}` : value
  const options = {
    ...(method !== 'GET' && { method }),
    ...(Object.keys(sent).length > 0 && { headers: sent }),
    ...(body && method !== 'GET' && method !== 'HEAD' && { body }),
    ...(headers.some((h) => /^cookie$/i.test(h.name)) && { credentials: 'include' }),
  }
  return `await fetch(${JSON.stringify(url)}${Object.keys(options).length > 0 ? `, ${JSON.stringify(options, null, 2)}` : ''})`
}
