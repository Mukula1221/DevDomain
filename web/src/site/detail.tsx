import { Copy, ExternalLink } from 'lucide-react'
import type { ReactNode } from 'react'
import { useCopy } from '../hooks'
import { type Item, serverStatus, shortName } from '../lib/items'
import { type Tab, tabPath } from '../lib/places'
import { currentCopy, mainServer } from '../lib/projects'
import { Link } from '../router'
import { IconButton, OpenButton } from '../ui/controls'
import { Dot, Head, Tabs } from '../ui/page'
import { ItemMenu } from './item-menu'
import { ServerLog } from './log'
import { OnOff, Power } from './power'
import { Requests } from './requests'
import { DomainForm } from './site-form'
import { StatusTab } from './status'

/** 標題下面那一行：現在怎樣、用的是哪一份、啟動途中的最新一行 log。 */
export function StatusLine({ item, children }: { item: Item; children?: ReactNode }) {
  const now = item.project && currentCopy(item.project)
  const line = now?.servers.find((s) => s.line)?.line
  const several = (item.project?.folders.length ?? 0) > 1 || (item.project?.copies.length ?? 0) > 1
  return (
    <p className="status" data-tone={item.tone}>
      <Dot tone={item.tone} />
      <span>{item.text}</span>
      {now && several && <span className="status-copy">{now.branch && now.branch !== now.title ? `${now.title}（${now.branch}）` : now.title}</span>}
      {children}
      {line && <code>{line}</code>}
    </p>
  )
}

export const titles: Record<Tab, string> = { status: '狀態', log: 'log', requests: '連線', settings: '設定' }

/** 選到的那一個網域，全部的資訊都在這裡。 */
export function Detail({ item, tab }: { item: Item; tab: Tab }) {
  const copy = useCopy()
  const { site, project } = item
  const list = (project ? ['status', 'log', 'requests', 'settings'] : ['status', 'requests', 'settings']) as Tab[]
  const shown = list.includes(tab) ? tab : 'status'
  const short = shortName(item.domain)
  const main = project && mainServer(project)
  const working = item.tone !== 'paused' && (!main || serverStatus(project, main).tone === 'on')
  return (
    <>
      <title>{`${short} - DevDomain`}</title>
      <Head
        title={
          <>
            <span className="domain">
              {short}
              {short !== item.domain && <small>.localhost</small>}
            </span>
            <IconButton label="複製網址" onClick={() => copy(item.url, '已複製網址')}>
              <Copy />
            </IconButton>
          </>
        }
        below={
          <StatusLine item={item}>
            {site?.name && <span className="status-copy">{site.name}</span>}
            {project && (
              <Link className="status-copy" to={`/project/${project.id}`}>
                專案 {project.name}
              </Link>
            )}
          </StatusLine>
        }
      >
        <OpenButton url={item.url} tone={working ? 'fill' : 'plain'}>
          <ExternalLink />
          打開
        </OpenButton>
        {project && item.tone !== 'paused' && <Power project={project} />}
        <OnOff item={item} />
        <ItemMenu item={item} />
      </Head>
      <Tabs label={item.domain} items={list.map((t) => ({ to: tabPath(item, t), title: titles[t], current: t === shown }))} />
      <div className="body" key={`${item.key}/${shown}`}>
        {shown === 'status' && <StatusTab item={item} />}
        {shown === 'log' && <ServerLog project={project!} />}
        {shown === 'requests' && <Requests items={[item]} />}
        {shown === 'settings' && <DomainForm item={item} />}
      </div>
    </>
  )
}
