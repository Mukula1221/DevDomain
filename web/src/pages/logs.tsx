import { useState } from 'react'
import { t } from '../lib/lang'
import { useRemembered } from '../preferences'
import { Messages, Requests } from '../site/requests'
import { useApp } from '../state'
import { Segmented, Select } from '../ui/controls'
import { Head } from '../ui/page'

type View = 'requests' | 'messages'

/** 全部網域的連線記錄，還有 Caddy 自己的訊息。只看一個網域的在那個網域的「連線」。 */
export function LogsPage() {
  const { own, auto } = useApp()
  const [remembered, remember] = useRemembered('logs', 'requests')
  const view: View = remembered === 'messages' ? 'messages' : 'requests'
  const [only, setOnly] = useState('')
  const items = [...own, ...auto]
  const chosen = items.filter((i) => i.key === only) // 選的網域可能剛刪掉，那就看全部
  const choice = (
    <Segmented
      label={t('記錄的種類')}
      value={view}
      options={[
        ['requests', t('連線')],
        ['messages', t('Caddy 訊息')],
      ]}
      onChange={remember}
    />
  )
  return (
    <>
      <title>{t('連線記錄 - DevDomain')}</title>
      <Head title={t('連線記錄')} />
      <div className="body">
        {view === 'messages' ? (
          <Messages>{choice}</Messages>
        ) : (
          <Requests items={chosen.length > 0 ? chosen : undefined}>
            {choice}
            <Select aria-label={t('網域')} value={only} options={[['', t('全部網域')], ...items.map((i) => [i.key, i.domain] as const)]} onChange={setOnly} />
          </Requests>
        )}
      </div>
    </>
  )
}
