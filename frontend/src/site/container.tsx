import { BookmarkPlus, ExternalLink, Smartphone } from 'lucide-react'
import { type ReactNode, useState } from 'react'
import { splitEngine } from '../lib/crates'
import { api } from '../lib/api'
import { type Item, shortName } from '../lib/items'
import { t } from '../lib/lang'
import { type ContainerTab, containerTabs, tabPath } from '../lib/places'
import type { Container, Site } from '../lib/types'
import { navigate } from '../router'
import { useApp } from '../state'
import { Button, OpenButton } from '../ui/controls'
import { Dot, Head, Tabs } from '../ui/page'
import { Bench } from './bench'
import { CrateActions } from './crates'
import { DomainTitle } from './domain-title'
import { titles } from './project-detail'
import { Recent } from './recent'
import { Requests } from './requests'
import { ShareDialog, ShareMark } from './share'

/** 一列一項。標籤寫錯的不知道是哪個 port。 */
const facts = ({ url, container }: Item, { name, image, engine, port, inside }: Container): [string, ReactNode][] => [
  [t('網域'), container!.domain && <code>{url}</code>],
  ['image', <code key="image">{image}</code>],
  ['port', port > 0 && (port === inside ? port : t('{port}，container 內為 {inside}', port, inside))],
  [splitEngine(engine)[0], name],
  ['WSL', splitEngine(engine)[1]],
]

/** docker 或 podman 開的一個網站。要改設定就存成自己新增的網域。 */
export function ContainerPage({ item, tab: open }: { item: Item; tab: ContainerTab }) {
  const { state, refresh, run, isBusy } = useApp()
  const [sharing, setSharing] = useState(false)
  const container = item.container!
  const { domain, port, tls, note } = container
  const short = shortName(item.domain)
  const save = async () => {
    let saved: Site | undefined
    const site: Site = { ...structuredClone(state!.defaults.site), type: 'proxy', domains: [domain], targets: [`localhost:${port}`], scheme: tls ? 'https' : 'http' }
    if (!(await run('save-container', async () => (saved = await api.createSite({ site })), { done: t('已新增{domain}', domain) }))) return
    await refresh()
    navigate(`/site/${saved!.id}`, { replace: true })
  }
  return (
    <>
      <title>{`${short} - DevDomain`}</title>
      <Head
        title={<DomainTitle item={item} url={domain && item.url} />}
        below={
          <>
            <p className="status" data-tone={item.tone}>
              <Dot tone={item.tone} />
              <span>{item.text}</span>
            </p>
            {domain && <ShareMark item={item} />}
          </>
        }
      >
        {domain && !item.wrong && (
          <>
            {item.tone !== 'paused' && (
              <OpenButton url={item.url} tone={item.tone === 'on' ? 'fill' : 'plain'}>
                <ExternalLink />
                {t('開啟')}
              </OpenButton>
            )}
            <Button onClick={() => setSharing(true)}>
              <Smartphone />
              {t('手機預覽')}
            </Button>
            <Button busy={isBusy('save-container')} onClick={() => void save()}>
              {!isBusy('save-container') && <BookmarkPlus />}
              {t('存成網域')}
            </Button>
          </>
        )}
        <CrateActions need={{ engine: container.engine, name: container.name, file: '', project: '', service: '' }} state={container.running ? 'running' : 'stopped'} />
        {sharing && <ShareDialog item={item} onClose={() => setSharing(false)} />}
      </Head>
      <Tabs label={item.domain} items={containerTabs.filter((tab) => tab === 'status' || domain).map((tab) => ({ to: tabPath(item, tab), title: titles()[tab], current: tab === open }))} />
      <div className="body" key={open}>
        {open === 'status' && (
          <>
            {note && note !== item.text && <p>{note}</p>}
            <dl className="facts">
              {facts(item, container)
                .filter(([, value]) => value)
                .map(([name, value]) => (
                  <div key={name}>
                    <dt>{name}</dt>
                    <dd>{value}</dd>
                  </div>
                ))}
            </dl>
          </>
        )}
        {open === 'requests' && (
          <>
            <Recent scope={{ items: [item] }} of={item.key} />
            <Requests scope={{ items: [item] }} of={item.key} />
          </>
        )}
        {open === 'bench' && <Bench scope={{ items: [item] }} />}
      </div>
    </>
  )
}
