import { type MouseEvent, type ReactNode, useEffect, useSyncExternalStore } from 'react'
import { current, hold, navigate, subscribe } from './lib/route'

export { navigate }

export const usePath = () => useSyncExternalStore(subscribe, () => current().path)
export const useQuery = () => new URLSearchParams(useSyncExternalStore(subscribe, () => current().search))

/** 有還沒存的修改時，換頁、按上一頁、重新整理都會先問。 */
export function useUnsaved(dirty: boolean) {
  useEffect(() => {
    if (!dirty) return
    const release = hold()
    const warn = (e: BeforeUnloadEvent) => e.preventDefault()
    window.addEventListener('beforeunload', warn)
    return () => {
      release()
      window.removeEventListener('beforeunload', warn)
    }
  }, [dirty])
}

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
