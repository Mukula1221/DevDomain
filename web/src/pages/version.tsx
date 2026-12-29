import type { ReactNode } from 'react'
import { useApp } from '../state'
import { api } from '../lib/api'
import { current, rich, sentences, t } from '../lib/lang'
import { notesOf } from '../lib/release'
import { ago, isZeroTime } from '../lib/time'
import type { CaddyStatus } from '../lib/types'
import { interrupts, useUpgrade } from '../site/upgrade'
import { Button } from '../ui/controls'
import { Copyable } from '../ui/overlay'
import { Fold } from '../ui/page'

interface VersionsProps {
  now: Pick<CaddyStatus, 'current' | 'latest' | 'newer' | 'skipped' | 'notesUrl' | 'checkedAt' | 'checkError'>
  /** 正在更新，先不要按別的。 */
  updating: boolean
  /** 按鈕處理中時的名稱，前面加上 check、update、skip。 */
  name: string
  onCheck: () => Promise<unknown>
  onSkip: () => Promise<unknown>
  /** 沒有的話就是不能從這裡更新，下面會說明怎麼做。 */
  onUpdate?: () => void
  /** 其他的卡片，例如上一版。 */
  more?: ReactNode
  children?: ReactNode
  /** 按了「更新」不會再問的，先說會怎樣。 */
  warn?: string
}

/** 目前的版本、有沒有新版，DevDomain 和 Caddy 共用。 */
function Versions({ now, updating, name, onCheck, onSkip, onUpdate, more, children, warn }: VersionsProps) {
  const { run, isBusy } = useApp()
  const { current, latest, newer, skipped, notesUrl, checkedAt, checkError } = now
  const checked = isZeroTime(checkedAt) ? t('還沒檢查過') : t('{when}檢查過', ago(checkedAt))
  return (
    <>
      <div className="versions">
        <div className="card">
          <span>{t('目前使用')}</span>
          <strong>{current || t('準備中')}</strong>
          <span>{newer ? t('有新版{latest}', latest) : latest ? t('已經是最新的穩定版') : ''}</span>
          <Button className="btn-small" busy={isBusy(`check${name}`)} disabled={updating} onClick={() => run(`check${name}`, onCheck, { done: t('檢查完成') })}>
            {t('檢查新版')}
          </Button>
        </div>
        {newer && (
          <div className="card card-new">
            <span>{t('最新穩定版')}</span>
            <strong>{latest}</strong>
            <a href={notesUrl} target="_blank" rel="noreferrer">
              {t('看更新內容')}
            </a>
            <div className="row">
              {onUpdate && (
                <Button tone="fill" className="btn-small" disabled={updating} busy={isBusy(`update${name}`)} onClick={onUpdate}>
                  {t('更新')}
                </Button>
              )}
              {!skipped && (
                <Button className="btn-small" busy={isBusy(`skip${name}`)} onClick={() => run(`skip${name}`, onSkip, { done: t('這一版不會再提醒') })}>
                  {t('略過這一版')}
                </Button>
              )}
            </div>
          </div>
        )}
        {more}
      </div>
      <p className="fine">
        {sentences(t('{checked}。', checked), warn)}
        {checkError && <span className="error">{t('上次沒有查到：{why}', checkError)}</span>}
      </p>
      {children}
    </>
  )
}

/** 新版改了什麼。版本紀錄只有中文，其他語言看發布頁。 */
function Notes() {
  const { notes } = useApp().state!.release
  if (notes.length === 0 || !['zh-TW', 'nan-TW'].includes(current())) return null
  return (
    <div className="fields">
      <Fold title={t('更新內容')}>
        <div className="notes">
          {notes.map((n) => (
            <section key={n.version}>
              <h3>{n.version}</h3>
              {notesOf(n.text).map((part, i) =>
                part.title ? (
                  <h4 key={i}>{part.title}</h4>
                ) : (
                  <ul key={i}>
                    {part.items!.map((item) => (
                      <li key={item}>{item}</li>
                    ))}
                  </ul>
                ),
              )}
            </section>
          ))}
        </div>
      </Fold>
    </div>
  )
}

/** DevDomain 自己的版本。 */
export function OwnVersion() {
  const { state } = useApp()
  const { release, host } = state!
  const upgrade = useUpgrade()
  return (
    <section>
      <h2>DevDomain</h2>
      <Versions now={release} updating={upgrade.updating} name="-own" onCheck={api.checkRelease} onSkip={() => api.skipRelease(release.latest)} onUpdate={upgrade.blocked === '' ? upgrade.ask : undefined}>
        {release.newer && upgrade.blocked === 'source' && <p>{t('這一份是從原始碼開的，更新用 git。')}</p>}
        {release.newer && upgrade.blocked === 'locked' && (
          <p>{rich('DevDomain 的資料夾不能寫入，不能自己更新。<a>下載新版</a>，再安裝一次。', { a: (text) => <a href={release.notesUrl}>{text}</a> })}</p>
        )}
        {release.newer && upgrade.blocked === 'container' && (
          <>
            <p>{t('這一份是用 docker run 開的，要自己換。移除 container，再用同樣的指令開一次，image 改成下面這個。設定會留著。')}</p>
            <Copyable label="image" text={`ghcr.io/mukula1221/devdomain:${release.latest}`} />
          </>
        )}
        <Notes />
      </Versions>
      {upgrade.dialog}
      {host.state && host.state.version !== state!.app.version && !upgrade.updating && <p className="fine">{t('背景程式是{old}，DevDomain 是{version}。', host.state.version, state!.app.version)}</p>}
    </section>
  )
}

/** Caddy 的版本：更新、略過、換回上一版。 */
export function CaddyVersion() {
  const { state, run, isBusy } = useApp()
  const { caddy, update, service } = state!
  const updating = update?.step === 'downloading' || update?.step === 'switching' || service.state === 'preparing'
  const previous = caddy.previous && (
    <div className="card">
      <span>{t('上一版')}</span>
      <strong>{caddy.previous}</strong>
      <Button className="btn-small" disabled={updating} busy={isBusy('rollback')} onClick={() => run('rollback', () => api.applyUpdate(caddy.previous))}>
        {t('換回這一版')}
      </Button>
    </div>
  )
  return (
    <section>
      <h2>Caddy</h2>
      <Versions now={caddy} updating={updating} name="" onCheck={api.checkUpdate} onSkip={() => api.skipUpdate(caddy.latest)} onUpdate={() => run('update', () => api.applyUpdate(caddy.latest))} more={previous} warn={interrupts()} />
    </section>
  )
}
