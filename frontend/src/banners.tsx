import { X } from 'lucide-react'
import { type ReactNode, useCallback, useEffect, useState } from 'react'
import { api } from './lib/api'
import { currentOS } from './lib/browser'
import { commandOf } from './lib/checks'
import { rich, sentences, t } from './lib/lang'
import { bytes } from './lib/requests'
import { lowDisk, onComputer, storageNames } from './lib/storage'
import type { StorageItem } from './lib/types'
import { useRemembered } from './preferences'
import { Link } from './router'
import { ClearStorage } from './site/clear-storage'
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
    <span>{t('正在更新到 DevDomain {version}，完成後會自動重新整理。', to)}</span>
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
          <span>{t('DevDomain 已更新，重新整理後顯示新版畫面。')}</span>
          <Button className="btn-small" onClick={() => location.reload()}>
            {t('重新整理')}
          </Button>
        </Banner>
      )}
      {now?.step === 'failed' && (
        <Banner tone="bad" onClose={close}>
          {sentences(t('更新失敗，目前仍使用 DevDomain {version}。', app.version), now.why)}
        </Banner>
      )}
      {now?.step === 'done' && (
        <Banner tone="ok" onClose={close}>
          {t('已更新到 DevDomain {version}。', app.version)}
        </Banner>
      )}
      {(now?.step === 'downloading' || now?.step === 'pulling') && (
        <Banner tone="info">
          <span>{now.step === 'downloading' ? t('正在下載 DevDomain {version}', now.to) : t('正在下載 DevDomain {version} 的 image，約需一分鐘', now.to)}</span>
          <progress max={now.total || 1} value={now.step === 'pulling' ? undefined : now.done} aria-label={t('更新進度')} />
        </Banner>
      )}
      {release.newer && !release.skipped && !now?.step && upgrade.blocked === '' && (
        <Banner tone="info">
          <span>
            {t('DevDomain {latest}已推出，目前版本為{version}。', release.latest, release.current)} <Link to="/settings/version">{t('檢視更新內容')}</Link>
          </span>
          <span className="row">
            <Button tone="fill" className="btn-small" onClick={upgrade.ask}>
              {t('更新')}
            </Button>
            <Button className="btn-small" busy={isBusy('skip-own')} onClick={() => run('skip-own', () => api.skipRelease(release.latest), { done: t('不再提醒這個版本') })}>
              {t('略過這個版本')}
            </Button>
          </span>
        </Banner>
      )}
      {upgrade.dialog}
    </>
  )
}

/** 磁碟快滿了：寫出用最多的是哪一種，可以直接清。清了那個磁碟也不會變大的不寫。 */
function LowDisk() {
  const state = useApp().state!
  const low = lowDisk(state)
  const computer = low?.computer
  const [most, setMost] = useState<StorageItem>()
  const [clearing, setClearing] = useState(false)
  const load = useCallback(() => {
    if (computer === undefined) return
    api.storage().then(
      (list) => setMost(list.find((x) => x.bytes > 0 && (!computer || !low?.disk.name || onComputer(x.kind, state)))),
      () => {}, // 只是少了建議，提醒照樣寫
    )
  }, [computer])
  useEffect(load, [load])
  if (!low) return null
  const free = bytes(low.disk.free)
  return (
    <Banner tone="bad">
      <span>
        {sentences(t('{where}剩餘{size}。', low.computer ? t('這台電腦的磁碟') : t('container 的磁碟'), free), most && t('用量最多的是{what}（{size}）。', storageNames()[most.kind], bytes(most.bytes)))}
      </span>
      <span className="row">
        {most && (
          <Button className="btn-small" onClick={() => setClearing(true)}>
            {t('清除')}
          </Button>
        )}
        <Link className="btn btn-plain btn-small" to="/settings/storage">{t('儲存空間')}</Link>
      </span>
      {most && clearing && <ClearStorage kind={most.kind} onDone={load} onClose={() => setClearing(false)} />}
    </Banner>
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
            ? rich('無法連線到 DevDomain，container 可能已停止。請執行{command}。', { command: <code>docker start devdomain</code> })
            : rich('無法連線到 DevDomain，container 可能已停止。請在 DevDomain 資料夾執行{command}。', { command: up })}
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
          {error.code === 'broken' && <Link className="btn btn-plain btn-small" to="/settings/backup">{t('開啟變更紀錄')}</Link>}
        </Banner>
      )}
      <OwnRelease />
      <LowDisk />
      {!host.enabled && alone === '' && (
        <Banner tone="info" onClose={() => hideAlone('1')}>
          <span>{t('連接這台電腦後，會自動顯示專案，並可在此啟動。')}</span>
          <Link className="btn btn-plain btn-small" to="/help">{t('連接方式')}</Link>
        </Banner>
      )}
      {host.enabled && !host.online && !upgrading && (
        <Banner tone="bad">
          <span>{rich('無法偵測這台電腦上的伺服器。請在 DevDomain 資料夾執行{command}。', { command: up })}</span>
        </Banner>
      )}
      {config?.paused && (
        <Banner tone="info">
          <span>{t('全部網域已暫停。')}</span>
          <Button tone="fill" className="btn-small" busy={pauseAll.busy} disabled={pauseAll.disabled} onClick={pauseAll.flip}>
            {pauseAll.label}
          </Button>
        </Banner>
      )}
      {cert && trusted === false && (
        <Banner tone="info">
          <span>{t('這個瀏覽器尚未信任憑證，開啟網域時會顯示警告。')}</span>
          <Link className="btn btn-plain btn-small" to="/settings/cert">{t('立即處理')}</Link>
        </Banner>
      )}
      {service.notice && (
        <Banner tone="bad" onClose={clear}>
          {service.notice}
        </Banner>
      )}
      {update?.step === 'failed' && (
        <Banner tone="bad" onClose={clear}>
          {sentences(t('更新失敗，目前仍使用 Caddy {version}。', caddy.current), update.error)}
        </Banner>
      )}
      {update?.step === 'done' && (
        <Banner tone="ok" onClose={clear}>
          {t('目前使用 Caddy {version}。', caddy.current)}
        </Banner>
      )}
      {(update?.step === 'downloading' || update?.step === 'switching') && (
        <Banner tone="info">
          <span>{update.step === 'downloading' ? t('正在下載 Caddy {version}', update.version) : t('正在切換到 Caddy {version}', update.version)}</span>
          <progress max={update.total || 1} value={update.step === 'switching' ? undefined : update.done} aria-label={t('更新進度')} />
        </Banner>
      )}
      {caddy.newer && !caddy.skipped && !update && (
        <Banner tone="info">
          <span>
            {t('Caddy {latest}已推出，目前版本為{version}。', caddy.latest, caddy.current)}{' '}
            <a href={caddy.notesUrl} target="_blank" rel="noreferrer">
              {t('檢視更新內容')}
            </a>
          </span>
          <span className="row">
            <Button tone="fill" className="btn-small" busy={isBusy('update')} onClick={() => run('update', () => api.applyUpdate(caddy.latest))}>
              {t('更新')}
            </Button>
            <Button className="btn-small" busy={isBusy('skip')} onClick={() => run('skip', () => api.skipUpdate(caddy.latest), { done: t('不再提醒這個版本') })}>
              {t('略過這個版本')}
            </Button>
          </span>
        </Banner>
      )}
    </>
  )
}
