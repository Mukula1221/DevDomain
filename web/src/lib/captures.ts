import { type Item, ownsHost } from './items'
import { optionLabels } from './labels'
import { dateTag, t } from './lang'
import type { Row } from './live'
import { serverDomain } from './projects'
import { isCut } from './requests'
import { siteOfProject } from './sites'
import { isZeroTime } from './time'
import type { AppState, Capture, CaptureDetail, LogEntry, Mock, Options, Site } from './types'

/** 連線的表格上的一列。capture 是有記錄完整內容的。id 是 0 的不在連線記錄裡：還在進行中，或重送的。 */
export type RequestRow = Row<LogEntry> & { capture?: Capture; running?: true }

export const rowOf = (c: Capture): RequestRow & Capture => ({ ...c, id: 0, capture: c, ...(isZeroTime(c.ended) && { running: true }) })

/** 把連線記錄和記下的內容合成一份。進行中和重送的不在連線記錄裡，進行中的排最上面。
 * wanted 是不在記錄裡的要不要列出來。older 是還有更舊的沒有列出來，比最舊的那一列還早的就先不列。 */
export function merge(rows: Row<LogEntry>[], captures: Capture[], wanted: (row: RequestRow & Capture) => boolean = () => true, older = false): RequestRow[] {
  if (captures.length === 0) return rows
  const left = new Map(captures.map((c) => [c.uuid, c]))
  const known = rows.map((r): RequestRow => {
    const capture = r.uuid ? left.get(r.uuid) : undefined
    if (!capture) return r
    left.delete(capture.uuid)
    return isCut(r) ? { ...capture, ...r, millis: capture.millis, capture } : { ...r, capture } // 傳到一半斷線的，Caddy 來不及寫花多久和接到哪裡
  })
  const at = (r: RequestRow) => Date.parse(r.time)
  const oldest = older && rows.length > 0 ? at(rows.at(-1)!) : -Infinity
  const more = [...left.values()].map(rowOf).filter((r) => wanted(r) && (r.running || at(r) >= oldest))
  return [...more.filter((r) => r.running), ...[...known, ...more.filter((r) => !r.running)].toSorted((a, b) => at(b) - at(a))]
}

/** 在這幾個網域打開「記錄完整內容」時要記哪些。代表整個專案的，每個分支的網址也一起。 */
export const keysOf = (items: Item[]): string[] => [...new Set(items.flatMap((i) => [i.site ? `site:${i.site.id}` : '', i.whole && i.project ? `project:${i.project.id}` : '']).filter(Boolean))]

/** 假回應要存在哪個網域。專案自動的網域還沒有存過，回傳新的一筆。固定接到某個分支的不能存，因為存成網域之後會跟著使用中的分支走。 */
export function homeOf(host: string, { config, host: { state }, defaults }: Pick<AppState, 'config' | 'host' | 'defaults'>): Site | undefined {
  const sites = config?.sites ?? []
  const site = sites.find((s) => s.domains.includes(host)) ?? sites.find((s) => ownsHost(s, host))
  if (site) return site
  for (const project of state?.projects ?? []) {
    const server = project.servers.find((s) => serverDomain(project, s) === host)
    if (server) return siteOfProject(defaults.site, project, server.path, host)
  }
  return undefined
}


/** 會改變看到的結果的設定，開著的有哪些。寫在標題下面，忘記關的時候才找得到原因。 */
export function activeFilters(o: Options): string[] {
  const on = (list: { off: boolean }[]) => list.filter((x) => !x.off).length
  return [
    o.network && t('模擬網路中'), on(o.mocks) > 0 && t('{n}個假回應', on(o.mocks)), o.limit && optionLabels().limit, o.cache && optionLabels().cache, o.mirror && optionLabels().mirror, on(o.replace) > 0 && optionLabels().replace, on(o.errorPages) > 0 && optionLabels().errorPages,
  ].filter((text) => text !== false)
}

export type Field = { name: string; value: string } | { name: string; file: string; type: string; size: number }

