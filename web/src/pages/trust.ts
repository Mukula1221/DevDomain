import { useEffect, useState } from 'react'
import { browserTrusts } from '../lib/browser'

/** 切回這個分頁時重新檢查，使用者信任完憑證，提醒就會自己消失。 */
export function useTrust(url: string, ready: boolean): boolean | null {
  const [trusted, setTrusted] = useState<boolean | null>(null)
  useEffect(() => {
    if (!ready) return
    let stopped = false
    const test = async () => {
      if (document.hidden) return
      const ok = await browserTrusts(url)
      if (!stopped) setTrusted(ok)
    }
    void test()
    window.addEventListener('focus', test)
    return () => {
      stopped = true
      window.removeEventListener('focus', test)
    }
  }, [url, ready])
  return trusted
}
