import { api } from '../lib/api'
import { ago, isZeroTime } from '../lib/time'
import { useApp } from '../state'
import { Button } from '../ui/controls'

export function VersionPage() {
  const { state, run, isBusy } = useApp()
  if (!state) return <div className="skeleton" role="status" aria-label="讀取中" />
  const { caddy, update, app, service } = state
  const updating = update?.step === 'downloading' || update?.step === 'switching' || service.state === 'preparing'
  const checked = isZeroTime(caddy.checkedAt) ? '還沒檢查過' : `${ago(caddy.checkedAt)}檢查過`

  return (
    <>
      <div className="page-head">
        <h1>Caddy 版本</h1>
        <Button busy={isBusy('check')} disabled={updating} onClick={() => run('check', api.checkUpdate, { done: '檢查完成' })}>
          檢查新版
        </Button>
      </div>
      <section className="versions">
        <div className="version">
          <span>目前使用</span>
          <strong>{caddy.current || '準備中'}</strong>
          <span>{caddy.newer ? `有新版 ${caddy.latest}` : caddy.latest ? '已經是最新的穩定版' : ''}</span>
        </div>
        {caddy.newer && (
          <div className="version version-new">
            <span>最新穩定版</span>
            <strong>{caddy.latest}</strong>
            <a href={caddy.notesUrl} target="_blank" rel="noreferrer">
              看更新內容
            </a>
            <div className="row">
              <Button tone="fill" disabled={updating} busy={isBusy('update')} onClick={() => run('update', () => api.applyUpdate(caddy.latest))}>
                更新
              </Button>
              {!caddy.skipped && (
                <Button busy={isBusy('skip')} onClick={() => run('skip', () => api.skipUpdate(caddy.latest), { done: '這一版不會再提醒' })}>
                  略過這一版
                </Button>
              )}
            </div>
          </div>
        )}
        {caddy.previous && (
          <div className="version">
            <span>上一版</span>
            <strong>{caddy.previous}</strong>
            <div className="row">
              <Button disabled={updating} busy={isBusy('rollback')} onClick={() => run('rollback', () => api.applyUpdate(caddy.previous))}>
                換回這一版
              </Button>
            </div>
          </div>
        )}
      </section>
      <p className="fine">
        {checked}
        {caddy.checkError && <span className="error">。上次沒有查到：{caddy.checkError}</span>}
      </p>
      <p className="fine">更新時網域會中斷幾秒。新版起不來的話，會自動換回原本的版本。</p>
      <p className="fine">DevDomain {app.version}</p>
    </>
  )
}
