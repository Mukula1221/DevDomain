import { typeNames } from '../lib/labels'
import type { Action, Site } from '../lib/types'
import { useApp } from '../state'

/** 可以選的類型。背景程式沒有在跑時看不到專案，不用列。 */
export function useTypes(current: Site['type']) {
  const { state } = useApp()
  return typeNames().filter(([type]) => type !== 'project' || current === 'project' || state?.host.online)
}

/** 換成另一種。第一次換成資料夾時先打開「列出檔案」，不然沒有 index.html 就什麼都看不到。 */
export function turnInto(a: Action, type: Action['type']): Partial<Action> {
  if (type === 'files' && !a.folder) return { type, browse: true }
  if (type === 'php' && a.targets.every((x) => !x.trim())) return { type, targets: ['localhost:9000'] } // PHP-FPM 平常的 port
  return { type }
}
