import { createContext, type ReactNode, useCallback, useContext, useEffect, useMemo, useRef, useState } from 'react'
import { api, ApiError, OfflineError } from './lib/api'
import { browserTrusts, saveFile } from './lib/browser'
import { groupsOf, type Lists } from './lib/groups'
import { isSettling, type Items, itemsOf, itemStarted, launchUrl, steady, type Stray } from './lib/items'
import { t, useLang } from './lib/lang'
import { poll } from './lib/poll'
import { fixOf, messageOf } from './lib/problems'
import { serverTitle } from './lib/projects'
import type { AppState, ErrorBody, Progress, StackState } from './lib/types'
import { animate, hasUnsaved, navigate } from './router'

interface ToastAction {
  label: string
  run: () => void
}

export interface Toast {
  id: number
  text: string
  /** busy 是還在處理，不會自己消失。 */
  tone: 'ok' | 'bad' | 'busy'
  action?: ToastAction
  /** 等比較久時才有。 */
  progress?: Progress
}

/** 還在處理的都留著，其他的只留最近兩個。 */
export const roomIn = (all: Toast[]): Toast[] => {
  const old = all.filter((x) => x.tone !== 'busy').slice(0, -2)
  return all.filter((x) => !old.includes(x))
}

interface RunOptions {
  done?: string
  action?: ToastAction
}

/** 剛按了啟動、還沒開好的 server。 */
interface Launch {
  project: string
  copy: string
  servers: string[]
}

/** 後端的狀態，還有整理過的清單。每個專案在 own 和 auto 裡一定有一個代表整個專案的。 */
interface View extends Lists, Items {
  state: AppState | null
  stray: Stray[]
}

interface AppContext extends View {
  offline: boolean
  /** 還沒登入，值是忘記密碼時要執行的指令。null 是不用登入，或已經登入了。 */
  locked: string | null
  /** 登入之後重新讀。 */
  unlock: () => Promise<void>
  /** 正在換上哪一版的 DevDomain。這段時間連不到是正常的。 */
  upgrading: string
  /** DevDomain 換過版本，這個分頁還是舊的畫面。 */
  outdated: boolean
  /** 這個瀏覽器信不信任憑證，還不知道是 null。 */
  trusted: boolean | null
  toasts: Toast[]
  refresh: () => Promise<void>
  isBusy: (key: string) => boolean
  /** 執行一個動作：按鈕顯示處理中，成功或失敗都告訴使用者，最後更新畫面。 */
  run: (key: string, work: () => Promise<unknown>, options?: RunOptions) => Promise<boolean>
  notify: (text: string, tone?: 'ok' | 'bad', action?: ToastAction) => void
  /** 在背景下載檔案，換到別的頁面也會繼續。saying 是等待時顯示的文字。 */
  download: (path: string, saying: string) => Promise<void>
  dismiss: (id: number) => void
  /** 開好之後通知使用者。 */
  watch: (launch: Launch) => void
}

const Context = createContext<AppContext | null>(null)

export function useApp(): AppContext {
  const value = useContext(Context)
  if (!value) throw new Error('AppProvider')
  return value
}

/** 錯誤訊息旁邊的按鈕，直接帶使用者到要改的地方。通知幾秒就不見，用文字說明會來不及記。 */
export function linkOf(error: ErrorBody): ToastAction | undefined {
  const fix = fixOf(error)
  return fix && { label: fix.label, run: () => navigate(fix.to) }
}

const SLOW = 2500
const FAST = 600
/** 匯出超過這麼久才顯示進度條，平常一下就好了，會一閃就不見。 */
const LONG = 1000
/** 換上新版最多等多久，再久就是真的壞了。 */
const SWITCHING = 10 * 60_000

/** 後端讀完就不記了，剩下的是傳過來，進度條留在最後。 */
export const further = (old: Progress | undefined, now: Progress): Progress => (now.total === 0 && old?.total ? { done: old.total, total: old.total } : now)

/** 匯出很久時，一直問讀到哪裡。回傳的用來停止。 */
function watchExport(ticket: string, tell: (progress: Progress) => void): () => void {
  let stop = () => {}
  const timer = window.setTimeout(() => {
    tell({ done: 0, total: 0 })
    stop = poll(async () => {
      try {
        tell(await api.exported(ticket))
      } catch {
        // 這次問失敗就等下一次，匯出本身出錯時會另外說
      }
      return FAST
    })
  }, LONG)
  return () => {
    window.clearTimeout(timer)
    stop()
  }
}

