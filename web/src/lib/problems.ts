import { ApiError } from './api'
import { t } from './lang'
import type { ErrorBody, Problem } from './types'

/** 欄位名稱 → 錯誤說明。 */
export type FieldErrors = Record<string, string>

/** 把後端回報的問題整理成每個欄位一句。別筆網域的問題另外列出來。 */
export function fieldErrors(problems: Problem[], ids: string[]): FieldErrors {
  const out: FieldErrors = {}
  for (const p of problems) {
    const key = p.site === '' || ids.includes('') || ids.includes(p.site) ? p.field : 'other'
    out[key] ??= p.message
  }
  return out
}

/** ids 是這張表單在改哪幾個網域和專案，還沒有編號的是空白。 */
export function errorsFrom(e: unknown, ids = ['']): FieldErrors | null {
  if (e instanceof ApiError && e.body.problems?.length) return fieldErrors(e.body.problems, ids)
  return null
}

/** 填到一半要標哪些：跟剛打開時不一樣的。一打開就有的，例如還沒填的必填欄位，按了儲存才標。always 是一開始就要標的。 */
export const worthSaying = (now: FieldErrors, first: FieldErrors, always: string[] = []): FieldErrors => Object.fromEntries(Object.entries(now).filter(([field, why]) => why !== first[field] || always.includes(field)))

/** 後端只說發生什麼事，要按網頁上哪個按鈕在這裡說明。 */
const guides: Record<string, () => string> = {
  stale: () => t('這個網域已在其他地方修改。請按「放棄修改」載入最新內容後再修改。'),
  'stale-forward': () => t('這筆設定已在其他地方修改。請按「放棄修改」載入最新內容後再修改。'),
}

/** 沒有欄位可以標的時候要說什麼，例如直接按開關啟動。 */
export function messageOf(e: unknown): string {
  if (e instanceof ApiError) return e.body.problems?.[0]?.message ?? guides[e.body.code]?.() ?? e.message
  return e instanceof Error ? e.message : String(e)
}

/** 到專案的設定改了就會好的錯誤，要帶使用者去哪裡。網址的 edit 是要改哪一項。 */
export function fixOf({ code, project }: ErrorBody): { label: string; to: string } | undefined {
  if (!project) return undefined
  const page = `/project/${project}`
  if (code === 'no-command') return { label: t('填寫啟動指令'), to: `${page}/settings?edit=command` }
  if (code === 'nothing-to-start') return { label: t('開啟設定'), to: `${page}/settings?edit=start` }
  return { label: t('檢視專案'), to: page }
}
