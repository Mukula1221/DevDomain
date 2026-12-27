import type { AppState, Config, ErrorBody, HistoryEntry, HostSettings, LogEntry, MessageEntry, Preferences, Project, ServerLogPart, Settings, Site } from './types'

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
    super('連不到 DevDomain，container 可能停了')
  }
}

async function send(method: string, path: string, body?: unknown): Promise<Response> {
  let res: Response
  try {
    res = await fetch(path, {
      method,
      headers: body === undefined ? undefined : { 'Content-Type': 'application/json' },
      body: body === undefined ? undefined : JSON.stringify(body),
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
    parsed = { code: 'failed', message: `伺服器回應 ${res.status}` }
  }
  throw new ApiError(res.status, parsed)
}

const json = async <T>(method: string, path: string, body?: unknown): Promise<T> => (await send(method, path, body)).json()
const post = (path: string, body: unknown = {}) => json<unknown>('POST', path, body)

export interface SiteBody {
  site: Site
  password?: string
  position?: number
}

export interface LogPage<T> {
  entries: T[]
  next: string
}

const after = (cursor: string, limit: number) => `after=${encodeURIComponent(cursor)}&limit=${limit}`

export const api = {
  state: () => json<AppState>('GET', '/api/state'),
  service: (action: 'start' | 'pause' | 'restart') => post(`/api/service/${action}`),
  createSite: (body: SiteBody) => json<Site>('POST', '/api/sites', body),
  updateSite: (body: SiteBody) => json<Site>('PUT', `/api/sites/${body.site.id}`, body),
  deleteSite: (id: string) => json<unknown>('DELETE', `/api/sites/${id}`),
  siteAction: (id: string, action: 'start' | 'pause') => post(`/api/sites/${id}/${action}`),
  preview: async (body: SiteBody) => (await json<{ caddyfile: string }>('POST', '/api/preview', body)).caddyfile,
  saveSettings: (settings: Settings) => json<unknown>('PUT', '/api/settings', settings),
  reset: (all: boolean) => post('/api/reset', { all }),
  caddyfile: async () => (await send('GET', '/api/caddyfile')).text(),
  history: () => json<HistoryEntry[]>('GET', '/api/history'),
  restore: (id: string) => post(`/api/history/${id}/restore`),
  logs: (cursor: string, limit = 500) => json<LogPage<LogEntry>>('GET', `/api/logs?${after(cursor, limit)}`),
  messages: (cursor: string, limit = 500) => json<LogPage<MessageEntry>>('GET', `/api/messages?${after(cursor, limit)}`),
  clearLogs: () => json<unknown>('DELETE', '/api/logs'),
  folders: () => json<string[]>('GET', '/api/folders'),
  /** waiting 是少了密碼或 token、先暫停的網域。 */
  importConfig: (config: Config) => json<{ waiting: string[] }>('POST', '/api/import', config),
  detectHost: () => post('/api/host/detect'),
  checkUpdate: () => post('/api/update/check'),
  applyUpdate: (version: string) => post('/api/update/apply', { version }),
  skipUpdate: (version: string) => post('/api/update/skip', { version }),
  clearNotice: () => json<unknown>('DELETE', '/api/notice'),
  savePreferences: (part: object) => json<Preferences>('PATCH', '/api/preferences', part),
  /** 自動接上的專案，會轉達給 devdomain-host。 */
  host: {
    use: (project: string, copy: string) => post('/api/host/use', { project, copy }),
    save: (project: Project) => json<unknown>('PUT', '/api/host/project', project),
    forget: (id: string) => json<unknown>('DELETE', `/api/host/project/${id}`),
    /** 沒寫 servers 就是這一份缺的全部。use 是開好之後切換過去。 */
    start: (what: { project: string; copy: string; servers?: string[]; use?: boolean; together?: boolean }) => json<{ skipped: string[] }>('POST', '/api/host/start', what),
    restart: (what: { project: string; copy: string }) => post('/api/host/restart', what),
    /** ours 是只停從 DevDomain 啟動的。 */
    stop: (what: { pid: number } | { project: string; copy: string; ours?: boolean }) => post('/api/host/stop', what),
    clearFailure: (job: string) => json<unknown>('DELETE', `/api/host/failure/${job}`),
    log: ({ after, ...what }: { project: string; server: string; copy: string; run: string; after: number }) => json<ServerLogPart>('GET', `/api/host/log?${new URLSearchParams({ ...what, after: `${after}` })}`),
    assign: (pid: number, project: string, server: string) => post('/api/host/assign', { pid, project, server }),
    saveSettings: (settings: HostSettings) => json<unknown>('PUT', '/api/host/settings', settings),
  },
}
