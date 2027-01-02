import type { EdgeView, Forward, MailSettings } from './edge'

export type ActionType = 'proxy' | 'project' | 'files' | 'php' | 'redirect' | 'respond'

/** 一個目標分到多少。off 是停用，留在清單上但是不送請求過去。 */
export interface Share {
  weight: number
  off: boolean
}

/** 一組目標和怎麼分。網域和 port 轉送都有。 */
export interface Pool {
  targets: string[]
  /** 目標 → 怎麼分，沒有寫的照平常的。 */
  shares: Record<string, Share>
}

export interface Action extends Pool {
  type: ActionType
  scheme: string
  /** 自動偵測的專案：編號，和裡面哪一個 server 的 path。 */
  project: string
  server: string
  folder: string
  spa: boolean
  browse: boolean
  /** PHP-FPM 那邊看到的同一個資料夾。空白是跟 folder 一樣。 */
  phpRoot: string
  redirectTo: string
  redirectCode: number
  keepPath: boolean
  body: string
  status: number
  contentType: string
}

/** 路徑規則的一個條件。方法沒有名稱。 */
export interface Condition {
  kind: 'method' | 'header' | 'query' | 'cookie'
  name: string
  op: 'is' | 'not' | 'has' | 'match' | 'exists' | 'missing'
  value: string
}

export interface Rule extends Action {
  path: string
  /** 只有這個路徑，下面的不算。 */
  exact: boolean
  when: Condition[]
  stripPrefix: boolean
  /** 把這段路徑換成別的再送出，空白是不換。 */
  rewrite: string
}

export interface HeaderRule {
  op: 'set' | 'add' | 'remove'
  name: string
  value: string
}

export interface HeaderPair {
  name: string
  value: string
}

/** 一個假回應。 */
export interface ErrorPage {
  off: boolean
  /** 404 或 5xx，好幾個用空白隔開。 */
  status: string
  /** 用網站裡的這一頁。空白是用 body。 */
  path: string
  body: string
}

export interface Mock {
  off: boolean
  /** 空白是全部的方法。 */
  method: string
  /** * 代表任何內容，寫了 ? 才會連後面的參數一起比。 */
  path: string
  status: number
  headers: HeaderPair[]
  body: string
  /** 內容不是文字，用 base64 寫。 */
  base64: boolean
  delay: string
}

export interface Replace {
  off: boolean
  from: string
  to: string
  regex: boolean
}

export interface Options {
  https: 'redirect' | 'both' | 'off'
  minTLS: string
  hostHeader: 'auto' | 'keep' | 'target' | 'custom'
  hostHeaderValue: string
  verifyTarget: 'auto' | 'on' | 'off'
  balance: string
  /** 照哪個標頭、網址參數或 cookie 固定。 */
  balanceKey: string
  dialTimeout: string
  responseTimeout: string
  streamCloseDelay: string
  waitFor: string
  retryAfter: string
  maxFails: number
  failStatus: string
  healthPath: string
  healthEvery: string
  healthTimeout: string
  healthStatus: string
  compress: boolean
  cors: boolean
  corsOrigins: string[]
  maxBody: string
  requestHeaders: HeaderRule[]
  responseHeaders: HeaderRule[]
  username: string
  passwordHash: string
  /** 打開之前先問的登入服務，空白是不問。 */
  authURL: string
  authHeaders: string[]
  authSkip: string[]
  /** 沒登入時轉去哪裡，空白是照登入服務的回答。 */
  authSignIn: string
  /** 自己的憑證的編號，空白是用 DevDomain 簽的。 */
  cert: string
  accessLog: boolean
  custom: string
  mocks: Mock[]
  network: boolean
  networkDelay: string
  networkJitter: string
  networkDownload: string
  networkUpload: string
  /** 百分比。 */
  networkFail: number
  /** 0 是直接斷線。 */
  networkFailStatus: number
  networkPaths: string[]
  limit: boolean
  limitCount: number
  limitPer: string
  limitBy: 'ip' | 'header' | 'all'
  limitHeader: string
  limitPaths: string[]
  cache: boolean
  cacheFor: string
  cacheObey: boolean
  cacheLogin: boolean
  cachePaths: string[]
  mirror: boolean
  mirrorTarget: string
  mirrorTimeout: string
  mirrorPaths: string[]
  replace: Replace[]
  errorPages: ErrorPage[]
}

