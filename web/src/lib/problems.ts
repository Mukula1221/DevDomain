import { ApiError } from './api'
import type { Problem } from './types'

/** 欄位名稱 → 錯誤說明。 */
export type FieldErrors = Record<string, string>

/** 把後端回報的問題整理成每個欄位一句。別筆網域的問題另外列出來。 */
export function fieldErrors(problems: Problem[], siteId: string): FieldErrors {
  const out: FieldErrors = {}
  for (const p of problems) {
    const key = p.site === siteId || p.site === '' || siteId === '' ? p.field : 'other'
    out[key] ??= p.message
  }
  return out
}

export function errorsFrom(e: unknown, siteId = ''): FieldErrors | null {
  if (e instanceof ApiError && e.body.problems?.length) return fieldErrors(e.body.problems, siteId)
  return null
}

export const messageOf = (e: unknown) => (e instanceof Error ? e.message : String(e))
