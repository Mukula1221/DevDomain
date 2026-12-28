import { X } from 'lucide-react'
import type { ReactNode } from 'react'
import { api } from './lib/api'
import { currentOS } from './lib/browser'
import { commandOf } from './lib/checks'
import { Link } from './router'
import { usePauseAll } from './site/power'
import { useApp } from './state'
import { Button, IconButton } from './ui/controls'

function Banner({ tone, children, onClose }: { tone: 'info' | 'bad' | 'ok'; children: ReactNode; onClose?: () => void }) {
  return (
    <div className="banner" data-tone={tone} role={tone === 'bad' ? 'alert' : 'status'}>
      <div>{children}</div>
      {onClose && (
        <IconButton label="關閉" onClick={onClose}>
          <X />
        </IconButton>
      )}
    </div>
  )
}

/** 整個服務的狀況，每一頁最上面都看得到。cert 是要不要提醒憑證，正在處理的那一頁就不用。 */
export function Banners({ cert }: { cert: boolean }) {
  const { state, offline, trusted, run, isBusy } = useApp()
  const pauseAll = usePauseAll()
  const up = <code>{commandOf(currentOS(), 'up')}</code>
  if (offline) return <Banner tone="bad">連不到 DevDomain，container 可能停了。在 DevDomain 的資料夾執行 {up} 就會恢復。</Banner>
  if (!state) return null
  const { service, caddy, config, update, error, host } = state
  const clear = () => void run('notice', api.clearNotice)

  return (
    <>
      {service.state === 'restarting' && service.message && <Banner tone="bad">{service.message}</Banner>}
      {error && (
        <Banner tone="bad">
          {error.message}
          {error.code === 'broken' && <Link to="/settings/history">打開變更紀錄</Link>}
        </Banner>
      )}
      {host.enabled && !host.online && <Banner tone="bad">現在認不到這台電腦上的開發 server。在 DevDomain 的資料夾執行 {up} 就會恢復。</Banner>}
      {config?.paused && (
        <Banner tone="info">
          <span>全部網域都暫停中。</span>
          <Button tone="fill" className="btn-small" busy={pauseAll.busy} disabled={pauseAll.disabled} onClick={pauseAll.flip}>
            {pauseAll.label}
          </Button>
        </Banner>
      )}
      {cert && trusted === false && (
        <Banner tone="info">
          <span>這個瀏覽器還不信任憑證，打開網域會看到警告。</span>
          <Link to="/settings/cert">現在處理</Link>
        </Banner>
      )}
      {service.notice && (
        <Banner tone="bad" onClose={clear}>
          {service.notice}
        </Banner>
      )}
      {update?.step === 'failed' && (
        <Banner tone="bad" onClose={clear}>
          更新沒有成功，還在用 Caddy {caddy.current}。{update.error}
        </Banner>
      )}
      {update?.step === 'done' && (
        <Banner tone="ok" onClose={clear}>
          現在是 Caddy {caddy.current}。
        </Banner>
      )}
      {(update?.step === 'downloading' || update?.step === 'switching') && (
        <Banner tone="info">
          <span>{update.step === 'downloading' ? `正在下載 Caddy ${update.version}` : `正在換成 Caddy ${update.version}`}</span>
          <progress max={update.total || 1} value={update.step === 'switching' ? undefined : update.done} aria-label="更新進度" />
        </Banner>
      )}
      {caddy.newer && !caddy.skipped && !update && (
        <Banner tone="info">
          <span>
            Caddy {caddy.latest} 出了，目前是 {caddy.current}。
            <a href={caddy.notesUrl} target="_blank" rel="noreferrer">
              看更新內容
            </a>
          </span>
          <span className="row">
            <Button tone="fill" className="btn-small" busy={isBusy('update')} onClick={() => run('update', () => api.applyUpdate(caddy.latest))}>
              更新
            </Button>
            <Button className="btn-small" busy={isBusy('skip')} onClick={() => run('skip', () => api.skipUpdate(caddy.latest), { done: '這一版不會再提醒' })}>
              略過這一版
            </Button>
          </span>
        </Banner>
      )}
    </>
  )
}
