import { createContext, type ReactNode, useCallback, useContext, useEffect, useMemo, useRef, useState } from 'react'
import { api, OfflineError } from './lib/api'
import { messageOf } from './lib/problems'
import { isMoving } from './lib/projects'
import { hasUnchecked } from './lib/sites'
import type { AppState } from './lib/types'

export interface ToastAction {
  label: string
  run: () => void
}

export interface Toast {
  id: number
  text: string
  tone: 'ok' | 'bad'
  action?: ToastAction
}

interface RunOptions {
  done?: string
  action?: ToastAction
}

interface AppContext {
  state: AppState | null
  offline: boolean
  toasts: Toast[]
  refresh: () => Promise<void>
  isBusy: (key: string) => boolean
  /** 執行一個動作：按鈕顯示處理中，成功或失敗都告訴使用者，最後更新畫面。 */
  run: (key: string, work: () => Promise<unknown>, options?: RunOptions) => Promise<boolean>
  notify: (text: string, tone?: Toast['tone'], action?: ToastAction) => void
  dismiss: (id: number) => void
}

const Context = createContext<AppContext | null>(null)

export function useApp(): AppContext {
  const value = useContext(Context)
  if (!value) throw new Error('要放在 AppProvider 裡面')
  return value
}

const SLOW = 3000
const FAST = 600

/** 正在下載、切換、重新啟動，或有 server 正在啟動時，問得勤一點，進度才會動。 */
function pollDelay(state: AppState | null): number {
  if (!state) return FAST
  const updating = state.update && (state.update.step === 'downloading' || state.update.step === 'switching')
  const waiting = state.config !== null && hasUnchecked(state.config, state.reach)
  const moving = state.host.state?.projects.some(isMoving) ?? false
  return updating || waiting || moving || state.service.state !== 'running' ? FAST : SLOW
}

export function AppProvider({ children }: { children: ReactNode }) {
  const [state, setState] = useState<AppState | null>(null)
  const [offline, setOffline] = useState(false)
  const [busy, setBusy] = useState<ReadonlySet<string>>(new Set())
  const [toasts, setToasts] = useState<Toast[]>([])
  const nextId = useRef(1)
  const latest = useRef<AppState | null>(null)

  const refresh = useCallback(async () => {
    try {
      const next = await api.state()
      latest.current = next
      setState(next)
      setOffline(false)
    } catch (e) {
      if (e instanceof OfflineError) setOffline(true)
      else throw e
    }
  }, [])

  useEffect(() => {
    let timer = 0
    let stopped = false
    const tick = async () => {
      window.clearTimeout(timer)
      if (document.hidden) return
      try {
        await refresh()
      } catch {
        // 這次問失敗就等下一次，畫面留著上次的內容
      }
      if (!stopped) timer = window.setTimeout(tick, pollDelay(latest.current))
    }
    void tick()
    document.addEventListener('visibilitychange', tick)
    return () => {
      stopped = true
      window.clearTimeout(timer)
      document.removeEventListener('visibilitychange', tick)
    }
  }, [refresh])

  const dismiss = useCallback((id: number) => setToasts((all) => all.filter((t) => t.id !== id)), [])

  const notify = useCallback<AppContext['notify']>(
    (text, tone = 'ok', action) => {
      const id = nextId.current++
      setToasts((all) => [...all.slice(-2), { id, text, tone, action }])
      window.setTimeout(() => dismiss(id), action || tone === 'bad' ? 9000 : 4000)
    },
    [dismiss],
  )

  const run = useCallback<AppContext['run']>(
    async (key, work, options) => {
      setBusy((old) => new Set(old).add(key))
      try {
        await work()
        await refresh()
        if (options?.done) notify(options.done, 'ok', options.action)
        return true
      } catch (e) {
        notify(messageOf(e), 'bad')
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

  const value = useMemo<AppContext>(
    () => ({ state, offline, toasts, refresh, isBusy: (key) => busy.has(key), run, notify, dismiss }),
    [state, offline, toasts, refresh, busy, run, notify, dismiss],
  )
  return <Context value={value}>{children}</Context>
}
