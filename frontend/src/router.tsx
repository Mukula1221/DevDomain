import { type MouseEvent, type ReactNode, type Ref, useEffect, useSyncExternalStore } from 'react'
import { flushSync } from 'react-dom'
import { current, hasUnsaved, hold, navigate, onPaint, subscribe } from './lib/route'

export { hasUnsaved, navigate }

const still = window.matchMedia('(prefers-reduced-motion: reduce)')

let moving: ViewTransition | null = null

/** 更新畫面時加上轉場。page 是換頁，右邊淡入淡出。list 是左邊清單的列滑到新的位置。瀏覽器不支援，或使用者不要動畫時直接換。 */
export function animate(change: () => void, what: 'page' | 'list' = 'page') {
  if (!document.startViewTransition || still.matches || document.hidden) return change()
  const root = document.documentElement
  root.dataset.moving = what
  const mine = (moving = document.startViewTransition(() => flushSync(change)))
  mine.ready.catch(() => {}) // 馬上又換了一次，前一次的動畫就不做
  void mine.finished.then(() => {
    if (moving === mine) delete root.dataset.moving
  })
}
onPaint(animate)

export const usePath = () => useSyncExternalStore(subscribe, () => current().path)
export const useSearch = () => useSyncExternalStore(subscribe, () => current().search)

/** 有還沒存的修改時，換頁、按上一頁、重新整理都會先問。within 開頭的頁面共用同一份草稿，不用問。 */
export function useUnsaved(dirty: boolean, within?: string) {
  useEffect(() => {
    if (!dirty) return
    const release = hold(within)
    const warn = (e: BeforeUnloadEvent) => e.preventDefault()
    window.addEventListener('beforeunload', warn)
    return () => {
      release()
      window.removeEventListener('beforeunload', warn)
    }
  }, [dirty, within])
}

interface LinkProps {
  to: string
  /** 不留在上一頁的紀錄裡，例如清單裡一個一個點著看。 */
  replace?: boolean
  children: ReactNode
  className?: string
  title?: string
  ref?: Ref<HTMLAnchorElement>
  'aria-current'?: 'page'
  'aria-label'?: string
  'data-find'?: string
  draggable?: boolean
  'data-follows'?: true
}

export function Link({ to, replace, children, ...rest }: LinkProps) {
  const go = (e: MouseEvent) => {
    if (e.ctrlKey || e.metaKey || e.shiftKey || e.button !== 0) return
    e.preventDefault()
    navigate(to, { replace })
  }
  return (
    <a href={to} onClick={go} {...rest}>
      {children}
    </a>
  )
}