export interface Site extends Action {
  id: string
  rev: number
  name: string
  domains: string[]
  paused: boolean
  rules: Rule[]
  options: Options
}

export interface Settings extends MailSettings {
  protocols: string[]
  readHeaderTimeout: string
  readBodyTimeout: string
  writeTimeout: string
  idleTimeout: string
  maxHeaderSize: string
  gracePeriod: string
  caName: string
  certLifetime: string
  intermediateLifetime: string
  logLevel: string
  logMaxSize: string
  logKeep: number
  historyKeep: number
  updateCheckHours: number
  /** DevDomain 有新版時先下載好。 */
  autoDownload: boolean
  statsDays: number
  statsPaths: number
  eventMaxSize: string
  eventKeep: number
  /** 出事時通知到哪裡，空白是不通知。 */
  alertTo: '' | 'slack' | 'teams' | 'discord' | 'json'
  /** 存著的網址等於密碼，後端只給一個 <set:…> 的記號，存回去就是不改。 */
  alertUrl: string
  alertOn: string[]
  alertGroup: string
  alertTries: number
  benchClients: number
  /** 空白是不限時間。 */
  benchTime: string
  benchTimeout: string
  benchKeep: number
  hostAddress: string
  globalOptions: string
  extraCaddyfile: string
  forwardRecent: number
  issuedLifetime: string
  shareFor: string
  shareAddress: string
  loginFor: string
  downloadLifetime: string
  certWarn: string
  inspectFor: string
  inspectBody: string
  /** 單一檔案最大多少，滿了換下一個。 */
  inspectFile: string
  /** 空白是不限。 */
  inspectDisk: string
  /** 空白是不刪除。 */
  inspectHold: string
  inspectSync: string
  inspectWait: string
  /** 磁碟剩不到多少時提醒，0 是不提醒。 */
  diskWarn: string
  cacheSize: string
  mockSize: string
  holdSize: string
}

export interface Config {
  schema: number
  paused: boolean
  settings: Settings
  sites: Site[]
  forwards: Forward[]
}

/** hidden 是有開，但是開在 container 連不到的位址。gone 是資料夾不見了。 */
export type Reach = 'ok' | 'refused' | 'timeout' | 'unresolved' | 'hidden' | 'gone'

export interface TargetState {
  /** 正在處理幾個請求。 */
  active: number
  fails: number
  /** 壞掉了，先不送請求過去。 */
  skipped: boolean
}

export interface CaddyStatus {
  current: string
  previous: string
  latest: string
  newer: boolean
  skipped: boolean
  checkedAt: string
  checkError: string
  notesUrl: string
}

/** DevDomain 自己的版本。 */
export interface ReleaseStatus {
  current: string
  latest: string
  newer: boolean
  skipped: boolean
  /** 目前這一版之後改了什麼，新的在前面。 */
  notes: { version: string; date: string; text: string }[]
  notesUrl: string
  checkedAt: string
  checkError: string
}

/** 背景程式更新 DevDomain 做到哪裡。 */
export interface UpgradeState {
  to: string
  step: '' | 'downloading' | 'pulling' | 'switching' | 'done' | 'failed'
  done: number
  total: number
  why: string
  /** 已經下載好、還沒換上的版本。 */
  ready: string
  /** 不能自己更新的原因，空白是可以。 */
  cannot: '' | 'source' | 'locked'
}

export interface UpdateState {
  version: string
  step: 'downloading' | 'switching' | 'done' | 'failed'
  done: number
  total: number
  error: string
}

export interface CertInfo {
  name: string
  sha1: string
  sha256: string
  notAfter: string
}

