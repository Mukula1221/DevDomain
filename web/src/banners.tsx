import { X } from 'lucide-react'
import type { ReactNode } from 'react'
import { api } from './lib/api'
import { currentOS } from './lib/browser'
import { commandOf } from './lib/checks'
import { rich, sentences, t } from './lib/lang'
import { useRemembered } from './preferences'
import { Link } from './router'
import { usePauseAll } from './site/power'
import { useUpgrade } from './site/upgrade'
import { useApp } from './state'
import { Button, IconButton } from './ui/controls'

function Banner({ tone, children, onClose }: { tone: 'info' | 'bad' | 'ok'; children: ReactNode; onClose?: () => void }) {
  return (
    <div className="banner" data-tone={tone} role={tone === 'bad' ? 'alert' : 'status'}>
      <div>{children}</div>
      {onClose && (
        <IconButton label={t('關閉')} onClick={onClose}>
          <X />
        </IconButton>
      )}
    </div>
  )
}

const Switching = ({ to }: { to: string }) => (
  <Banner tone="info">
    <span>{t('正在換上 DevDomain {version}，好了這一頁會自己重新整理。', to)}</span>
    <progress aria-label={t('更新進度')} />
  </Banner>
)

/** DevDomain 自己的新版：有沒有、更新到哪裡、結果怎樣。 */
function OwnRelease() {
  const { state, upgrading, outdated, run, isBusy } = useApp()
  const upgrade = useUpgrade()
  const { app, release, host } = state!
  const now = host.state?.update
  const close = () => void run('notice', api.host.clearUpdate)
  if (upgrading) return <Switching to={upgrading} />
  return (
    <>
      {outdated && (
        <Banner tone="info">
          <span>{t('DevDomain 更新過了，重新整理才會換成新的畫面。')}</span>
          <Button className="btn-small" onClick={() => location.reload()}>
            {t('重新整理')}
          </Button>
        </Banner>
      )}
      {now?.step === 'failed' && (
        <Banner tone="bad" onClose={close}>
          {sentences(t('更新沒有成功，還在用 DevDomain {version}。', app.version), now.why)}
        </Banner>
      )}
      {now?.step === 'done' && (
        <Banner tone="ok" onClose={close}>
          {t('已經更新到 DevDomain {version}。', app.version)}
        </Banner>
      )}
      {(now?.step === 'downloading' || now?.step === 'pulling') && (
        <Banner tone="info">
          <span>{now.step === 'downloading' ? t('正在下載 DevDomain {version}', now.to) : t('正在下載 DevDomain {version} 的 image，大約一分鐘', now.to)}</span>
          <progress max={now.total || 1} value={now.step === 'pulling' ? undefined : now.done} aria-label={t('更新進度')} />
        </Banner>
      )}
      {release.newer && !release.skipped && !now?.step && upgrade.blocked === '' && (
        <Banner tone="info">
          <span>
            {t('DevDomain {latest}出了，目前是{version}。', release.latest, release.current)} <Link to="/settings/version">{t('看更新內容')}</Link>
          </span>
          <span className="row">
            <Button tone="fill" className="btn-small" onClick={upgrade.ask}>
              {t('更新')}
            </Button>
            <Button className="btn-small" busy={isBusy('skip-own')} onClick={() => run('skip-own', () => api.skipRelease(release.latest), { done: t('這一版不會再提醒') })}>
              {t('略過這一版')}
            </Button>
          </span>
        </Banner>
      )}
      {upgrade.dialog}
    </>
  )
}

