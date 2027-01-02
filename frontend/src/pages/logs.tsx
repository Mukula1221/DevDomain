import { useEffect } from 'react'
import { allOf } from '../lib/items'
import { t } from '../lib/lang'
import { type LogView, logViews } from '../lib/places'
import { hostsOf, scopeOf, scopeOptions } from '../lib/scope'
import { useRemembered } from '../preferences'
import { navigate, useSearch } from '../router'
import { Messages, Requests } from '../site/requests'
import { useApp } from '../state'
import { Select } from '../ui/controls'
import { Head, Tabs } from '../ui/page'
import { Events } from './events'
import { Stats } from './stats'

const titles = (): Record<LogView, string> => ({ requests: t('連線'), stats: t('統計'), events: t('事件'), messages: t('Caddy 訊息') })

/** 每個分類的網址。of 是只看哪些網域，換分類時留著。 */
const pathOf = (view: LogView, of: string) => `/logs/${view}${of ? `?${new URLSearchParams({ of })}` : ''}`

/** 全部網域的記錄。只看一個網域的連線在那個網域的「連線」。open 是網址上寫的，沒寫就打開上次看的。 */
export function LogsPage({ view: open }: { view: LogView | null }) {
  const app = useApp()
  const [remembered, remember] = useRemembered('logs', 'requests')
  const view = open ?? logViews.find((v) => v === remembered) ?? 'requests'
  useEffect(() => {
    if (open && open !== remembered) remember(open)
  }, [open, remembered, remember])
  const of = new URLSearchParams(useSearch()).get('of') ?? ''
  const scope = scopeOf(of, app)
  const choice = <Select aria-label={t('網域')} value={scope ? of : ''} options={scopeOptions(app, scope ? of : '')} onChange={(next) => navigate(pathOf(view, next), { replace: true, same: true })} />
  return (
    <>
      <title>{t('記錄 - DevDomain')}</title>
      <Head title={t('記錄')} />
      <Tabs label={t('記錄的種類')} items={logViews.map((v) => ({ to: pathOf(v, of), title: titles()[v], current: v === view }))} />
      <div className="body" key={view}>
        {view === 'requests' && (
          <Requests scope={scope} of={of}>
            {choice}
          </Requests>
        )}
        {view === 'stats' && (
          <Stats hosts={hostsOf(scope, allOf(app))} onHost={(host) => navigate(pathOf('stats', host))}>
            {choice}
          </Stats>
        )}
        {view === 'events' && <Events scope={scope}>{choice}</Events>}
        {view === 'messages' && <Messages />}
      </div>
    </>
  )
}
