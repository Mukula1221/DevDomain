import type { Status } from './items'
import { t } from './lang'
import { shareOf } from './targets'
import type { Pool } from './types'

/** 一筆 port 轉送。 */
export interface Forward extends Pool {
  id: string
  rev: number
  name: string
  protocol: 'tcp' | 'udp'
  /** 開在這台電腦的哪個 port。 */
  port: number
  paused: boolean
  options: ForwardOptions
}

/** postgres 是先問一句，對方說好才開始加密。 */
export type TLSMode = 'off' | 'on' | 'postgres'

export interface ForwardOptions {
  balance: string
  retryAfter: string
  dialTimeout: string
  idleTimeout: string
  maxConns: number
  delay: string
  allow: string[]
  proxyProtocol: 'off' | 'v1' | 'v2'
  tls: TLSMode
  certDomain: string
  targetTLS: TLSMode
  verifyTarget: 'auto' | 'on' | 'off'
  ssh: string
}

/** busy 是 port 被佔住，對方放掉就會自己接上。broken 是要使用者處理。 */
export type DoorState = 'listening' | 'paused' | 'busy' | 'broken'

export interface ForwardStatus {
  state: DoorState
  why: string
  conns: number
  /** state 是空白代表還不知道。 */
  targets: { address: string; state: string; why: string; conns: number }[]
  /** stopped 是要使用者處理，不會自己再試。 */
  ssh: { state: 'connecting' | 'connected' | 'retrying' | 'stopped'; why: string } | null
}

export interface ForwardConn {
  id: number
  from: string
  to: string
  at: string
  millis: number
  sent: number
  received: number
  open: boolean
  end: string
  bad: boolean
}

export interface ForwardDetail extends ForwardStatus {
  since: string
  total: number
  sent: number
  received: number
  recent: ForwardConn[]
}

/** 轉送和收信現在怎樣。by 是誰在跑，空白是這樣啟動的不能用。 */
export interface EdgeView {
  by: '' | 'host' | 'container'
  online: boolean
  state: { revision: string; forwards: Record<string, ForwardStatus>; mail: { state: DoorState; why: string; unread: number; total: number } } | null
  /** 每筆轉送接到什麼服務，例如 PostgreSQL。看不出來的沒有。 */
  services: Record<string, string> | null
}

export interface Letter {
  id: number
  at: string
  from: string
  subject: string
  preview: string
  /** 寄信時說的寄件人，跟信裡寫的可以不一樣。 */
  sender: string
  /** 真的寄給誰，密件副本也在裡面。 */
  to: string[]
  size: number
  files: number
  read: boolean
}

export interface MailList {
  letters: Letter[]
  unread: number
  total: number
  more: boolean
}

/** 後端解不開的編碼 text 是空白，charset 說是哪一種，raw 是原本的內容（base64）。 */
export interface MailBody {
  text: string
  charset: string
  raw?: string
}

export interface MailDetail extends Letter {
  headers: { name: string; value: string }[]
  text: MailBody
  html: boolean
  /** 內容裡有外面的圖片。 */
  remote: boolean
  /** 沒有純文字的內容，text 是從網頁格式轉出來的。 */
  converted: boolean
  parts: { n: number; name: string; type: string; size: number; inline: boolean }[]
}

/** 收信的設定。這幾項在「信件」頁改，其他的在「設定」頁。 */
export interface MailSettings {
  mailOn: boolean
  mailPort: number
  mailKeep: number
  mailMaxSize: string
  mailTLS: boolean
  mailNotify: boolean
}

export const mailFields = ({ mailOn, mailPort, mailKeep, mailMaxSize, mailTLS, mailNotify }: MailSettings): MailSettings => ({ mailOn, mailPort, mailKeep, mailMaxSize, mailTLS, mailNotify })

/** 程式要連的位址。 */
export const portText = ({ port, protocol }: Pick<Forward, 'port' | 'protocol'>) => `localhost:${port}${protocol === 'udp' ? '/udp' : ''}`

export const forwardTitle = (f: Forward) => f.name || `localhost:${f.port}`

const samePort = (a: Forward, b: Forward) => a.port === b.port && a.protocol === b.protocol

/** 正在用同一個 port 的是哪一筆。 */
export const portTaker = (all: Forward[], f: Forward) => all.find((x) => x.id !== f.id && !x.paused && samePort(x, f))

/** 是不是同一筆：接到同一個地方，或同一個 port 而且名稱一樣。跟後端匯入時用的規則一樣。 */
export function sameForward(a: Forward, b: Forward): boolean {
  const goesTo = ({ targets, options: { ssh, tls, targetTLS, verifyTarget, certDomain } }: Forward) => JSON.stringify([targets, ssh, tls, targetTLS, verifyTarget, certDomain])
  return samePort(a, b) && (goesTo(a) === goesTo(b) || forwardTitle(a) === forwardTitle(b))
}

