import { type RefObject, useEffect, useEffectEvent, useMemo, useRef, useState, useSyncExternalStore } from 'react'
import { copyText } from './lib/browser'
import { catchUp, fresh, isDirty, land, sent } from './lib/draft'
import { t } from './lib/lang'
import { api, type LogPage } from './lib/api'
import { Live, type Page } from './lib/live'
import { errorsFrom, type FieldErrors, messageOf, worthSaying } from './lib/problems'
import { useSearch, useUnsaved } from './router'
import { useApp } from './state'

/** 網址上的 ?setting= 是要改哪一個設定，例如從「儲存空間」過來的。打開收合的那一組，捲到那一格。 */
export function useReveal() {
  const name = new URLSearchParams(useSearch()).get('setting')
  useEffect(() => {
    if (!name) return
    // 換頁之後會先捲到最上面，所以等下一格畫面
    const frame = requestAnimationFrame(() => {
      const field = document.querySelector<HTMLElement>(`[data-setting="${CSS.escape(name)}"]`)
      const group = field?.closest('details')
      if (group) group.open = true
      field?.scrollIntoView({ block: 'center' })
      field?.querySelector<HTMLElement>('input, select')?.focus({ preventScroll: true })
    })
    return () => cancelAnimationFrame(frame)
  }, [name])
}

/** 持續更新的記錄。換了一份還沒讀好之前，先留著原本的，畫面才不會閃。 */
function useLive<T>(live: Live<T>): { now: Page<T> | null; page: Page<T> | null } {
  const now = useSyncExternalStore(live.subscribe, live.page)
  const [last, setLast] = useState(now)
  if (now && now !== last) setLast(now)
  return { now, page: now ?? last }
}

/** 「載入更多」一次多幾筆。 */
const PART = 500

/** 照條件讀記錄。換了條件就重新讀。keep 是最多幾列，按「載入更多」會變多。 */
export function useLog<T>(read: (query: string, cursor: string, limit: number) => Promise<LogPage<T>>, query: string) {
  const [keep, setKeep] = useState(PART)
  const live = useMemo(() => new Live((cursor) => read(query, cursor, keep), { keep }), [read, query, keep])
  const { now, page } = useLive(live)
  return { page, keep, loading: !now, more: () => setKeep((n) => n + PART), restart: () => live.restart() }
}

/** 記下的完整內容。條件和筆數跟連線記錄一樣，兩份才對得起來。 */
export function useCaptures(query: string, keep: number) {
  const live = useMemo(() => new Live((cursor) => api.captures(query, cursor, keep), { whole: true }), [query, keep])
  return { page: useLive(live).page, restart: () => live.restart() }
}

/** 下載這個網址會有幾筆。還不知道，或 url 是空白時是 undefined。 */
export function useCount(url: string): number | undefined {
  const settled = useSettled(url)
  const [got, setGot] = useState<{ url: string; n?: number }>()
  useEffect(() => {
    if (!settled) return
    let left = false
    api.countOf(settled).then(
      (n) => left || setGot({ url: settled, n }),
      () => left || setGot({ url: settled }), // 問不到就不寫筆數，還是可以下載
    )
    return () => {
      left = true
    }
  }, [settled])
  return got?.url === url ? got.n : undefined
}

/** 停下來一下子才算數，打字的時候不用每個字都去問。 */
export function useSettled<T>(value: T, wait = 250): T {
  const [settled, setSettled] = useState(value)
  useEffect(() => {
    const timer = window.setTimeout(() => setSettled(value), wait)
    return () => window.clearTimeout(timer)
  }, [value, wait])
  return settled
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
  return async (text: string, done = t('已複製')) => ((await copyText(text)) ? notify(done) : notify(t('無法複製，請手動選取文字'), 'bad'))
}

/** 視窗夠寬，左邊的清單和右邊的內容放得下一起看。跟 base.css 的寬度一樣。 */
export function useWide(): boolean {
  return useSyncExternalStore(watchWide, () => window.matchMedia(WIDE).matches, () => true)
}

const WIDE = '(min-width: 761px)'
function watchWide(tell: () => void) {
  const query = window.matchMedia(WIDE)
  query.addEventListener('change', tell)
  return () => query.removeEventListener('change', tell)
}

