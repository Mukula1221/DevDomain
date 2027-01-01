import type { Forward, ForwardDetail, MailDetail, MailList } from './edge'
import { t } from './lang'
import type { Added, BenchInput, BenchView, Capture, CaptureDetail, CapturedMessage, Config, ErrorBody, EventEntry, ForeignPlan, HistoryEntry, HostSettings, Imported, LogEntry, MessageEntry, OwnCert, Preferences, Progress, Containers, CrateVolume, Need, Project, Proposal, Replayed, SavedGroup, ServerLogPart, Settings, ShareAddress, ShareLink, Site, Stack, StackFile, StackImage, StackRead, StorageCut, StorageItem, StorageKind, StatsRange, StatsReport, Usage } from './types'

/** 後端回報的錯誤。problems 有值時，代表某些欄位要修改。 */
export class ApiError extends Error {
  constructor(
    readonly status: number,
    readonly body: ErrorBody,
  ) {
    super(body.message)
  }
}

/** 連不到後端，通常是 container 停了。 */
export class OfflineError extends Error {
  constructor() {
    super(t('無法連線到 DevDomain，container 可能已停止'))
  }
}

/** 讀狀態最多等多久。後端問背景程式最多等 5 秒，超過這麼久就是卡住了。 */
const STATE_WAIT = 10_000

async function send(method: string, path: string, body?: unknown, signal?: AbortSignal): Promise<Response> {
  let res: Response
  try {
    res = await fetch(path, {
      method,
      headers: body === undefined ? undefined : { 'Content-Type': 'application/json' },
      body: body === undefined ? undefined : JSON.stringify(body),
      signal,
    })
  } catch {
    throw new OfflineError()
  }
  if (res.ok) return res
  const text = await res.text()
  let parsed: ErrorBody
  try {
    parsed = JSON.parse(text)
  } catch {
    parsed = { code: 'failed', message: t('伺服器回應{status}', res.status) }
  }
  throw new ApiError(res.status, parsed)
}

const json = async <T>(method: string, path: string, body?: unknown): Promise<T> => (await send(method, path, body)).json()
const post = (path: string, body: unknown = {}) => json<unknown>('POST', path, body)

interface SiteBody {
  site: Site
  password?: string
  position?: number
}

export interface LogPage<T> {
  entries: T[]
  /** 這一段有幾筆符合，entries 只有新的那些。每次都給整份的沒有這一項。 */
  matched?: number
  next: string
  /** matched 或 older 沒有算完，實際上更多。 */
  more?: boolean
  /** 下面兩項只有記下的內容才有。older 是 entries 之後還有幾筆，是連線記錄裡沒有的。 */
  older?: number
  /** 為什麼停止記錄，沒有停是空白。 */
  stopped?: string
}

/** query 是篩選，見 lib/filter.ts。 */
const page = <T>(path: string) => (query: string, cursor: string, limit: number) => json<LogPage<T>>('GET', `${path}?${query}&${new URLSearchParams({ after: cursor, limit: `${limit}` })}`)

/** 記下的內容，解開壓縮的。圖片可以直接放進畫面。 */
export const contentUrl = (id: string, part: 'request' | 'response', download = false) => `/api/captures/${id}/${part}${download ? '?download' : ''}`

/** 內容和檔名。檔名是後端取的。 */
async function file(path: string, signal: AbortSignal): Promise<{ name: string; body: Blob }> {
  const res = await send('GET', path, undefined, signal)
  const name = /filename="([^"]+)"/.exec(res.headers.get('Content-Disposition') ?? '')?.[1] ?? 'devdomain'
  try {
    return { name, body: await res.blob() }
  } catch {
    throw new Error(t('下載中斷，請再試一次')) // 開始送了才出錯，後端只能斷線，不會說原因
  }
}

