import { typeNames } from '../lib/labels'
import type { Action, Site } from '../lib/types'
import { useApp } from '../state'

/** 可以選的類型。背景程式沒有在跑時看不到專案，不用列。 */
export function useTypes(current: Site['type']) {
  const { state } = useApp()
  return typeNames().filter(([type]) => type !== 'project' || current === 'project' || state?.host.online)
}

/** 換成另一種。第一次換成資料夾時先打開「列出檔案」，不然沒有 index.html 就什麼都看不到。 */
export const turnInto = (a: Action, type: Action['type']): Partial<Action> => (type === 'files' && !a.folder ? { type, browse: true } : { type })
