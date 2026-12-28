import { useEffect, useMemo, useRef, useState, useSyncExternalStore } from 'react'
import { copyText } from './lib/browser'
import { catchUp, fresh, isDirty, land, sent } from './lib/draft'
import { type Live, requests, type Row } from './lib/live'
import { errorsFrom, type FieldErrors, messageOf } from './lib/problems'
import type { LogEntry } from './lib/types'
import { useSearch, useUnsaved } from './router'
import { useApp } from './state'

const nothing = () => () => {}

/** 持續更新的記錄。on 是 false 時先不問，用在切到別的分類的時候。 */
export function useLive<T>(live: Live<T>, on = true): Row<T>[] | null {
  return useSyncExternalStore(on ? live.subscribe : nothing, live.get)
}

/** 打開這個畫面之後，每條線經過幾次連線，用來讓光跑過去。keyOf 說這一次是走哪一條。 */
export function useTrips(keyOf: (entry: LogEntry) => string | null | undefined): Record<string, number> {
  const rows = useLive(requests)
  const [trips, setTrips] = useState<Record<string, number>>({})
  const seen = useRef<number | null>(null)
  const latest = useRef(keyOf)
  latest.current = keyOf
  useEffect(() => {
    if (!rows) return
    const since = seen.current
    seen.current = rows[0]?.id ?? 0
    if (since === null) return // 打開畫面之前的不算
    const keys = rows.filter((r) => r.id > since).map((r) => latest.current(r)).filter((k) => k != null)
    if (keys.length > 0) setTrips((old) => keys.reduce((all, k) => ({ ...all, [k]: (all[k] ?? 0) + 1 }), old))
  }, [rows])
  return trips
}

export function useCopy() {
  const { notify } = useApp()
  return async (text: string, done = '已複製') => ((await copyText(text)) ? notify(done) : notify('複製不了，請自己選取文字', 'bad'))
}

/** 從錯誤訊息的按鈕過來時，要改專案的哪一項。 */
export const useEdit = () => new URLSearchParams(useSearch()).get('edit')

/** 表單的草稿。別的地方改了：這裡沒在編輯就跟著更新，正在編輯就先不動。離開之前有沒存的會先問。
 * follow 是正在編輯時，要把哪些新的內容併進草稿。 */
export function useDraft<T extends object>(saved: T, within?: string, follow?: (draft: T, before: T, after: T) => T) {
  const [held, setHeld] = useState(() => fresh(saved))
  const latest = useRef(saved)
  latest.current = saved
  const now = catchUp(held, saved, follow)
  if (now !== held) setHeld(now)
  const dirty = useMemo(() => isDirty(now), [now])
  useUnsaved(dirty, within)
  return {
    draft: now.draft,
    dirty,
    set: (part: Partial<T>) => setHeld((d) => ({ ...d, draft: { ...d.draft, ...part } })),
    discard: () => setHeld((d) => ({ ...d, draft: d.base })),
    /** 存好了，讀最新的內容換上來。 */
    stored: async (refresh: () => Promise<void>) => {
      setHeld(sent)
      await refresh()
      setHeld((d) => land(d, latest.current))
    },
  }
}

/** 送出表單：處理中、欄位的錯誤、成功之後的通知。沒有欄位可以標的錯誤放在 other。ids 是在改哪幾個網域和專案。shown 是現在看到哪一部分，換了會再找一次有錯的欄位。 */
export function useSubmit(ids = [''], shown = '') {
  const [busy, setBusy] = useState(false)
  const [errors, setErrors] = useState<FieldErrors>({})
  const form = useRef<HTMLFormElement>(null)

  // 錯誤可能在畫面外，或收合的區塊裡，直接帶使用者過去
  useEffect(() => {
    if (Object.keys(errors).length === 0) return
    const timer = window.setTimeout(() => {
      const bad = form.current?.querySelector<HTMLElement>('[aria-invalid], .form-error')
      bad?.scrollIntoView({ block: 'center' })
      bad?.focus()
    }, 50)
    return () => window.clearTimeout(timer)
  }, [errors, shown])

  const submit = async (work: () => Promise<unknown>) => {
    setBusy(true)
    setErrors({})
    try {
      await work()
    } catch (e) {
      setErrors(errorsFrom(e, ids) ?? { other: messageOf(e) })
    } finally {
      setBusy(false)
    }
  }
  return { form, busy, errors, submit, clear: () => setErrors({}) }
}

const REST = 1000

/** 「啟動」和「停止」出現在同一個位置。換成另一個之後停一下才能按，連點兩下才不會啟動後馬上停掉。 */
export function useRest(): [resting: boolean, rest: () => void] {
  const [resting, setResting] = useState(false)
  useEffect(() => {
    if (!resting) return
    const timer = window.setTimeout(() => setResting(false), REST)
    return () => window.clearTimeout(timer)
  }, [resting])
  return [resting, () => setResting(true)]
}
