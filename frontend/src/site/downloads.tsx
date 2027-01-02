import { X } from 'lucide-react'
import { useState } from 'react'
import { api } from '../lib/api'
import { t } from '../lib/lang'
import { bytes } from '../lib/requests'
import { isPulling } from '../lib/stacks'
import type { Pull, StackState } from '../lib/types'
import { useApp } from '../state'
import { IconButton } from '../ui/controls'

/** 每個 image 下載到哪裡。most 是最多列幾個，放不下時先列還沒下載完的。放在卡片裡，用 li 的話會套到卡片清單的樣式。 */
export function PullList({ pulls, most = Infinity }: { pulls: Pull[]; most?: number }) {
  const shown = pulls.length > most ? pulls.toSorted((a, b) => Number(a.ended) - Number(b.ended)).slice(0, most) : pulls
  const more = pulls.length - shown.length
  return (
    <div className="pulls" role="list">
      {shown.map(({ name, done, total, part, ended }) => (
        <div key={name} role="listitem">
          <code>{name}</code>
          <small>{ended ? t('已完成') : total > 0 ? `${bytes(done)} / ${bytes(total)}` : t('準備中')}</small>
          <progress max={1} value={ended ? 1 : total > 0 ? part : undefined} aria-label={t('{name}的下載進度', name)} />
        </div>
      ))}
      {more > 0 && <small>{t('另外{n}個', more)}</small>}
    </div>
  )
}

/** 正在下載 image，或下載完正在換上去的。隱藏之後，同一次的不再顯示。 */
export function useDownloads(): { jobs: StackState[]; hide: (id: string) => void } {
  const { state } = useApp()
  const [hidden, setHidden] = useState<string[]>([])
  const all = (state?.host.state?.stacks ?? []).filter((s) => isPulling(s) || s.doing === 'renew')
  const left = hidden.filter((id) => all.some((s) => s.id === id))
  if (left.length < hidden.length) setHidden(left) // 這一次做完了，下次的要再顯示
  return { jobs: all.filter((s) => !left.includes(s.id)), hide: (id) => setHidden([...left, id]) }
}

/** 右下角的下載通知，換到別的頁面也看得到。 */
export function DownloadToast({ stack, onHide }: { stack: StackState; onHide: () => void }) {
  const { run, isBusy } = useApp()
  const { id, name, doing, pulls } = stack
  const key = `stack:${id}`
  return (
    <div className="toast" data-tone="busy">
      <i className="spin" aria-hidden="true" />
      <span>{doing === 'renew' ? t('正在重新建立{name}的 container', name) : t('正在下載{name}的 image', name)}</span>
      {doing !== 'renew' && (
        <button type="button" disabled={isBusy(key)} onClick={() => run(key, () => api.host.actStack(id, 'cancel'), doing === 'pull' ? { done: t('已取消下載，{name}維持原本的版本', name) } : undefined)}>
          {t('取消')}
        </button>
      )}
      <IconButton label={t('隱藏')} onClick={onHide}>
        <X />
      </IconButton>
      {doing !== 'renew' && pulls.length > 0 && <PullList pulls={pulls} most={3} />}
    </div>
  )
}