export interface ProjectServer {
  path: string
  /** 網域前面那一段，空白代表直接用專案的網域。 */
  label: string
  front: boolean
  /** 平常的 port。 */
  port: number
  sure: boolean
  /** 啟動指令，空白代表自動判斷。 */
  command: string
  /** 啟動時另外加的環境變數，一行一個。 */
  env: string
  /** 啟動專案時不要一起啟動。 */
  skip: boolean
  /** 別台主機的網址。away 是現在有沒有改用它。 */
  remote: string
  away: boolean
  anyCert: boolean
}

/** 正在跑的一份：主資料夾或某個 worktree。 */
export interface ProjectCopy {
  key: string
  title: string
  branch: string
  domain: string
  servers: RunningServer[]
}

export interface RunningServer {
  path: string
  ports: number[]
  state: 'running' | 'starting' | 'stopping'
  /** 從 DevDomain 啟動的，看得到 log。 */
  ours: boolean
  /** 開在所有位址，同一個網路的人也連得到。 */
  open: boolean
  /** 啟動途中印出來的最新一行。 */
  line: string
  /** 還沒執行，在準備或等前一步。 */
  waiting: boolean
  /** 在等的有啟動失敗的，要使用者處理。 */
  stuck: boolean
  /** 從哪個群組啟動的，用 id 記。 */
  group: string
  /** 在等誰，已經照語言寫好。空白是在準備。stuck 時只有失敗的。 */
  for: string
}

/** 從 DevDomain 啟動，但是自己結束的 server。 */
export interface Failure {
  job: string
  copy: string
  title: string
  path: string
  /** 曾經打得開，後來才結束。 */
  ran: boolean
  code: number
  lines: string[]
  log: boolean
  /** 可以直接幫忙的：install 是安裝套件，command 是去填啟動指令。 */
  fix: 'install' | 'command' | ''
}

export interface Project {
  id: string
  folder: string
  name: string
  /** 使用者寫的說明。 */
  note: string
  title: string
  redirect: boolean
  off: boolean
  /** 啟動時要一起啟動的群組，用 id 記。空白是只啟動自己。 */
  group: string
  /** 啟動前缺少套件就先安裝。 */
  install: boolean
  /** 要複製到新分支的檔案，一行一個，寫法跟 .gitignore 一樣。 */
  files: string
  /** 打開網址時自動啟動。 */
  wake: boolean
  /** 多久沒有人用就停掉，例如 30m。空白是不停。 */
  idle: string
  /** 把瀏覽器的錯誤寫進 log。 */
  console: boolean
  /** 網頁角落標示分支。 */
  badge: boolean
  servers: ProjectServer[]
  /** 目前使用哪一份，主資料夾是 main。 */
  now: string
  picked: boolean
  copies: ProjectCopy[]
  conflicts: { port: number; by: string; pid: number }[]
  failures: Failure[]
  /** 可以啟動的每一份，不管有沒有在跑。 */
  folders: { key: string; title: string; branch: string }[]
  /** 自動判斷的啟動指令，用 server 的 path 找。 */
  guesses: Record<string, string>
  /** 按「啟動」會開起來的 server，用 path 對應。 */
  missing: string[]
  /** 專案的資料夾不見了，可能刪掉、移走，或外接硬碟沒有插。 */
  gone: boolean
  /** 只看其中幾個 server 時是哪幾個，後端沒有這個欄位。 */
  only?: string[]
  /** 縮小之前的全部 server。取名稱時要跟其他的比，才知道會不會重複。 */
  all?: ProjectServer[]
}

/** 一個 container，或整個 compose 檔（name 是空白）。 */
export interface Need {
  /** docker 或 podman，在 WSL 裡的是 docker@Ubuntu。 */
  engine: string
  name: string
  /** compose 檔的完整位置，不是用 compose 開的是空白。 */
  file: string
  project: string
  service: string
}

/** missing 是還沒建立或已經刪掉，空白是還不知道。 */
export type CrateStatus = 'running' | 'starting' | 'unhealthy' | 'stopped' | 'missing' | ''

export interface NeedState extends Need {
  title: string
  image: string
  state: CrateStatus
  /** 整個 compose 檔時有幾個。 */
  count: number
  ports: number[]
  /** 使用者寫的說明。 */
  note: string
}

