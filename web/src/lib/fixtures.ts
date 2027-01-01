import type { EdgeView, Forward } from './edge'
import type { Action, AppState, Container, Crate, Options, Project, ProjectCopy, ProjectGroup, ProjectServer, ReleaseStatus, Rule, RunningServer, Settings, Site, StackState, Supply, UpgradeState } from './types'

// 測試用的假資料。網域用 shop 這種短的名稱，後面的 .localhost 會自己補上。

export const action = (over: Partial<Action> = {}): Action => ({
  type: 'proxy', targets: ['localhost:5173'], shares: {}, scheme: 'http', project: '', server: '', folder: '', spa: false, browse: false, phpRoot: '',
  redirectTo: '', redirectCode: 302, keepPath: true, body: '', status: 200, contentType: '', ...over,
})

export const options: Options = {
  https: 'redirect', minTLS: '', hostHeader: 'auto', hostHeaderValue: '', verifyTarget: 'auto', balance: 'random', balanceKey: '', dialTimeout: '', responseTimeout: '', streamCloseDelay: '',
  waitFor: '', retryAfter: '2s', maxFails: 1, failStatus: '', healthPath: '', healthEvery: '10s', healthTimeout: '5s', healthStatus: '2xx',
  compress: false, cors: false, corsOrigins: [], maxBody: '', requestHeaders: [], responseHeaders: [], username: '', passwordHash: '', authURL: '', authHeaders: [], authSkip: [], authSignIn: '', cert: '', accessLog: true, custom: '',
  mocks: [], network: false, networkDelay: '', networkJitter: '', networkDownload: '', networkUpload: '', networkFail: 0, networkFailStatus: 0, networkPaths: [],
  limit: false, limitCount: 60, limitPer: '1m', limitBy: 'ip', limitHeader: '', limitPaths: [], cache: false, cacheFor: '5m', cacheObey: true, cacheLogin: false, cachePaths: [],
  mirror: false, mirrorTarget: '', mirrorTimeout: '30s', mirrorPaths: [], replace: [], errorPages: [],
}

export const rule = (path: string, over: Partial<Rule> = {}): Rule => ({ ...action(), path, exact: false, when: [], stripPrefix: false, rewrite: '', ...over })

export const settings: Settings = {
  protocols: ['h1', 'h2', 'h3'], readHeaderTimeout: '', readBodyTimeout: '', writeTimeout: '', idleTimeout: '', maxHeaderSize: '', gracePeriod: '', caName: '', certLifetime: '', intermediateLifetime: '',
  logLevel: 'INFO', logMaxSize: '5MB', logKeep: 3, historyKeep: 50, updateCheckHours: 24, autoDownload: true, statsDays: 30, statsPaths: 100, eventMaxSize: '1MB', eventKeep: 3, alertTo: '', alertUrl: '', alertOn: ['crash', 'fail', 'caddy', 'disk'], diskWarn: '5GB', alertGroup: '5m', alertTries: 5, benchClients: 50, benchTime: '1m', benchTimeout: '10s', benchKeep: 10, hostAddress: '', globalOptions: '', extraCaddyfile: '',
  forwardRecent: 50, issuedLifetime: '30d', mailOn: false, mailPort: 1025, mailKeep: 200, mailMaxSize: '25MB', mailTLS: false, mailNotify: false,
  shareFor: '1h', shareAddress: '', loginFor: '7d', downloadLifetime: '365d', certWarn: '14d', inspectFor: '1h', inspectBody: '512KB', inspectFile: '1GB', inspectDisk: '10GB', inspectHold: '7d', inspectSync: '1s', inspectWait: '2s', cacheSize: '100MB', mockSize: '256KB', holdSize: '10MB',
}

export const forward = (over: Partial<Forward> = {}): Forward => ({
  id: 'f', rev: 1, name: '', protocol: 'tcp', port: 5433, targets: ['db.internal:5432'], shares: {}, paused: false,
  options: { balance: 'first', retryAfter: '10s', dialTimeout: '5s', idleTimeout: '', maxConns: 1000, delay: '', allow: [], proxyProtocol: 'off', tls: 'off', certDomain: '', targetTLS: 'off', verifyTarget: 'auto', ssh: '' }, ...over,
})

export const edge: EdgeView = { by: 'host', online: true, services: {}, state: { revision: '', forwards: {}, mail: { state: 'paused', why: '', unread: 0, total: 0 } } }

export const release: ReleaseStatus = { current: '0.17.0', latest: '0.17.0', newer: false, skipped: false, notes: [], notesUrl: 'https://x.test', checkedAt: '2026-12-30T00:00:00Z', checkError: '' }
export const upgrade: UpgradeState = { to: '', step: '', done: 0, total: 0, why: '', ready: '', cannot: '' }

