import { useNow } from '../hooks'
import { api } from '../lib/api'
import { isWatched, keysOf, spoken } from '../lib/captures'
import type { Item } from '../lib/items'
import { t } from '../lib/lang'
import { useApp } from '../state'
import { Button } from '../ui/controls'

/** 「連線」的工具列裡：要不要記錄完整內容。開著時看得到還剩多久。 */
export function CaptureButton({ items }: { items: Item[] }) {
  const { state, run, isBusy } = useApp()
  const now = useNow(30_000)
  const of = keysOf(items)
  const watched = of.map((key) => state!.watching[key])
  const on = watched.every((w) => isWatched(w, now))
  const until = watched.flatMap((w) => (w?.until ? [Date.parse(w.until)] : []))
  const limit = state!.config!.settings.inspectFor
  return (
    <Button className="record" aria-pressed={on} busy={isBusy('watch')} title={limit ? t('記錄標頭和內容，{time}後自動停止。內容包含密碼和 cookie，會存在磁碟。', spoken(limit)) : t('記錄標頭和內容，直到再按一次。內容包含密碼和 cookie，會存在磁碟。')} onClick={() => run('watch', () => api.watchCaptures(of, !on))}>
      {!isBusy('watch') && <span className="record-dot" aria-hidden="true" />}
      {t('記錄完整內容')}
      {on && <small>{until.length > 0 ? t('剩{time}', spoken(Math.min(...until) - now)) : t('已錄{time}', spoken(now - Math.min(...watched.map((w) => Date.parse(w!.since)))))}</small>}
    </Button>
  )
}