/** 群組裡的一個 container，或整個 compose 專案。 */
export interface Supply extends NeedState {
  step: number
  /** 正在啟動，或在等別人。 */
  waiting: boolean
  /** 在等誰，空白是正在啟動。 */
  for: string
  /** 在等的有啟動失敗的。 */
  stuck: boolean
  /** 啟動失敗的原因。 */
  wrong: string
  /** 失敗的編號，關掉說明用。 */
  job: string
}

export interface Containers {
  containers: Crate[]
  engines: string[]
  asleep: string[]
  stacks: StackState[]
  /** 要用到、但是現在問不到的。 */
  lost: LostEngine[]
}

/** 一個正在執行的 container 用了多少。 */
export interface Usage {
  engine: string
  name: string
  /** 百分比，用到兩個核心是 200。 */
  cpu: number
  memory: number
  /** 最多能用多少記憶體，沒有設定的話是整台電腦的。 */
  limit: number
}

export interface LostEngine {
  engine: string
  /** 沒有回應，清單上還留著上次看到的。 */
  silent: boolean
  why: string
}

/** 啟動時要用的一個 image。 */
export interface StackImage {
  /** 空白是從 Dockerfile 建置。 */
  name: string
  services: string[]
  /** 沒有指定版本，每次下載都可能換成新的大版本。 */
  loose: boolean
  /** 資料庫這類。 */
  data: boolean
}

/** 從 compose 檔或 Dockerfile 建立的，使用者填的內容。 */
export interface Stack {
  id: string
  name: string
  engine: string
  /** 選的那個檔案。 */
  file: string
  dockerfile: boolean
  /** compose 檔裡的變數，或 Dockerfile 的建置參數。 */
  values: Record<string, string>
  /** 要啟動的服務，空的是平常會啟動的全部。 */
  services: string[]
  /** 下面的只有 Dockerfile 才有。 */
  context: string
  target: string
  ports: string
  env: string
  envFile: boolean
  keep: string
}

/** 做了多少、一共多少。total 是 0 代表不知道。 */
export interface Progress {
  done: number
  total: number
}

/** 一個 image 下載到哪裡。total 是 0 代表還不知道多大，part 是進度條畫到哪裡。 */
export interface Pull {
  name: string
  done: number
  total: number
  part: number
  ended: boolean
}

/** 從檔案建立的現在怎樣。 */
export interface StackState {
  id: string
  name: string
  engine: string
  /** compose 讀的檔案，跟 container 標籤上的一樣。 */
  file: string
  /** 使用者選的檔案。 */
  source: string
  dockerfile: boolean
  /** 可以重新建置。 */
  builds: boolean
  /** 正在做什麼，空白是沒有。 */
  /** renew 是新版下載或建置好了，正在換上去，這時不能取消。 */
  doing: '' | 'create' | 'apply' | 'build' | 'pull' | 'renew'
  line: string
  /** 每個 image 下載到哪裡，沒有在下載是空的。 */
  pulls: Pull[]
  /** 上次失敗的原因。 */
  wrong: string
  /** 是下載 image 失敗，原本的 container 沒有動到。 */
  unloaded: boolean
  /** 檔案改過，還沒套用。 */
  changed: boolean
  /** 找不到檔案。 */
  gone: boolean
}

/** 資料夾裡找到的檔案。 */
export interface StackFile {
  path: string
  /** 相對於選的資料夾。 */
  name: string
  dockerfile: boolean
}

/** 檔案裡留給人填的一格。 */
export interface StackArg {
  name: string
  default: string
  required: boolean
  /** .env 或電腦的環境變數已經有值。 */
  set: boolean
}

/** 檔案裡寫了什麼。 */
export interface StackRead {
  name: string
  services?: { name: string; image: string; builds: boolean; profiles: string[] }[]
  variables?: StackArg[]
  dockerfile?: { ports: number[]; keep: string[]; stages: string[]; args: StackArg[] }
  /** 旁邊有 .env。 */
  envFile?: boolean
  /** 這個檔案已經新增成哪一項。 */
  added?: { id: string; name: string } | null
}