/** 整個服務的狀況，每一頁最上面都看得到。cert 是要不要提醒憑證，正在處理的那一頁就不用。 */
export function Banners({ cert }: { cert: boolean }) {
  const { state, offline, upgrading, trusted, run, isBusy } = useApp()
  const [alone, hideAlone] = useRemembered('alone', '') // 只想用 container 的人，關掉就不要再提醒
  const pauseAll = usePauseAll()
  const up = <code>{commandOf(currentOS(), 'up')}</code>
  if (offline && upgrading) return <Switching to={upgrading} />
  if (offline) {
    return (
      <Banner tone="bad">
        <span>
          {state && !state.host.enabled
            ? rich('連不到 DevDomain，container 可能停了。執行{command}就會恢復。', { command: <code>docker start devdomain</code> })
            : rich('連不到 DevDomain，container 可能停了。在 DevDomain 的資料夾執行{command}就會恢復。', { command: up })}
        </span>
      </Banner>
    )
  }
  if (!state) return null
  const { service, caddy, config, update, error, host } = state
  const clear = () => void run('notice', api.clearNotice)

  return (
    <>
      {service.state === 'restarting' && service.message && <Banner tone="bad">{service.message}</Banner>}
      {error && (
        <Banner tone="bad">
          {error.message}
          {error.code === 'broken' && <Link to="/settings/history">{t('打開變更紀錄')}</Link>}
        </Banner>
      )}
      <OwnRelease />
      {!host.enabled && alone === '' && (
        <Banner tone="info" onClose={() => hideAlone('1')}>
          <span>{t('接上這台電腦之後，專案會自己出現，也能從這裡啟動。')}</span>
          <Link to="/help">{t('怎麼接上')}</Link>
        </Banner>
      )}
      {host.enabled && !host.online && !upgrading && (
        <Banner tone="bad">
          <span>{rich('現在認不到這台電腦上的伺服器。在 DevDomain 的資料夾執行{command}就會恢復。', { command: up })}</span>
        </Banner>
      )}
      {config?.paused && (
        <Banner tone="info">
          <span>{t('全部網域都暫停中。')}</span>
          <Button tone="fill" className="btn-small" busy={pauseAll.busy} disabled={pauseAll.disabled} onClick={pauseAll.flip}>
            {pauseAll.label}
          </Button>
        </Banner>
      )}
      {cert && trusted === false && (
        <Banner tone="info">
          <span>{t('這個瀏覽器還不信任憑證，打開網域會看到警告。')}</span>
          <Link to="/settings/cert">{t('現在處理')}</Link>
        </Banner>
      )}
      {service.notice && (
        <Banner tone="bad" onClose={clear}>
          {service.notice}
        </Banner>
      )}
      {update?.step === 'failed' && (
        <Banner tone="bad" onClose={clear}>
          {sentences(t('更新沒有成功，還在用 Caddy {version}。', caddy.current), update.error)}
        </Banner>
      )}
      {update?.step === 'done' && (
        <Banner tone="ok" onClose={clear}>
          {t('現在是 Caddy {version}。', caddy.current)}
        </Banner>
      )}
      {(update?.step === 'downloading' || update?.step === 'switching') && (
        <Banner tone="info">
          <span>{update.step === 'downloading' ? t('正在下載 Caddy {version}', update.version) : t('正在換成 Caddy {version}', update.version)}</span>
          <progress max={update.total || 1} value={update.step === 'switching' ? undefined : update.done} aria-label={t('更新進度')} />
        </Banner>
      )}
      {caddy.newer && !caddy.skipped && !update && (
        <Banner tone="info">
          <span>
            {t('Caddy {latest}出了，目前是{version}。', caddy.latest, caddy.current)}{' '}
            <a href={caddy.notesUrl} target="_blank" rel="noreferrer">
              {t('看更新內容')}
            </a>
          </span>
          <span className="row">
            <Button tone="fill" className="btn-small" busy={isBusy('update')} onClick={() => run('update', () => api.applyUpdate(caddy.latest))}>
              {t('更新')}
            </Button>
            <Button className="btn-small" busy={isBusy('skip')} onClick={() => run('skip', () => api.skipUpdate(caddy.latest), { done: t('這一版不會再提醒') })}>
              {t('略過這一版')}
            </Button>
          </span>
        </Banner>
      )}
    </>
  )
}