/** 從別的地方的按鈕過來填東西時，網址的 edit 是哪一格，直接把游標放過去。 */
export function useEditFocus(form: RefObject<HTMLFormElement | null>) {
  const edit = new URLSearchParams(useSearch()).get('edit')
  useEffect(() => {
    const place = [...(form.current?.querySelectorAll<HTMLElement>('[data-edit]') ?? [])].find((e) => e.dataset.edit === edit)
    ;(place?.querySelector('input') ?? place)?.focus()
  }, [edit, form])
}

/** 搜尋時點的那一列，捲到看得到的地方。網址是 ?find=，列上寫 data-find。ready 是清單讀好了。 */
export function useFoundRow(ready = true) {
  const find = new URLSearchParams(useSearch()).get('find')
  useEffect(() => {
    if (!ready || !find) return
    const row = [...document.querySelectorAll<HTMLElement>('[data-find]')].find((e) => e.dataset.find === find)
    row?.scrollIntoView({ block: 'center' })
    row?.focus({ preventScroll: true })
  }, [ready, find])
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

/** 填到一半停下來時檢查一次。 */
interface Checking {
  /** 填了什麼，變了才重新檢查。undefined 是還不能檢查。 */
  value: unknown
  /** 送去檢查，有問題時跟儲存一樣丟出錯誤。分成兩邊存的，兩個都問。 */
  ask: () => Promise<unknown>[]
  /** 不用等使用者改，一開始就要標的欄位。 */
  always?: string[]
  /** 換成另一個就當作剛打開，例如換了檔案，欄位也跟著換。 */
  from?: string
}

/** 打字停下來多久才檢查。 */
const PAUSE = 400

/** 現在填的有哪些問題。first 是剛打開時就有的。 */
function useChecked(ids: string[], checking: Checking | undefined) {
  const key = checking?.value === undefined ? '' : JSON.stringify(checking.value)
  const settled = useSettled(key, PAUSE)
  const [found, setFound] = useState<{ now: FieldErrors; first: FieldErrors }>({ now: {}, first: {} })
  const from = checking?.from ?? ''
  const asked = useRef<string>(undefined)
  const ask = useEffectEvent(async () => {
    const answers = await Promise.allSettled(checking!.ask())
    const wrong = answers.flatMap((a) => (a.status === 'rejected' ? [errorsFrom(a.reason, ids)] : []))
    return wrong.includes(null) ? undefined : (Object.assign({}, ...wrong) as FieldErrors) // 連不到這種不是欄位的問題，這次不算
  })
  useEffect(() => {
    if (!settled) return
    let left = false
    void ask().then((now) => {
      if (left || !now) return
      const known = asked.current === from
      asked.current = from
      setFound((old) => ({ now, first: known ? old.first : now }))
    })
    return () => {
      left = true
    }
  }, [settled, from])
  return { key, ...found }
}

/** 送出表單：處理中、欄位的錯誤、成功之後的通知。沒有欄位可以標的錯誤放在 other。ids 是在改哪幾個網域和專案。
 * checking 是填的時候就檢查，沒有給就等送出才知道。shown 是現在看到哪一部分，換了會再找一次有錯的欄位。 */
export function useSubmit(ids = [''], checking?: Checking, shown = '') {
  const [busy, setBusy] = useState(false)
  // key 是送出時填了什麼。改過之後，送出時的錯誤就不準了
  const [failed, setFailed] = useState<{ errors: FieldErrors; key: string }>()
  const form = useRef<HTMLFormElement>(null)
  const working = useRef(false) // 連點兩次時，畫面還來不及換成處理中
  const { key, now, first } = useChecked(ids, checking)
  const stale = checking !== undefined && failed !== undefined && failed.key !== key
  const errors = failed && !stale ? failed.errors : failed ? now : worthSaying(now, first, checking?.always)

  // 錯誤可能在畫面外，或收合的區塊裡，直接帶使用者過去
  useEffect(() => {
    if (!failed) return
    const timer = window.setTimeout(() => {
      const bad = form.current?.querySelector<HTMLElement>('[aria-invalid], .form-error')
      bad?.scrollIntoView({ block: 'center' })
      bad?.focus()
    }, 50)
    return () => window.clearTimeout(timer)
  }, [failed, shown])

  const submit = async (work: () => Promise<unknown>) => {
    if (working.current) return
    working.current = true
    setBusy(true)
    setFailed(undefined)
    try {
      await work()
    } catch (e) {
      setFailed({ errors: errorsFrom(e, ids) ?? { other: messageOf(e) }, key })
    } finally {
      working.current = false
      setBusy(false)
    }
  }
  return { form, busy, errors, failed: failed?.errors, submit, clear: () => setFailed(undefined) }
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