/** 建立 container 時要加的參數。沒有背景程式時，port 要先開放才連得到。 */
export const publishFlag = (port: number, protocol: Forward['protocol']) => `-p 127.0.0.1:${port}:${port}${protocol === 'udp' ? '/udp' : ''}`

/** 使用者自己在終端機連一次用的。 */
export function sshCommand(via: string): string {
  const [host, port] = via.split(':')
  return port ? `ssh -p ${port} ${host}` : `ssh ${host}`
}

/** 圓點的顏色和旁邊的字。bad 是要使用者處理的。 */
export function forwardStatus(f: Forward, edge: EdgeView): Status {
  if (f.paused) return { tone: 'paused', text: t('已暫停') }
  if (!edge.online || !edge.state) return { tone: 'off', text: t('無法取得狀態') }
  const now = edge.state.forwards[f.id]
  if (!now || now.state === 'paused') return { tone: 'moving', text: t('尚未生效') }
  if (now.state !== 'listening') return { tone: 'bad', text: now.why }
  switch (now.ssh?.state) {
    case 'connecting':
      return { tone: 'moving', text: t('正在連線到{host}', f.options.ssh) }
    case 'retrying':
      return { tone: 'moving', text: t('SSH 連線中斷，正在重試') }
    case 'stopped':
      return { tone: 'bad', text: now.ssh.why }
  }
  const used = now.targets.filter((x) => !shareOf(f, x.address).off)
  const down = used.filter((x) => x.state && x.state !== 'ok')
  if (down.length === 0 || down.length < used.length) return { tone: 'on', text: t('正常') }
  return { tone: 'off', text: down.length === 1 ? down[0]!.why : t('{n}個目標都無法連線', down.length) }
}

/** 有幾筆要使用者處理，寫在左邊的「Port 轉送」旁邊。 */
export const troubled = (all: Forward[] | undefined, edge: EdgeView) => (all ?? []).filter((f) => forwardStatus(f, edge).tone === 'bad').length

/** 一個目標現在怎樣。用詞跟網域的目標一樣。 */
export function forwardTarget(f: Forward, x: ForwardStatus['targets'][number]): Status {
  if (f.paused) return { tone: 'off', text: '' }
  if (shareOf(f, x.address).off) return { tone: 'paused', text: t('已停用') }
  if (x.state === 'ok') return { tone: 'on', text: t('正常') }
  const silent = x.state === 'refused' || x.state === 'timeout'
  return { tone: x.state ? 'bad' : 'off', text: silent ? t('無回應') : x.why }
}

const content = ({ rev: _, paused: __, ...rest }: Forward) => JSON.stringify(rest)

/** 填到一半時按了暫停，草稿也要換成新的版本，不然會當成別的地方改過而存不進去。內容真的被改過的照樣擋下來。 */
export const keepForward = (draft: Forward, before: Forward, after: Forward): Forward => (content(before) === content(after) ? { ...draft, rev: after.rev, paused: after.paused } : draft)

/** 解開文字內容。瀏覽器認得的編碼比後端多，真的不認得就說是哪一種。 */
export function decoded({ text, charset, raw }: MailBody): { text: string; unknown?: string } {
  if (!charset) return { text }
  if (!raw) return { text, unknown: charset }
  try {
    return { text: new TextDecoder(charset).decode(Uint8Array.from(atob(raw), (c) => c.charCodeAt(0))) }
  } catch {
    return { text: '', unknown: charset } // 瀏覽器也不認得這種編碼
  }
}

const address = /https?:\/\/[^\s<>"'\u3000-\u303f\uff00-\uffef]+/g

/** 把純文字裡的網址挑出來，畫面上才點得開。 */
export function linkify(text: string): (string | { url: string })[] {
  const out: (string | { url: string })[] = []
  let last = 0
  for (const found of text.matchAll(address)) {
    const url = found[0].replace(/[).,;:!?\]}]+$/, '')
    out.push(text.slice(last, found.index), { url })
    last = found.index + url.length
  }
  out.push(text.slice(last))
  return out.filter((x) => x !== '')
}

/** 寄了，但是信上沒有寫的收件人。 */
export function hiddenCopies(to: string[], headers: MailDetail['headers']): string[] {
  const written = headers.filter((h) => /^(to|cc)$/i.test(h.name)).map((h) => h.value.toLowerCase())
  if (written.length === 0) return []
  return to.filter((x) => !written.some((line) => line.split(/[\s,;<>"]+/).includes(x.toLowerCase())))
}