/** 正在下載、切換、重新啟動，或有 server 正在啟動時，問得勤一點，進度才會動。 */
function pollDelay(state: AppState | null): number {
  if (!state) return FAST
  const updating = [state.update, state.host.state?.update].some((u) => u && ['downloading', 'pulling', 'switching'].includes(u.step))
  const working = state.host.state?.stacks?.some((s) => s.doing)
  return updating || working || isSettling(state) || state.service.state !== 'running' ? FAST : SLOW
}

/** 剛換上新版 image 的。取消的不會走到 renew，失敗的畫面上會有原因。 */
const renewed = (old: AppState | null, now: AppState): StackState[] =>
  (old?.host.state?.stacks ?? []).filter((s) => s.doing === 'renew' && now.host.online && !now.host.state?.stacks?.some((x) => x.id === s.id))

/** 開好的說一聲，還在啟動的留著。失敗的不用說，畫面上會有原因。 */
function settle(waiting: Launch[], { state, own, auto }: View, ready: (name: string, url: string) => void): Launch[] {
  return waiting.filter(({ project: id, copy, servers }) => {
    const project = state!.host.state?.projects.find((p) => p.id === id)
    const up = project?.copies.find((c) => c.key === copy)
    const states = servers.map((path) => up?.servers.find((s) => s.path === path)?.state)
    if (states.includes('starting')) return true
    if (project && states.length > 0 && states.every((s) => s === 'running')) {
      const item = itemStarted([...own, ...auto], id, servers)
      const some = servers.length < project.servers.length ? project.servers.filter((s) => servers.includes(s.path)).map((s) => serverTitle(project, s)).join(t('、')) : ''
      const which = copy === project.now ? some : up!.title
      ready(which ? t('{name}的{what}', project.name, which) : project.name, launchUrl(item?.project ?? project, copy, servers, item, state!.app.httpsPort))
    }
    return false
  })
}

/** 切回這個分頁時重新檢查，使用者信任完憑證，提醒就會自己消失。 */
function useTrust(state: AppState | null): boolean | null {
  const url = state?.app.trustUrl
  const ready = state?.service.state === 'running'
  const [trusted, setTrusted] = useState<boolean | null>(null)
  useEffect(() => {
    if (!ready || !url) return
    let stopped = false
    const test = async () => {
      if (document.hidden) return
      const ok = await browserTrusts(url)
      if (!stopped) setTrusted(ok)
    }
    void test()
    window.addEventListener('focus', test)
    return () => {
      stopped = true
      window.removeEventListener('focus', test)
    }
  }, [url, ready])
  return trusted
}

const nothing: View = { state: null, own: [], auto: [], boxes: [], stray: [], groups: [], loose: [] }
/** 清單上有哪些列、怎麼排。變了才需要動畫。 */
const rows = ({ groups, loose, boxes }: View) => [...groups.flatMap((g) => [g.item, ...g.domains]), ...loose, ...boxes].map((i) => i.key).join()

/** 更新 DevDomain 時 container 會換掉，中間連不到。換好之後，這個分頁也要重新整理才是新的畫面。 */
function useUpgrading(state: AppState | null) {
  const loaded = useRef('') // 這個分頁是哪一版的
  const since = useRef(0)
  const [upgrading, setUpgrading] = useState('')
  const [outdated, setOutdated] = useState(false)
  useEffect(() => {
    if (!state) return
    loaded.current ||= state.app.version
    if (state.app.version !== loaded.current) setOutdated(true)
    const now = state.host.state?.update
    if (now?.step === 'switching') {
      since.current ||= Date.now()
      setUpgrading(now.to)
    } else if (state.host.online) {
      since.current = 0
      setUpgrading('')
    }
  }, [state])
  useEffect(() => {
    if (!upgrading) return
    const timer = window.setTimeout(() => setUpgrading(''), since.current + SWITCHING - Date.now())
    return () => window.clearTimeout(timer)
  }, [upgrading])
  useEffect(() => {
    if (outdated && !upgrading && !hasUnsaved()) location.reload()
  }, [outdated, upgrading])
  return { upgrading, outdated }
}

