import { useState } from 'react'
import { api } from '../lib/api'
import { t } from '../lib/lang'
import { stoppable } from '../lib/projects'
import { useApp } from '../state'
import { Confirm } from '../ui/overlay'
import { Going } from './power'

export const interrupts = () => t('更新時網域會中斷數秒。新版無法啟動時，會自動還原到原本的版本。')

/** 更新 DevDomain 自己。下載和換上都由電腦上的背景程式做。 */
export function useUpgrade() {
  const { state, run } = useApp()
  const [asking, setAsking] = useState(false)
  const { release, host } = state!
  const now = host.state?.update
  const step = now?.step ?? ''
  /** 為什麼不能從這裡更新。container 是只用 docker run 開的，沒有背景程式。 */
  const blocked = !host.enabled ? 'container' : (now?.cannot ?? '')
  const again = stoppable(host.state?.projects ?? [])
  const update = () => run('update-own', () => api.host.update(release.latest))
  return {
    step,
    blocked,
    updating: step === 'downloading' || step === 'pulling' || step === 'switching',
    ask: () => setAsking(true),
    dialog: asking && (
      <Confirm title={t('要更新到 {version} 嗎？', release.latest)} confirm={t('更新')} busyKey="update-own" safe onClose={() => setAsking(false)} onConfirm={update}>
        <p>{interrupts()}</p>
        {again.length > 0 && (
          <>
            <p>{t('從 DevDomain 啟動的伺服器會重新啟動：')}</p>
            <Going servers={again} />
          </>
        )}
      </Confirm>
    ),
  }
}
