import { useApp } from '../state'
import { api } from '../lib/api'
import { ago, isZeroTime } from '../lib/time'
import { Button } from '../ui/controls'

/** Caddy 的版本：更新、略過、換回上一版。 */
export function CaddyVersion() {
  const { state, run, isBusy } = useApp()
  const { caddy, update, app, service } = state!
  const updating = update?.step === 'downloading' || update?.step === 'switching' || service.state === 'preparing'
  const checked = isZeroTime(caddy.checkedAt) ? '還沒檢查過' : `${ago(caddy.checkedAt)}檢查過`
  return (
    <section>
      <h2>版本</h2>
      <div className="versions">
        <div className="card">
          <span>目前使用</span>
          <strong>{caddy.current || '準備中'}</strong>
          <span>{caddy.newer ? `有新版 ${caddy.latest}` : caddy.latest ? '已經是最新的穩定版' : ''}</span>
          <Button className="btn-small" busy={isBusy('check')} disabled={updating} onClick={() => run('check', api.checkUpdate, { done: '檢查完成' })}>
            檢查新版
          </Button>
        </div>
        {caddy.newer && (
          <div className="card card-new">
            <span>最新穩定版</span>
            <strong>{caddy.latest}</strong>
            <a href={caddy.notesUrl} target="_blank" rel="noreferrer">
              看更新內容
            </a>
            <div className="row">
              <Button tone="fill" className="btn-small" disabled={updating} busy={isBusy('update')} onClick={() => run('update', () => api.applyUpdate(caddy.latest))}>
                更新
              </Button>
              {!caddy.skipped && (
                <Button className="btn-small" busy={isBusy('skip')} onClick={() => run('skip', () => api.skipUpdate(caddy.latest), { done: '這一版不會再提醒' })}>
                  略過這一版
                </Button>
              )}
            </div>
          </div>
        )}
        {caddy.previous && (
          <div className="card">
            <span>上一版</span>
            <strong>{caddy.previous}</strong>
            <Button className="btn-small" disabled={updating} busy={isBusy('rollback')} onClick={() => run('rollback', () => api.applyUpdate(caddy.previous))}>
              換回這一版
            </Button>
          </div>
        )}
      </div>
      <p className="fine">
        {checked}。更新時網域會中斷幾秒，新版起不來的話會自動換回原本的版本。
        {caddy.checkError && <span className="error">上次沒有查到：{caddy.checkError}</span>}
      </p>
      <p className="fine">DevDomain {app.version}</p>
    </section>
  )
}