/** docker 或 podman 裡的一個 container，停掉的也算。 */
export interface Crate extends Need {
  image: string
  state: CrateStatus
  /** 跑完就結束的，例如建立資料表。 */
  finished: boolean
  ports: number[]
  /** 最像網站的那一個 port，沒有是 0。 */
  web: number
  /** DevDomain 自己，不能操作。 */
  own: boolean
  /** 執行了幾秒，只有大概的。沒在執行是 0。 */
  up: number
}

/** container 存資料的地方。 */
export interface CrateVolume {
  name: string
  /** 在 container 裡的哪裡。 */
  path: string
  /** 還有哪些別的 container 在用。 */
  users: string[]
}

/** 常常一起啟動的一組專案。 */
export interface ProjectGroup {
  id: string
  name: string
  note: string
  /** steps 是每個伺服器在第幾步，用 path 找，從 1 開始。 */
  members: { project: string; steps: Record<string, number> }[]
  containers: Supply[]
  /** 啟動過、還沒停止。只有 container 的群組，在跑就算。 */
  open: boolean
}

/** 要存的群組。 */
export interface SavedGroup extends Pick<ProjectGroup, 'id' | 'name' | 'note' | 'members'> {
  containers: (Need & { step: number })[]
}

/** docker 或 podman 開的一個網站。 */
export interface Container {
  name: string
  image: string
  /** docker 或 podman。 */
  engine: string
  /** 空白是沒有網域，note 會說明。 */
  domain: string
  /** 對外的 port。標籤寫錯、不知道是哪一個時是 0。 */
  port: number
  /** container 裡面的 port。 */
  inside: number
  tls: boolean
  running: boolean
  /** 標籤寫錯，或名稱被用掉了。 */
  note: string
}

/** 剛加進清單的 server。 */
export interface Added {
  project: string
  server: string
  /** 選的資料夾是哪一份的。 */
  copy: string
  /** 不含 .localhost。 */
  domain: string
  /** 專案也是新的，不是加進原本就有的。 */
  new: boolean
}

/** 新增專案之前，從資料夾看出來的事。 */
export interface Proposal {
  /** 已經在清單上的專案編號，空白就是新的專案。 */
  project: string
  name: string
  server: string
  /** 這個 server 會用的網域，不含 .localhost。 */
  domain: string
  /** 這個 server 已經在清單上。 */
  known: boolean
  command: string
  /** 猜不出指令時，裡面可以啟動的資料夾。 */
  inside: string[]
}

export interface Preferences {
  mode: 'auto' | 'light' | 'dark'
  color: 'blue' | 'violet' | 'amber' | 'teal' | 'rose' | 'graphite'
  /** 語言的代碼，auto 是跟著瀏覽器。 */
  lang: string
  /** 各個畫面自己記的東西，例如上次看的分類。 */
  view: Record<string, string>
}

export interface HostSettings {
  checkEvery: string
  keepChoice: string
  /** 這兩個只能在 projects.json 改，畫面照原樣送回去。 */
  askAfter: string
  rememberAfter: string
  stopWait: string
  logRuns: number
  logSize: string
  /** 這兩個也只能在 projects.json 改。 */
  eventSize: string
  eventKeep: number
  /** container 也自動有網域。 */
  containers: boolean
  containerEvery: string
  /** 這兩個也只能在 projects.json 改。 */
  containerKeep: string
  containerWait: string
  /** 打開 DevDomain 時恢復上次執行中的伺服器。 */
  reopen: boolean
  /** 登入 Windows 時開啟 DevDomain。 */
  login: boolean
  startWait: string
  copySize: string
  /** 這三個只能在 projects.json 改。 */
  buildWait: string
  lookDepth: number
  /** 要選的專案超過幾個，才有搜尋。 */
  searchFrom: number
}

/** 一次啟動留下的 log。 */
export interface ServerRun {
  id: string
  copy: string
  title: string
  started: string
  active: boolean
}