/** 內容要怎麼顯示。 */
export type Look = { kind: 'empty' | 'image' | 'binary' } | { kind: 'text' | 'json'; text: string } | { kind: 'fields'; fields: Field[] }

/** 瀏覽器可以當成圖片顯示的，跟後端的一樣。 */
const pictures = new Set(['png', 'jpeg', 'gif', 'webp', 'avif', 'bmp', 'x-icon', 'vnd.microsoft.icon', 'svg+xml'].map((type) => `image/${type}`))
const written = /^text\/|[/+](json|xml|yaml|toml)$|javascript|ecmascript|graphql|ndjson|x-www-form-urlencoded/

/** 用標頭或網頁裡寫的編碼解開，都沒寫就是 UTF-8。只留到一半的最後一個字會拿掉。 */
export function decode(bytes: Uint8Array, type = ''): string {
  const start = new TextDecoder('latin1').decode(bytes.subarray(0, 1024))
  const label = /charset="?([\w-]+)/i.exec(type)?.[1] ?? /<meta[^>]+charset=["']?([\w-]+)/i.exec(start)?.[1] ?? 'utf-8'
  try {
    return new TextDecoder(label).decode(bytes, { stream: true })
  } catch {
    return new TextDecoder().decode(bytes, { stream: true }) // 沒有這種編碼
  }
}

/** 是文字的話回傳內容，不是的話回傳 null。 */
export function plainText(bytes: Uint8Array): string | null {
  if (bytes.subarray(0, 4096).includes(0)) return null
  try {
    return new TextDecoder('utf-8', { fatal: true }).decode(bytes, { stream: true })
  } catch {
    return null
  }
}

export function look(bytes: Uint8Array, contentType: string): Look {
  if (bytes.length === 0) return { kind: 'empty' }
  const type = contentType.toLowerCase().split(';')[0]!.trim()
  if (pictures.has(type)) return { kind: 'image' }
  if (type === 'multipart/form-data') return { kind: 'fields', fields: partsOf(bytes, contentType) }
  const known = written.test(type)
  const text = known ? decode(bytes, contentType) : plainText(bytes)
  if (text === null) return { kind: 'binary' }
  if (type === 'application/x-www-form-urlencoded') return { kind: 'fields', fields: [...new URLSearchParams(text)].map(([name, value]) => ({ name, value })) }
  const json = /json$/.test(type) || (!known && /^\s*[{[]/.test(text)) ? indent(text) : null
  return json === null ? { kind: 'text', text } : { kind: 'json', text: json }
}

/** 上傳檔案的表單。內容可能不是文字，所以用位置切，不能先整個變成字串。 */
function partsOf(bytes: Uint8Array, contentType: string): Field[] {
  const boundary = /boundary="?([^";]+)/i.exec(contentType)?.[1]
  if (!boundary) return []
  const raw = new TextDecoder('latin1').decode(bytes) // 一個 byte 剛好一個字，位置才會一樣
  const out: Field[] = []
  for (let at = raw.indexOf(`--${boundary}`); at >= 0; ) {
    const next = raw.indexOf(`\r\n--${boundary}`, at + 1)
    const start = at + boundary.length + (raw.startsWith('\r\n', at) ? 6 : 4)
    const split = raw.indexOf('\r\n\r\n', start)
    const end = next < 0 ? raw.length : next
    if (split < 0 || split > end) break
    const head = new TextDecoder().decode(bytes.subarray(start, split))
    const body = bytes.subarray(split + 4, end)
    const word = (key: string) => new RegExp(`[; ]${key}="((?:[^"\\\\]|\\\\.)*)"`, 'i').exec(head)?.[1]?.replace(/\\(.)/g, '$1')
    const [name = '', file] = [word('name'), word('filename')]
    out.push(file === undefined ? { name, value: decode(body) } : { name, file, type: /^content-type: *(.+)$/im.exec(head)?.[1]?.trim() ?? '', size: body.length })
    at = next
  }
  return out
}

