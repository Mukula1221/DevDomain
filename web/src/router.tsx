import { type MouseEvent, type ReactNode, useSyncExternalStore } from 'react'

const listeners = new Set<() => void>()
const subscribe = (fn: () => void) => {
  listeners.add(fn)
  window.addEventListener('popstate', fn)
  return () => {
    listeners.delete(fn)
    window.removeEventListener('popstate', fn)
  }
}

/** 離開頁面前先問的函式。回傳 false 就留在原頁。 */
let guard: (() => boolean) | null = null
export const setLeaveGuard = (fn: (() => boolean) | null) => {
  guard = fn
}

export function navigate(to: string) {
  if (guard && !guard()) return
  history.pushState(null, '', to)
  for (const fn of listeners) fn()
  window.scrollTo(0, 0)
}

export const usePath = () => useSyncExternalStore(subscribe, () => location.pathname)
export const useQuery = () => new URLSearchParams(useSyncExternalStore(subscribe, () => location.search))

export function Link({ to, children, ...rest }: { to: string; children: ReactNode; className?: string; title?: string; 'aria-current'?: 'page' }) {
  const go = (e: MouseEvent) => {
    if (e.ctrlKey || e.metaKey || e.shiftKey || e.button !== 0) return
    e.preventDefault()
    navigate(to)
  }
  return (
    <a href={to} onClick={go} {...rest}>
      {children}
    </a>
  )
}