export interface ServerLogPart {
  runs: ServerRun[]
  run: string
  /** 要看的那一次已經清掉了。 */
  gone: boolean
  /** 跟要求的位置不一樣時，代表接不上，要整段換掉。 */
  from: number
  next: number
  text: string
}

/** 正在分享給手機看的。網址要另外問。 */
export interface PhoneShare {
  id: string
  /** 哪個網域或專案，site: 或 project: 加編號。 */
  of: string
  host: string
  hosts: string[]
  address: string
  until: string
  /** 幾台裝置打開過。 */
  seen: number
}

export interface ShareLink extends PhoneShare {
  url: string
  /** QR code 一邊有幾格，和畫成 SVG 的 path。 */
  size: number
  path: string
}

/** 這台電腦在某個網路上的位址。 */
export interface ShareAddress {
  ip: string
  name: string
}

/** 使用者自己的憑證。broken 是檔案不見或壞掉了。 */
export interface OwnCert {
  id: string
  names: string[]
  issuer: string
  notAfter: string
  broken: boolean
}

/** 磁碟剩多少。name 是 C: 這種，只有 Windows 有。問不到時 total 是 0。 */
export interface Disk {
  name: string
  free: number
  total: number
}

/** 正在記錄完整內容。沒有 until 是一直記到有人關掉。 */
export interface Watched {
  since: string
  until?: string
}

export type StorageKind = 'captures' | 'logs' | 'messages' | 'servers' | 'mail' | 'events' | 'history' | 'bench' | 'stats'

export interface StorageItem {
  kind: StorageKind
  bytes: number
  /** 沒有資料時沒有這一項。 */
  oldest?: string
}

/** 會清掉的。count 是 -1 代表沒有數。 */
export interface StorageCut {
  count: number
  bytes: number
}

export interface HostState {
  version: string
  elevated: boolean
  update: UpgradeState
  settings: HostSettings
  shares?: PhoneShare[]
  /** 從檔案建立的 container 裡，正在處理的和啟動失敗的。 */
  stacks?: StackState[]
  /** 可以選登入時開啟 DevDomain。 */
  canLogin?: boolean
  /** 放伺服器 log 的磁碟。 */
  disk?: Disk
  projects: Project[]
  groups: ProjectGroup[]
  /** hidden 是看不到在哪個資料夾，通常是用系統管理員身分開的。 */
  unknown: { pid: number; port: number; command: string; hidden: boolean }[]
  /** 沒有打開設定就是空的。 */
  containers: Container[]
  /** container 的說明，用名稱認。 */
  notes: (Need & { note: string })[]
}

export interface AppState {
  app: {
    version: string
    httpPort: number
    httpsPort: number
    uiPort: number
    hostAddress: string
    hostDetected: boolean
    listenHint: string
    trustUrl: string
  }
  service: {
    state: 'preparing' | 'starting' | 'running' | 'restarting'
    message: string
    notice: string
    done: number
    total: number
  }
  caddy: CaddyStatus
  update: UpdateState | null
  release: ReleaseStatus
  cert: CertInfo | null
  config: Config | null
  reach: Record<string, Reach>
  /** 網域的編號 → 目標 → Caddy 看到的狀況。只有好幾個目標的才有。 */
  targets: Record<string, Record<string, TargetState>>
  preferences: Preferences
  error: ErrorBody | null
  defaults: { site: Site; settings: Settings; forward: Forward }
  /** 自動偵測的專案，由使用者電腦上的 devdomain-host 提供。 */
  host: { enabled: boolean; online: boolean; state: HostState | null }
  edge: EdgeView
  /** 正在記錄完整內容的，記到什麼時候。key 是 site: 或 project: 加編號。 */
  watching: Record<string, Watched>
  /** 放 container 資料的磁碟。 */
  disk: Disk
  /** 管理畫面有沒有設密碼，有沒有給程式用的 token。 */
  login: { on: boolean; token: boolean }
  /** 使用者自己的憑證，用編號找。 */
  certs: Record<string, OwnCert>
}

export interface Problem {
  site: string
  field: string
  message: string
}