const known = new Set(['', 'identity', 'gzip', 'x-gzip', 'deflate'])
/** 解不開的壓縮方式，都解得開是空白。 */
export const unreadable = (encoding: string): string => encoding.split(',').map((e) => e.trim().toLowerCase()).find((e) => !known.has(e)) ?? ''

/** 排好 JSON，不是 JSON 時是 null。不先轉成物件再寫回來，不然太大的數字會變掉，重複的欄位會不見。 */
export function indent(text: string): string | null {
  try {
    JSON.parse(text)
  } catch {
    return null
  }
  const out: string[] = []
  const line = (depth: number) => `\n${'  '.repeat(depth)}`
  let depth = 0
  let before = ''
  for (const [piece] of text.matchAll(/"[^"\\]*(?:\\.[^"\\]*)*"|[{}[\],:]|[^\s{}[\],:"]+/g)) {
    if (piece === '}' || piece === ']') {
      depth--
      if (before !== '{' && before !== '[') out.push(line(depth))
    } else if (before === '{' || before === '[' || before === ',') out.push(line(depth))
    out.push(piece === ':' ? ': ' : piece)
    if (piece === '{' || piece === '[') depth++
    before = piece
  }
  return out.join('')
}

const fromBase64 = (text: string) => Uint8Array.from(atob(text.replace(/-/g, '+').replace(/_/g, '/')), (c) => c.charCodeAt(0))
export const messageBytes = fromBase64

/** 標頭裡的 JWT 寫了什麼。只是解開來看，沒有檢查簽章對不對。 */
export function jwtOf(value: string): { header: object; payload: object; expires?: Date } | undefined {
  const [, header, payload] = /\b(eyJ[\w-]*)\.(eyJ[\w-]*)\.[\w-]*/.exec(value) ?? []
  if (!header || !payload) return undefined
  try {
    const [a, b] = [header, payload].map((part) => JSON.parse(new TextDecoder().decode(fromBase64(part))) as { exp?: unknown })
    return { header: a!, payload: b!, ...(typeof b!.exp === 'number' && { expires: new Date(b!.exp * 1000) }) }
  } catch {
    return undefined
  }
}

// 日期、長度、快取和 cookie 只對當時那一次有意義。CORS 的標頭由中間層照現在的來源加
const once = /^(set-cookie|date|age|expires|etag|last-modified|cache-control|pragma|vary|via|server|alt-svc|accept-ranges|connection|keep-alive|trailer|transfer-encoding|content-(length|encoding|md5|digest)|cache-status|strict-transport-security|x-devdomain-.+|access-control-(allow|max).+)$/i

/** 把看到的回應變成一個假回應。content 是解開壓縮的內容。 */
export function mockFrom(c: CaptureDetail, content: Uint8Array): Mock {
  const text = plainText(content)
  return {
    off: false, method: c.method === 'HEAD' ? 'GET' : c.method, path: c.uri.replace(/\?.*$/s, ''), status: c.status, headers: (c.responseHeaders ?? []).filter((h) => !once.test(h.name)).map(({ name, value }) => ({ name, value })),
    body: text ?? btoa(Array.from(content, (b) => String.fromCharCode(b)).join('')), base64: text === null, delay: '',
  }
}


const units: Record<string, number> = { ms: 1, s: 1000, m: 60_000, h: 3_600_000, d: 86_400_000 }
/** 1h30m 這種寫法是幾毫秒。 */
export const millisOf = (text: string) => [...text.matchAll(/([\d.]+)(ms|s|m|h|d)/g)].reduce((sum, [, n, unit]) => sum + Number(n) * units[unit!]!, 0)

/** 用平常說話的方式寫一段時間，最短 1 分鐘。 */
export function spoken(time: string | number): string {
  const minutes = Math.max(1, Math.round((typeof time === 'number' ? time : millisOf(time)) / 60_000))
  const say = (n: number, unit: string) => new Intl.NumberFormat(dateTag(), { style: 'unit', unit, unitDisplay: 'long', maximumFractionDigits: 1 }).format(n)
  return minutes < 60 ? say(minutes, 'minute') : say(minutes / 60, 'hour')
}
