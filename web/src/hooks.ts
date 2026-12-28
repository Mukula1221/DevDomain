import { useEffect, useMemo, useRef, useState, useSyncExternalStore } from 'react'
import { copyText } from './lib/browser'
import type { Live, Row } from './lib/live'
import { errorsFrom, type FieldErrors, messageOf } from './lib/problems'
import { useSearch, useUnsaved } from './router'
import { useApp } from './state'

const nothing = () => () => {}

/** 持續更新的記錄。on 是 false 時先不問，用在切到別的分類的時候。 */
export function useLive<T>(live: Live<T>, on = true): Row<T>[] | null {
  return useSyncExternalStore(on ? live.subscribe : nothing, live.get)
}

export function useCopy() {
  const { notify } = useApp()
  return async (text: string, done = '已複製') => ((await copyText(text)) ? notify(done) : notify('複製不了，請自己選取文字', 'bad'))
}

/** 從錯誤訊息的按鈕過來時，要改專案的哪一項。 */
export const useEdit = () => new URLSearchParams(useSearch()).get('edit')

const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b)

/** 表單的草稿。別的地方改了：這裡沒在編輯就跟著更新，正在編輯就先不動。離開之前有沒存的會先問。
 * follow 是正在編輯時，要把哪些新的內容併進草稿。 */
export function useDraft<T extends object>(saved: T, within?: string, follow?: (draft: T, before: T, after: T) => T) {
  const [draft, setDraft] = useState(saved)
  const [base, setBase] = useState(saved)
  const [seen, setSeen] = useState(saved)
  if (!same(saved, seen)) {
    setSeen(saved)
    setBase(saved)
    if (same(draft, base)) setDraft(saved)
    else if (follow) setDraft(follow(draft, seen, saved))
  }
  const dirty = useMemo(() => !same(draft, base), [draft, base])
  useUnsaved(dirty, within)
  return {
    draft,
    dirty,
    set: (part: Partial<T>) => setDraft((old) => ({ ...old, ...part })),
    discard: () => setDraft(base),
    /** 存好了。後端可能整理過內容，下次讀到時會換成整理過的。 */
    stored: () => setBase(draft),
  }
}

/** 送出表單：處理中、欄位的錯誤、成功之後的通知。沒有欄位可以標的錯誤放在 other。shown 是現在看到哪一部分，換了會再找一次有錯的欄位。 */
export function useSubmit(siteId = '', shown = '') {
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
      setErrors(errorsFrom(e, siteId) ?? { other: messageOf(e) })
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
