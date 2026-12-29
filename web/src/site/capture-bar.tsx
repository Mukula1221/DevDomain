import { useLive, useNow } from '../hooks'
import { api } from '../lib/api'
import { keysOf, spoken } from '../lib/captures'
import type { Item } from '../lib/items'
import { t } from '../lib/lang'
import { captures } from '../lib/live'
import { useApp } from '../state'
import { Check } from '../ui/controls'

/** 「連線」的工具列裡：要不要記下完整內容。有記下的才能清掉。 */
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
    <>
      <Check
        checked={isBusy('watch') ? !on : on}
        label={t('記下完整內容')}
        tip={on ? t('還剩{time}', spoken(Math.min(...until) - now)) : undefined}
        hint={t('打開之後的請求，點進去看得到標頭和內容。{time}後自己關掉。', spoken(state!.config!.settings.inspectFor))}
        onChange={watch}
      />
      {kept?.some((c) => of.includes(c.of)) && (
        <button type="button" className="text-btn" disabled={isBusy('clear-captures')} onClick={clear}>
          {t('清掉記下的')}
        </button>
      )}
    </>
  )
}