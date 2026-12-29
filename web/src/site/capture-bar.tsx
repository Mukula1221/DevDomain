import { Trash2 } from 'lucide-react'
import { useLive, useNow } from '../hooks'
import { api } from '../lib/api'
import { keysOf, spoken } from '../lib/captures'
import type { Item } from '../lib/items'
import { t } from '../lib/lang'
import { captures } from '../lib/live'
import { useApp } from '../state'
import { Button, Check } from '../ui/controls'

/** 「連線」裡的一排：要不要記下完整內容。有記下的才能清掉。 */
export function CaptureBar({ items }: { items: Item[] }) {
  const { state, run, isBusy } = useApp()
  const kept = useLive(captures)
  const now = useNow(30_000)
  const of = keysOf(items)
  const until = of.map((key) => Date.parse(state!.watching[key] ?? ''))
  const on = until.every((at) => at > now)
  const watch = (go: boolean) => void run('watch', () => api.watchCaptures(of, go))
  const clear = () => void run('clear-captures', () => api.clearCaptures(of), { done: t('已清掉') })
  return (
    <div className="toolbar">
      <Check
        checked={isBusy('watch') ? !on : on}
        label={t('記下完整內容')}
        tip={on ? t('還剩{time}。新的請求點進去看得到標頭和內容。', spoken(Math.min(...until) - now)) : t('打開之後的請求，點進去看得到標頭和內容。{time}後自己關掉。', spoken(state!.config!.settings.inspectFor))}
        onChange={watch}
      />
      <span className="grow" />
      {kept?.some((c) => of.includes(c.of)) && (
        <Button busy={isBusy('clear-captures')} onClick={clear}>
          <Trash2 />
          {t('清掉記下的')}
        </Button>
      )}
    </div>
  )
}