import { useNow } from '../hooks'
import { api } from '../lib/api'
import { keysOf, spoken } from '../lib/captures'
import type { Item } from '../lib/items'
import { t } from '../lib/lang'
import { useApp } from '../state'
import { Button } from '../ui/controls'

/** 「連線」的工具列裡：要不要記錄完整內容。開著時看得到還剩多久。 */
export function CaptureButton({ items }: { items: Item[] }) {
  const { state, run, isBusy } = useApp()
  const now = useNow(30_000)
  const of = keysOf(items)
  const until = of.map((key) => Date.parse(state!.watching[key] ?? ''))
  const on = until.every((at) => at > now)
  return (
    <Button className="record" aria-pressed={on} busy={isBusy('watch')} title={t('記錄標頭和內容，{time}後自動停止。', spoken(state!.config!.settings.inspectFor))} onClick={() => run('watch', () => api.watchCaptures(of, !on))}>
      {!isBusy('watch') && <span className="record-dot" aria-hidden="true" />}
      {t('記錄完整內容')}
      {on && <small>{t('剩{time}', spoken(Math.min(...until) - now))}</small>}
    </Button>
  )
}