export interface ErrorBody {
  code: string
  message: string
  problems?: Problem[]
  /** 在終端機執行就會好的指令。 */
  command?: string
  /** 到這個專案的設定改了就會好。 */
  project?: string
}

/** 匯入的結果。skipped 是已經有、沒有動的，waiting 是少了密碼或 token、先暫停的。held 是先暫停的轉送。 */
/** 沒有加進來，或跟原本不完全一樣的一行。 */
export interface LeftOut {
  line: number
  text: string
  why: string
}

/** 從 nginx 或 Caddy 的設定檔看出來的一個網域，還沒有加進來。 */
export interface Found {
  site: Site
  /** 檔案裡寫的名稱。 */
  names: string[]
  line: number
  left: LeftOut[]
  taken: string[]
  /** 加進來之後先暫停，資料夾或密碼要看過。 */
  waits: boolean
  /** 有的話不能加進來。 */
  problems: string[]
}

export interface ForeignPlan {
  from: 'nginx' | 'caddy'
  sites: Found[]
  left: LeftOut[]
  /** 在這裡用不到的指令。 */
  unused: string[]
}

export interface Imported {
  added: number
  skipped: string[]
  waiting: string[]
  forwards: number
  held: string[]
}

export interface HistoryEntry {
  id: string
  at: string
  label: string
  sites: number
}

/** 一筆連線。0.17 以前的只有到 size 為止的欄位，傳到一半斷線的也少了幾個。 */
export interface LogEntry {
  /** 結束的時間。 */
  time: string
  host: string
  method: string
  uri: string
  status: number
  millis: number
  /** 送出幾個 byte。 */
  size: number
  uuid?: string
  /** 網址有寫 port 才有。 */
  port?: number
  /** 收到幾個 byte。 */
  received?: number
  /** 多久開始回應。 */
  wait?: number
  /** 接到哪裡，例如 localhost:53211。DevDomain 自己回答的沒有。 */
  target?: string
  /** 接到哪個分支，主資料夾沒有。 */
  branch?: string
  /** 照網域的設定回答的是哪一種。接到伺服器的沒有。 */
  by?: 'mock' | 'cache' | 'limit' | 'network'
  proto?: string
  /** 沒有用 https 就沒有。 */
  tls?: string
  ip?: string
  user?: string
  agent?: string
  referer?: string
  /** 回應的 Content-Type。 */
  type?: string
  /** DevDomain 的提示頁是哪一種，例如 stopped。 */
  page?: string
  /** Caddy 說的原因，英文。 */
  error?: string
}

/** 記錄完整內容的一筆。還在進行中的，time 是開始的時間。 */
export interface Capture extends LogEntry {
  uuid: string
  /** 在哪裡打開的，跟 watching 的 key 一樣。 */
  of: string
  started: string
  /** 還在進行中是 0001 年。 */
  ended: string
  /** stopped 是 DevDomain 中途停掉。 */
  broken: '' | 'gone' | 'broken' | 'dropped' | 'stopped'
  replay: boolean
  /** WebSocket 有幾則訊息。 */
  messages: number
}

export interface CapturedHeader extends HeaderPair {
  /** 登入用的，先遮起來。 */
  secret: boolean
}

export interface CapturedContent {
  type: string
  encoding: string
  size: number
  /** 留下多少，比 size 小就是後面的沒有留。 */
  kept: number
}

export interface CaptureDetail extends Capture {
  requestHeaders: CapturedHeader[] | null
  responseHeaders: CapturedHeader[] | null
  trailers: CapturedHeader[] | null
  request: CapturedContent
  response: CapturedContent
  /** 重送的才有，是原本那一筆的結果。same 還沒收完時是 null。 */
  origin: { uuid: string; edited: boolean; status: number; millis: number; size: number; same: boolean | null } | null
  mock: { method: string; path: string } | null
  network: { delay: number; failed: boolean } | null
  cache: string
  mirror: { target: string; status: number; millis: number; size: number; error: '' | 'no-answer' | 'timeout' | 'too-big' | 'busy' | 'unsent'; done: boolean } | null
  replaced: number
}