export const api = {
  file,
  login: (password: string) => post('/api/login', { password }),
  logout: () => json<unknown>('DELETE', '/api/login'),
  /** password 空白是拿掉。還沒有密碼時，now 不用寫。 */
  setPassword: (now: string, password: string) => json<unknown>('PUT', '/api/password', { now, password }),
  newToken: async () => (await json<{ token: string }>('POST', '/api/token')).token,
  dropToken: () => json<unknown>('DELETE', '/api/token'),
  /** 原文，內容沒變時不用重畫。 */
  state: async () => (await send('GET', '/api/state', undefined, AbortSignal.timeout(STATE_WAIT))).text(),
  service: (action: 'start' | 'pause' | 'restart') => post(`/api/service/${action}`),
  createSite: (body: SiteBody) => json<Site>('POST', '/api/sites', body),
  updateSite: (body: SiteBody) => json<Site>('PUT', `/api/sites/${body.site.id}`, body),
  deleteSite: (id: string) => json<unknown>('DELETE', `/api/sites/${id}`),
  siteAction: (id: string, action: 'start' | 'pause') => post(`/api/sites/${id}/${action}`),
  /** ids 是新的順序。 */
  reorder: (ids: string[]) => json<unknown>('PUT', '/api/sites/order', { ids }),
  preview: async (body: SiteBody) => (await json<{ caddyfile: string }>('POST', '/api/preview', body)).caddyfile,
  /** 只看填的對不對，不會存。 */
  check: (what: 'site' | 'settings' | 'forward' | 'bench' | 'issue', body: unknown) => post(`/api/check/${what}`, body),
  saveSettings: (settings: Settings) => json<unknown>('PUT', '/api/settings', settings),
  bench: () => json<BenchView>('GET', '/api/bench'),
  startBench: (plan: BenchInput) => post('/api/bench', plan),
  stopBench: () => post('/api/bench/stop'),
  removeBench: (id: string) => json<unknown>('DELETE', `/api/bench/${id}`),
  /** 送一則測試通知，還沒存的也可以。 */
  testAlert: (to: string, url: string) => post('/api/alerts/test', { to, url }),
  reset: (all: boolean) => post('/api/reset', { all }),
  caddyfile: async () => (await send('GET', '/api/caddyfile')).text(),
  history: () => json<HistoryEntry[]>('GET', '/api/history'),
  /** 某一筆變更紀錄當時的設定。 */
  historyEntry: (id: string) => json<Config>('GET', `/api/history/${id}`),
  restore: (id: string) => post(`/api/history/${id}/restore`),
  logs: page<LogEntry>('/api/logs'),
  messages: page<MessageEntry>('/api/messages'),
  events: page<EventEntry>('/api/events'),
  /** 只清除符合的，query 空白是全部。 */
  clearLogs: (query: string) => json<unknown>('DELETE', `/api/logs?${query}`),
  /** 這次匯出讀到哪裡。total 是 0 代表不知道。 */
  exported: (ticket: string) => json<Progress>('GET', `/api/exports/${ticket}`),
  /** 下載這個網址會有幾筆。 */
  countOf: async (url: string) => (await json<{ count: number }>('GET', `${url}&count=1`)).count,
  clearMessages: () => json<unknown>('DELETE', '/api/messages'),
  /** hosts 是只看哪幾個網域，空的是全部。 */
  stats: (range: StatsRange, hosts: string[]) => json<StatsReport>('GET', `/api/stats?${new URLSearchParams([['range', range], ...hosts.map((h) => ['host', h])])}`),
  clearStats: () => json<unknown>('DELETE', '/api/stats'),
  clearEvents: () => json<unknown>('DELETE', '/api/events'),
  /** 記下的完整內容，每次都是整份。跟上次一樣時 entries 是 null。 */
  captures: page<Capture>('/api/captures'),
  /** 全部用了多少空間。 */
  storage: () => json<StorageItem[]>('GET', '/api/storage'),
  /** before 空白是全部。 */
  storageCut: (kind: StorageKind, before: string) => json<StorageCut>('GET', `/api/storage/${kind}?${new URLSearchParams({ before })}`),
  clearStorage: (kind: StorageKind, before: string) => json<StorageCut>('DELETE', `/api/storage/${kind}?${new URLSearchParams({ before })}`),
  captureUsage: () => json<{ count: number; bytes: number }>('GET', '/api/captures/usage'),
  capture: (id: string) => json<CaptureDetail>('GET', `/api/captures/${id}`),
  captureContent: async (id: string, part: 'request' | 'response') => new Uint8Array(await (await send('GET', contentUrl(id, part))).arrayBuffer()),
  /** from 是第一則是第幾則，前面的可能已經丟掉了。 */
  captureMessages: (id: string, after: number) => json<{ messages: CapturedMessage[]; from: number }>('GET', `/api/captures/${id}/messages?after=${after}`),
  /** of 是哪些網域和專案，跟 watching 的 key 一樣。 */
  watchCaptures: (of: string[], on: boolean) => post('/api/captures/watch', { of, on }),
  clearCaptures: (of: string[]) => post('/api/captures/clear', { of }),
  /** 沒有 change 就照原樣。回傳新的一筆的編號。 */
  replay: async (id: string, change?: Replayed) => (await json<{ uuid: string }>('POST', `/api/captures/${id}/replay`, { change })).uuid,
  cacheUsage: (site: string) => json<{ entries: number; bytes: number }>('GET', `/api/sites/${site}/cache`),
  clearCache: (site: string) => json<unknown>('DELETE', `/api/sites/${site}/cache`),
  folders: () => json<string[]>('GET', '/api/folders'),
  /** add 是只加進沒有的網域，不然整份換掉。 */
  importConfig: (config: Config, add: boolean) => json<Imported>('POST', `/api/import${add ? '?add' : ''}`, config),
  /** 看 nginx 或 Caddy 的設定檔裡有哪些網域，還不會加進來。 */
  readForeign: (name: string, text: string) => json<ForeignPlan>('POST', '/api/import/read', { name, text }),
  detectHost: () => post('/api/host/detect'),
  checkUpdate: () => post('/api/update/check'),
  applyUpdate: (version: string) => post('/api/update/apply', { version }),
  skipUpdate: (version: string) => post('/api/update/skip', { version }),
  clearNotice: () => json<unknown>('DELETE', '/api/notice'),
  /** DevDomain 自己的新版。 */
  checkRelease: () => post('/api/release/check'),
  skipRelease: (version: string) => post('/api/release/skip', { version }),
  savePreferences: (part: object) => json<Preferences>('PATCH', '/api/preferences', part),
  /** 開始分享給手機看，停止和看網址在 host。of 的第一個是打開連結會看到的。 */
  share: (what: { of: string[]; for: string; address: string }) => json<ShareLink>('POST', '/api/share', what),
  /** 存一張自己的憑證。憑證和私鑰放在同一段文字。 */
  addCert: (cert: string) => json<OwnCert>('POST', '/api/certs', { cert, key: '' }),
  /** 簽一張給別的程式用的，拿到的是 zip。 */
  issueCert: async (names: string[], lifetime: string) => (await send('POST', '/api/certs/issue', { names, lifetime })).blob(),
  forwards: {
    add: (f: Forward) => json<Forward>('POST', '/api/forwards', f),
    save: (f: Forward) => json<Forward>('PUT', `/api/forwards/${f.id}`, f),
    remove: (id: string) => json<unknown>('DELETE', `/api/forwards/${id}`),
    detail: (id: string) => json<ForwardDetail>('GET', `/api/forwards/${id}`),
    /** check 是馬上再試一次。 */
    act: (id: string, action: 'start' | 'pause' | 'check') => post(`/api/forwards/${id}/${action}`),
  },
  mail: {
    switch: (on: boolean) => post(`/api/mail/${on ? 'start' : 'stop'}`),
    list: (q: string, limit: number) => json<MailList>('GET', `/api/mail?${new URLSearchParams({ q, limit: `${limit}` })}`),
    get: (id: number) => json<MailDetail>('GET', `/api/mail/${id}`),
    /** 可能很大，邊收邊讀。 */
    raw: async (id: number) => (await send('GET', `/api/mail/${id}/raw`)).body!,
    read: (id: number) => post(`/api/mail/${id}/read`),
    remove: (id: number) => json<unknown>('DELETE', `/api/mail/${id}`),
    clear: () => json<unknown>('DELETE', '/api/mail'),
  },
  /** 自動偵測的專案，會轉達給 devdomain-host。 */
  host: {
    use: (project: string, copy: string) => post('/api/host/use', { project, copy }),
    /** 看一個資料夾是哪個專案、怎麼啟動。只看，不會改。 */
    inspect: (folder: string) => json<Proposal>('POST', '/api/host/inspect', { folder }),
    /** 跳出選資料夾的視窗，取消是空白。 */
    pick: async () => (await json<{ folder: string }>('POST', '/api/host/pick', {})).folder,
    /** 把資料夾加進清單。port 是平常開在哪裡，0 是照專案裡寫的。 */
    add: (what: { folder: string; command: string; env?: string; name?: string; port: number }) => json<Added>('POST', '/api/host/project', what),
    save: (project: Project) => json<unknown>('PUT', '/api/host/project', project),
    /** 沒寫 servers 就是整個專案。 */
    forget: (id: string, servers: string[] = []) => json<unknown>('DELETE', `/api/host/project/${id}?${new URLSearchParams(servers.map((s) => ['server', s]))}`),
    /** 沒寫 servers 就是這一份缺的全部。use 是開好之後切換過去。 */
    start: (what: { project: string; copy: string; servers?: string[]; use?: boolean; install?: boolean; together?: boolean }) => json<{ started: string[]; skipped: ErrorBody[] }>('POST', '/api/host/start', what),
    restart: (what: { project: string; copy: string; servers?: string[] }) => post('/api/host/restart', what),
    /** ours 是只停從 DevDomain 啟動的，all 是每個專案都停。 */
    stop: (what: { pid: number } | { project: string; copy: string; servers?: string[]; ours?: boolean } | { all: true }) => post('/api/host/stop', what),
    /** 等待中的不等前面的，直接啟動。 */
    proceed: (what: { project: string; copy: string; servers: string[] }) => post('/api/host/proceed', what),
    saveGroup: (group: SavedGroup) => json<{ id: string }>('POST', '/api/host/group', group),
    dropGroup: (id: string) => json<unknown>('DELETE', `/api/host/group/${id}`),
    startGroup: (id: string) => json<{ skipped: ErrorBody[] }>('POST', `/api/host/group/${id}/start`, {}),
    /** kept 是別的群組還在用，所以留著的專案。 */
    stopGroup: (id: string) => json<{ kept: { project: string; group: string }[] }>('POST', `/api/host/group/${id}/stop`, {}),
    /** 主資料夾裡 git 沒有收的檔案，資料夾後面有 /。 */
    ignored: (project: string) => json<{ files: string[] }>('GET', `/api/host/ignored?${new URLSearchParams({ project })}`),
    /** 全部的 container，停掉的也算。engines 是問得到的 docker、podman，asleep 是關著的 WSL。 */
    containers: () => json<Containers>('GET', '/api/host/containers'),
    /** 打開一個 WSL，才看得到裡面有哪些。 */
    wake: (distro: string) => json<Containers>('GET', `/api/host/containers?${new URLSearchParams({ wake: distro })}`),
    container: (action: 'start' | 'stop' | 'restart', { engine, name, file, project, service }: Need) => post(`/api/host/container/${action}`, { engine, name, file, project, service }),
    /** 正在執行的用了多少 CPU 和記憶體。 */
    usages: async () => (await json<{ usages: Usage[] }>('GET', '/api/host/containers/usage')).usages,
    /** 改 container 的說明，空白是拿掉。 */
    saveNote: ({ engine, name, file, project, service }: Need, note: string) => json<unknown>('PUT', '/api/host/container/note', { engine, name, file, project, service, note }),
    /** 只看填的對不對，不會存。 */
    check: (what: 'project' | 'group' | 'add' | 'settings' | 'stack', body: unknown) => post(`/api/host/check/${what}`, body),
    containerLog: (engine: string, name: string) => json<{ text: string }>('GET', `/api/host/container/log?${new URLSearchParams({ engine, name })}`),
    /** 資料夾裡的 compose 檔和 Dockerfile。 */
    stackFiles: (folder: string) => json<{ files: StackFile[] }>('GET', `/api/host/stacks/look?${new URLSearchParams({ folder })}`),
    readStack: (what: { engine: string; file: string; folder: string }) => json<StackRead>('GET', `/api/host/stacks/read?${new URLSearchParams(what)}`),
    stack: (id: string) => json<Stack>('GET', `/api/host/stack/${id}`),
    stackImages: (id: string) => json<{ images: StackImage[] }>('GET', `/api/host/stack/${id}/images`),
    stackLog: (id: string) => json<{ text: string }>('GET', `/api/host/stack/${id}/log`),
    saveStack: (stack: Stack) => json<{ id: string; need: Need }>('POST', '/api/host/stack', stack),
    actStack: (id: string, action: 'create' | 'apply' | 'build' | 'pull' | 'cancel' | 'dismiss' | 'folder') => post(`/api/host/stack/${id}/${action}`, {}),
    dropStack: (id: string) => json<unknown>('DELETE', `/api/host/stack/${id}`),
    /** 刪除之前先看有哪些 volume。 */
    volumes: ({ engine, name, file, project }: Pick<Need, 'engine' | 'name' | 'file' | 'project'>) => json<{ volumes: CrateVolume[] }>('GET', `/api/host/container/volumes?${new URLSearchParams({ engine, name, file, project })}`),
    removeContainer: ({ engine, name, file, project }: Need, volumes: string[]) => post('/api/host/container/remove', { engine, name, file, project, volumes }),
    /** 在電腦上開一個終端機，進到 container 裡面。 */
    containerTerminal: ({ engine, name }: Need) => post('/api/host/container/terminal', { engine, name }),
    /** 打開 compose 檔在的資料夾。 */
    containerFolder: ({ engine, name, file, project }: Need) => post('/api/host/container/folder', { engine, name, file, project }),
    /** 專案資料夾裡的 compose 檔。 */
    clearFailure: (job: string) => json<unknown>('DELETE', `/api/host/failure/${job}`),
    /** 某個時間點在跑的是哪一次，沒有是空白。 */
    logAt: (project: string, at: string) => json<{ server: string; run: string }>('GET', `/api/host/log/at?${new URLSearchParams({ project, at })}`),
    log: ({ after, ...what }: { project: string; server: string; copy: string; run: string; after: number }) => json<ServerLogPart>('GET', `/api/host/log?${new URLSearchParams({ ...what, after: `${after}` })}`),
    /** 手機可能連得到的位址。 */
    sharing: () => json<{ addresses: ShareAddress[] }>('GET', '/api/host/share'),
    share: (id: string) => json<ShareLink>('GET', `/api/host/share/${id}`),
    unshare: (id: string) => json<unknown>('DELETE', `/api/host/share/${id}`),
    /** 用檔案總管打開專案的資料夾。 */
    open: (project: string, copy: string) => post('/api/host/open', { project, copy }),
    assign: (pid: number, project: string, server: string) => post('/api/host/assign', { pid, project, server }),
    /** 更新 DevDomain 自己。 */
    update: (version: string) => post('/api/host/update', { version }),
    clearUpdate: () => json<unknown>('DELETE', '/api/host/update'),
    saveSettings: (settings: HostSettings) => json<unknown>('PUT', '/api/host/settings', settings),
  },
}
