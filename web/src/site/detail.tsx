import { BookmarkPlus, Copy, ExternalLink } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useCopy, useEdit } from '../hooks'
import { type Item, serverStatus, shortName } from '../lib/items'
import { type Tab, tabPath } from '../lib/places'
import { currentCopy, mainServer } from '../lib/projects'
import { useApp } from '../state'
import { Button, IconButton, OpenButton, Segmented } from '../ui/controls'
import { Dot, Head, Tabs } from '../ui/page'
import { Forget, ItemMenu, useKeep } from './item-menu'
import { ServerLog } from './log'
import { OnOff, Power } from './power'
import { ProjectForm } from './project-form'
import { Requests } from './requests'
import { SiteForm } from './site-form'
import { StatusTab } from './status'

/** 標題下面那一行：現在怎樣、用的是哪一份、啟動途中的最新一行 log。 */
function StatusLine({ item }: { item: Item }) {
  const now = item.project && currentCopy(item.project)
  const line = now?.servers.find((s) => s.line)?.line
  const several = (item.project?.folders.length ?? 0) > 1 || (item.project?.copies.length ?? 0) > 1
  const name = item.site?.name || item.project?.title
  return (
    <p className="status" data-tone={item.tone}>
      <Dot tone={item.tone} />
      <span>{item.text}</span>
      {now && several && <span className="status-copy">{now.branch && now.branch !== now.title ? `${now.title}（${now.branch}）` : now.title}</span>}
      {name && <span className="status-copy">{name}</span>}
      {line && <code>{line}</code>}
    </p>
  )
}

function SettingsTab({ item }: { item: Item }) {
  const { isBusy } = useApp()
  const { site, project } = item
  const edit = useEdit()
  const [part, setPart] = useState<'site' | 'project'>(edit ? 'project' : 'site')
  useEffect(() => {
    if (edit) setPart('project')
  }, [edit])
  const keep = useKeep(project)
  if (!site)
    return (
      <>
        <ProjectForm project={project!} />
        <section>
          <h2>路徑規則、標頭、密碼</h2>
          <p>存成自己新增的就能設定。啟動、停止、切換分支照舊。</p>
          <Button busy={isBusy(`project:${project!.id}`)} onClick={keep}>
            <BookmarkPlus />
            存成自己新增的
          </Button>
        </section>
      </>
    )
  if (!project) return <SiteForm site={site} />
  return (
    <>
      <Segmented
        label="要改哪一部分"
        value={part}
        options={[
          ['site', '網域'],
          ['project', '專案'],
        ]}
        onChange={setPart}
      />
      {part === 'site' ? <SiteForm site={site} /> : <ProjectForm project={project} />}
    </>
  )
}

const titles: Record<Tab, string> = { status: '狀態', log: 'log', requests: '連線', settings: '設定' }

/** 選到的那一個網域或專案，全部的資訊都在這裡。 */
export function Detail({ item, tab }: { item: Item; tab: Tab }) {
  const copy = useCopy()
  const [forgetting, setForgetting] = useState(false)
  const { project } = item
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
        below={<StatusLine item={item} />}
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
        {shown === 'status' && <StatusTab item={item} onForget={() => setForgetting(true)} />}
        {shown === 'log' && <ServerLog project={project!} />}
        {shown === 'requests' && <Requests item={item} />}
        {shown === 'settings' && <SettingsTab item={item} />}
      </div>
      {forgetting && project && <Forget project={project} onClose={() => setForgetting(false)} />}
    </>
  )
}