/** WebSocket 的一則訊息。data 是 base64，只有前面的一段。 */
export interface CapturedMessage {
  at: string
  sent: boolean
  kind: 'text' | 'binary' | 'close'
  size: number
  data: string
}

/** 「編輯後重送」要送什麼。body 是 null 就用原本的內容。 */
export interface Replayed {
  method: string
  uri: string
  headers: HeaderPair[]
  body: string | null
}

export type StatsRange = '1h' | '24h' | '7d' | '30d'

/** 壓力測試時要怎麼量。 */
export interface BenchPlan {
  /** 密碼和 token 遮過的，給人看。 */
  url: string
  host: string
  path: string
  method: string
  /** 同時幾個人。 */
  clients: number
  /** 最久送多久，0 是一直送到有人停止。 */
  seconds: number
  /** 送幾次就好，0 是只看時間。 */
  count: number
  /** 每秒幾次，0 是收到回應就送下一次。 */
  rate: number
  /** 送出去的內容有幾個 byte。 */
  body: number
}

/** 量出來的。花費都是毫秒，沒有收到回應的不算在裡面。 */
export interface BenchResult extends BenchPlan {
  id: string
  at: string
  /** 接到哪裡，不是轉出去的是空白。 */
  target: string
  /** 為什麼提早結束，空白是照計畫送完。 */
  ended: '' | 'stopped' | 'silent' | 'away'
  took: number
  sent: number
  perSecond: number
  codes: Record<string, number>
  /** 沒有收到回應的，照原因各幾次。 */
  errors: Partial<Record<'timeout' | 'closed', number>>
  /** 指定每秒幾次時，到最後都來不及送的。 */
  late: number
  average: number
  fastest: number
  slowest: number
  p50: number | null
  p95: number | null
  p99: number | null
  /** to 是 0 代表沒有上限。 */
  buckets: { over: number; to: number; count: number }[]
}

export interface BenchView {
  running: (BenchPlan & { target: string; progress: { seconds: number; sent: number; failed: number } }) | null
  /** 新的在前面。 */
  runs: BenchResult[]
  /** 上一次量完存不起來。 */
  error: string
}

export interface BenchInput extends Pick<BenchPlan, 'host' | 'path' | 'method' | 'clients' | 'count' | 'rate'> {
  time: string
  body: string
}

/** 一格、一個網域或一個路徑的加總。 */
export interface StatsRow {
  host?: string
  path?: string
  /** 接到哪裡，例如 localhost:5173。 */
  target?: string
  count: number
  /** 4xx、5xx 和中斷。 */
  failed: number
  /** 2xx、3xx、4xx、5xx、中斷。 */
  codes: [number, number, number, number, number]
  out: number
  in: number
  /** 毫秒。沒有可以算的是 null。 */
  p50: number | null
  p95: number | null
  p99: number | null
}

export interface StatsReport {
  cells: (StatsRow & { at: string })[]
  total: StatsRow
  hosts: StatsRow[]
  /** 每個網域的每個目標。DevDomain 自己回答的不算。 */
  targets: StatsRow[]
  /** 路徑的三種排行。 */
  most: StatsRow[]
  slow: StatsRow[]
  failed: StatsRow[]
  /** 從什麼時候開始有統計。 */
  since: string | null
}

/** 發生過的一件事。文字已經是現在的語言。 */
export interface EventEntry {
  at: string
  /** 哪一種事，決定圖示，例如 start、crash。 */
  kind: string
  text: string
  /** 誰做的：web、command、tray、outside，或 ai:名稱。DevDomain 自己做的沒有。 */
  by?: string
  /** 需要注意的，例如伺服器自己停掉。 */
  bad?: boolean
  project?: string
  site?: string
  /** 失敗的是哪個伺服器的哪一次啟動。沒有 run 就沒有 log。以前的事件都沒有。 */
  server?: string
  run?: string
  /** 哪個 container，用來找「Container」頁的那一列。 */
  crate?: string
}

export interface MessageEntry {
  time: string
  level: string
  text: string
}
