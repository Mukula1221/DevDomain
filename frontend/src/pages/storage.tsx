import { type ReactNode, useCallback, useEffect, useState } from 'react'
import { api } from '../lib/api'
import { t } from '../lib/lang'
import { messageOf } from '../lib/problems'
import { bytes } from '../lib/requests'
import { diskText, keptText, settingPath, storageNames } from '../lib/storage'
import { monthDay } from '../lib/time'
import type { StorageItem, StorageKind } from '../lib/types'
import { Link } from '../router'
import { ClearStorage } from '../site/clear-storage'
import { useApp } from '../state'
import { Button, Field } from '../ui/controls'
import { Loading } from '../ui/page'

/** 磁碟剩多少，和每一種留下來的資料用了多少，用最多的在最上面。children 是磁碟下面的設定。 */
export function StorageList({ children }: { children: ReactNode }) {
  const { state } = useApp()
  const [items, setItems] = useState<StorageItem[]>()
  const [error, setError] = useState('')
  const [clearing, setClearing] = useState<StorageKind>()
  const load = useCallback(() => {
    api.storage().then(
      (list) => (setItems(list), setError('')),
      (e) => setError(messageOf(e)),
    )
  }, [])
  useEffect(load, [load])
  const names = storageNames()
  const settings = state!.config!.settings
  const computer = state!.host.state?.disk
  return (
    <>
      <div className="fields">
        {!!computer?.total && <Field label={t('這台電腦的磁碟')}>{diskText(computer)}</Field>}
        {state!.disk.total > 0 && <Field label={t('container 的磁碟')}>{diskText(state!.disk)}</Field>}
        {children}
      </div>
      {error && <p className="error">{error}</p>}
      {!error && !items && <Loading />}
      {items && (
        <ul className="storage">
          {items.map(({ kind, bytes: size, oldest }) => (
            <li key={kind}>
              <b>{names[kind]}</b>
              <span>{size > 0 ? bytes(size) : t('無')}</span>
              <small>
                {oldest && <span>{t('{date}起', monthDay(oldest))}</span>}
                <Link to={settingPath(kind)}>{keptText(kind, settings, state!.host.state?.settings.logRuns ?? 0)}</Link>
              </small>
              <Button className="btn-small" aria-label={t('清除{what}', names[kind])} disabled={size === 0} onClick={() => setClearing(kind)}>
                {t('清除')}
              </Button>
            </li>
          ))}
        </ul>
      )}
      {clearing && <ClearStorage kind={clearing} onDone={load} onClose={() => setClearing(undefined)} />}
    </>
  )
}