export function AppProvider({ children }: { children: ReactNode }) {
  const [view, setView] = useState(nothing)
  const [offline, setOffline] = useState(false)
  const [locked, setLocked] = useState<string | null>(null)
  const [busy, setBusy] = useState<ReadonlySet<string>>(new Set())
  const [toasts, setToasts] = useState<Toast[]>([])
  const nextId = useRef(1)
  const latest = useRef({ text: '', view: nothing })
  const waiting = useRef<Launch[]>([])
  const trusted = useTrust(view.state)
  const { upgrading, outdated } = useUpgrading(view.state)

  const dismiss = useCallback((id: number) => setToasts((all) => all.filter((t) => t.id !== id)), [])

  const notify = useCallback<AppContext['notify']>(
    (text, tone = 'ok', action) => {
      const id = nextId.current++
      setToasts((all) => [...roomIn(all), { id, text, tone, action }])
      window.setTimeout(() => dismiss(id), action || tone === 'bad' ? 9000 : 4000)
    },
    [dismiss],
  )

  const download = useCallback<AppContext['download']>(
    async (path, saying) => {
      const id = nextId.current++
      const stop = new AbortController()
      // 做完時改同一個通知，不另外跳一個
      const end = (text: string, tone: 'ok' | 'bad', time: number) => {
        setToasts((all) => all.map((x) => (x.id === id ? { id, text, tone } : x)))
        window.setTimeout(() => dismiss(id), time)
      }
      setToasts((all) => [...roomIn(all), { id, text: saying, tone: 'busy', action: { label: t('取消'), run: () => stop.abort() } }])
      const ticket = `${Date.now()}-${Math.random().toString(36).slice(2)}`
      const watching = watchExport(ticket, (progress) => setToasts((all) => all.map((x) => (x.id === id ? { ...x, progress: further(x.progress, progress) } : x))))
      try {
        const { name, body } = await api.file(`${path}&ticket=${ticket}`, stop.signal)
        saveFile(name, body)
        end(t('已匯出{name}', name), 'ok', 4000)
      } catch (e) {
        if (!stop.signal.aborted) end(t('匯出失敗：{why}', messageOf(e)), 'bad', 9000)
      } finally {
        watching()
      }
    },
    [dismiss],
  )

  const refresh = useCallback(async () => {
    try {
      const text = await api.state()
      setOffline(false)
      setLocked(null)
      if (text === latest.current.text) return // 沒有變就不用重畫
      const state = JSON.parse(text) as AppState
      const old = latest.current.view
      for (const { name } of renewed(old.state, state)) notify(t('{name}已更新', name))
      const lists = itemsOf(state)
      const auto = steady(old.auto, lists.auto)
      const next = { state, ...lists, auto, ...groupsOf({ own: lists.own, auto }, state) }
      latest.current = { text, view: next }
      if (!old.state || rows(old) === rows(next)) setView(next)
      else animate(() => setView(next), 'list')
      waiting.current = settle(waiting.current, next, (name, url) => notify(t('{name}已就緒', name), 'ok', { label: t('開啟'), run: () => window.open(url, '_blank', 'noreferrer') }))
    } catch (e) {
      if (e instanceof ApiError && e.body.code === 'login') {
        setOffline(false)
        setLocked(e.body.command ?? '')
      } else if (e instanceof OfflineError) setOffline(true)
      else throw e
    }
  }, [notify])

  useEffect(
    () =>
      poll(async () => {
        try {
          await refresh()
        } catch {
          // 這次問失敗就等下一次，畫面留著上次的內容
        }
        return pollDelay(latest.current.view.state)
      }),
    [refresh],
  )

  // 狀態的說明是整理清單時就寫好的，換語言要重新整理一次
  const lang = useLang()
  useEffect(() => {
    if (!latest.current.view.state) return // 還沒讀到
    latest.current.text = ''
    void refresh()
  }, [lang, refresh])

  const run = useCallback<AppContext['run']>(
    async (key, work, options) => {
      setBusy((old) => new Set(old).add(key))
      try {
        await work()
        await refresh()
        if (options?.done) notify(options.done, 'ok', options.action)
        return true
      } catch (e) {
        notify(messageOf(e), 'bad', e instanceof ApiError ? linkOf(e.body) : undefined)
        return false
      } finally {
        setBusy((old) => {
          const next = new Set(old)
          next.delete(key)
          return next
        })
      }
    },
    [notify, refresh],
  )

  const watch = useCallback((launch: Launch) => void waiting.current.push(launch), [])
  const value = useMemo<AppContext>(
    () => ({ ...view, offline, locked, unlock: refresh, upgrading, outdated, trusted, toasts, refresh, isBusy: (key) => busy.has(key), run, notify, download, dismiss, watch }),
    [view, offline, locked, upgrading, outdated, trusted, toasts, refresh, busy, run, notify, download, dismiss, watch],
  )
  return <Context value={value}>{children}</Context>
}