export const site = (name: string, over: Partial<Site> = {}, opt: Partial<Options> = {}): Site => ({
  ...action(), id: `s-${name}`, rev: 1, name: '', domains: [`${name}.localhost`], paused: false, rules: [], options: { ...options, ...opt }, ...over,
})

export const web: ProjectServer = { path: 'web', label: '', front: true, port: 3000, sure: true, command: '', env: '', skip: false, remote: '', away: false, anyCert: false }
export const api: ProjectServer = { ...web, path: 'api', label: 'api', front: false, port: 5000 }

export const copy = (key: string, ports: Record<string, number[]>): ProjectCopy => ({
  key, title: key, branch: '', domain: '', servers: Object.entries(ports).map(([path, list]) => ({ path, ports: list, state: 'running', ours: false, open: false, line: '', waiting: false, stuck: false, group: '', for: '' })),
})

/** 從 DevDomain 啟動的。 */
export const started = (c: ProjectCopy, path: string, state: 'running' | 'starting' | 'stopping' = 'running'): ProjectCopy => ({
  ...c, servers: [...c.servers.filter((s) => s.path !== path), { path, ports: state === 'starting' ? [] : [3000], state, ours: true, open: false, line: '', waiting: false, stuck: false, group: '', for: '' }],
})

/** 還沒執行，在等前一步。 */
export const waiting = (c: ProjectCopy, path: string, over: Partial<RunningServer> = {}): ProjectCopy => {
  const next = started(c, path, 'starting')
  return { ...next, servers: next.servers.map((s) => (s.path === path ? { ...s, waiting: true, group: 'g', ...over } : s)) }
}

/** 群組裡的 container。 */
export const supply = (name: string, state: Supply['state'], step: number, over: Partial<Supply> = {}): Supply => ({ engine: 'docker', name, file: '', project: '', service: '', title: name, note: '', image: 'postgres:18', count: 1, ports: [], state, step, waiting: false, for: '', stuck: false, wrong: '', job: '', ...over })

/** docker 或 podman 裡的一個 container，停掉的也算。 */
export const crate = (name: string, over: Partial<Crate> = {}): Crate => ({ engine: 'docker', name, image: 'nginx', state: 'running', finished: false, ports: [], web: 0, own: false, up: 0, file: '', project: '', service: '', ...over })

/** 從檔案建立的 container。 */
export const stack = (name: string, over: Partial<StackState> = {}): StackState => ({ id: `t-${name}`, name, engine: 'docker', file: `/host/stacks/${name}.yaml`, source: `/work/${name}/Dockerfile`, dockerfile: true, builds: true, doing: '', line: '', pulls: [], wrong: '', unloaded: false, changed: false, gone: false, ...over })

/** steps 是專案 → 伺服器 → 第幾步。 */
export const projectGroup = (name: string, steps: Record<string, Record<string, number>>, over: Partial<ProjectGroup> = {}): ProjectGroup => ({
  id: 'g', name, note: '', members: Object.entries(steps).map(([id, list]) => ({ project: id, steps: list })), containers: [], open: false, ...over,
})

export const project = (over: Partial<Project> = {}): Project => ({
  id: 'x', folder: '', name: 'shop', note: '', title: '', redirect: false, off: false, group: '', install: false, files: '', wake: false, idle: '', console: false, badge: false, servers: [web, api], now: 'main', picked: false, copies: [], conflicts: [], failures: [],
  folders: [{ key: 'main', title: '主資料夾', branch: 'develop' }, { key: 'fix-cart', title: 'fix-cart', branch: 'fix/cart' }],
  guesses: { web: 'npm run dev', api: 'dotnet run' }, missing: [], gone: false, ...over,
})

export const container = (name: string, over: Partial<Container> = {}): Container => ({ name, image: 'nginx', engine: 'docker', domain: `${name}.localhost`, port: 8080, inside: 80, tls: false, running: true, note: '', ...over })

/** 畫面狀態只填有用到的部分。 */
export const app = (sites: Site[], projects: Project[] = [], over: object = {}): AppState =>
  ({ app: { version: '0.17.0', httpPort: 80, httpsPort: 443, uiPort: 8900 }, release, config: { schema: 1, paused: false, settings, sites, forwards: [] }, reach: {}, targets: {}, host: { enabled: true, online: true, state: { version: '0.17.0', update: upgrade, settings: { searchFrom: 8 }, projects, groups: [], unknown: [], containers: [], notes: [] } }, edge, login: { on: false, token: false }, certs: {}, watching: {}, disk: { name: '', free: 9e11, total: 1e12 }, ...over }) as unknown as AppState
