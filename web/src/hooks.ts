import { type RefObject, useEffect, useMemo, useRef, useState, useSyncExternalStore } from 'react'
import { copyText } from './lib/browser'
import { catchUp, fresh, isDirty, land, sent } from './lib/draft'
import { t } from './lib/lang'
import type { Live, Row } from './lib/live'
import { errorsFrom, type FieldErrors, messageOf } from './lib/problems'
import { useSearch, useUnsaved } from './router'
import { useApp } from './state'

const nothing = () => () => {}

/** 持續更新的記錄。on 是 false 時先不問，用在切到別的分類的時候。 */
export function useLive<T>(live: Live<T>, on = true): Row<T>[] | null {
  return useSyncExternalStore(on ? live.subscribe : nothing, live.get)
}

/** 現在的時間，每隔一段時間更新一次。 */
export function useNow(every: number): number {
  const [now, setNow] = useState(Date.now)
  useEffect(() => {
    const timer = window.setInterval(() => setNow(Date.now()), every)
    return () => window.clearInterval(timer)
  }, [every])
  return now
}

export function useCopy() {
  const { notify } = useApp()
  return async (text: string, done = t('已複製')) => ((await copyText(text)) ? notify(done) : notify(t('複製不了，請自己選取文字'), 'bad'))
}

/** 從別的地方的按鈕過來填東西時，網址的 edit 是哪一格，直接把游標放過去。 */
export function useEditFocus(form: RefObject<HTMLFormElement | null>) {
  const edit = new URLSearchParams(useSearch()).get('edit')
  useEffect(() => {
    const place = [...(form.current?.querySelectorAll<HTMLElement>('[data-edit]') ?? [])].find((e) => e.dataset.edit === edit)
    ;(place?.querySelector('input') ?? place)?.focus()
  }, [edit, form])
}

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
  const working = useRef(false) // 連點兩次時，畫面還來不及換成處理中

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
    if (working.current) return
    working.current = true
    setBusy(true)
    setErrors({})
    try {
      await work()
    } catch (e) {
      setErrors(errorsFrom(e, ids) ?? { other: messageOf(e) })
    } finally {
      working.current = false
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
