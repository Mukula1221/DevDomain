import { Ellipsis, ExternalLink, Play, ScrollText, Settings, Trash2 } from 'lucide-react'
import type { Group } from '../lib/groups'
import { serverStatus } from '../lib/items'
import { type Tab, tabPath, tabs } from '../lib/places'
import { after, before, narrow, runningServer, serverTitle } from '../lib/projects'
import type { ProjectServer } from '../lib/types'
import { Link, navigate } from '../router'
import { Button, OpenButton } from '../ui/controls'
import { Menu } from '../ui/overlay'
import { Dot, Head, Tabs } from '../ui/page'
import { Copies } from './copies'
import { StatusLine, titles } from './detail'
import { ItemMenu } from './item-menu'
import { ServerLog } from './log'
import { OnOff, Power, StopCopy, usePower } from './power'
import { ProjectForm } from './project-form'
import { useRemove } from './remove'
import { Requests } from './requests'
import { DomainMap, FailureNote, Notes, Recent } from './status'

interface ServerRowProps {
  group: Group
  server: ProjectServer
}

/** 專案裡的一個伺服器：怎麼啟動、開在哪裡，可以只開關這一個。 */
function ServerRow({ group, server }: ServerRowProps) {
  const { item } = group
  const project = item.project!
  const page = item.path
  const one = narrow(project, [server.path])
  const { start, blocked, busy } = usePower(one)
  const { ask, dialog } = useRemove(item, server)
  const title = serverTitle(project, server)
  const { tone, text } = serverStatus(project, server)
  const command = server.command || project.guesses[server.path]
  const at = one.copies.find((c) => c.key === one.now) ?? one.copies.find((c) => c.key === 'main')
  return (
    <li>
      <Dot tone={tone} />
      <div className="server-name">
        <b>{title}</b>
        {server.path !== title && server.path !== '.' && <small>{server.path}</small>}
      </div>
      {command ? <code title={command}>{command}</code> : <Link to={`${page}/settings?edit=command`}>填啟動指令</Link>}
      <span className="server-port">{runningServer(project, server.path)?.ports.join('、') || server.port}</span>
      <span className="state" data-tone={tone}>
        {text}
      </span>
      <div className="copy-actions">
        {at ? (
          <StopCopy project={one} copy={at} name={title} />
        ) : (
          one.missing.length > 0 &&
          item.tone !== 'paused' &&
          command && (
            <Button className="btn-small" aria-label={`啟動${after(title)}`} busy={busy} disabled={blocked} onClick={() => start()}>
              {!busy && <Play />}
              啟動
            </Button>
          )
        )}
        <Menu
          label={`${before(title)}的更多操作`}
          items={[
            [
              { label: '看 log', icon: <ScrollText />, run: () => navigate(`${page}/log?${new URLSearchParams({ server: server.path })}`) },
              { label: '設定', icon: <Settings />, run: () => navigate(`${page}/settings`) },
            ],
            project.servers.length > 1 ? [{ label: '刪除', icon: <Trash2 />, danger: true, run: ask }] : [],
          ]}
        >
          <Ellipsis />
        </Menu>
        {dialog}
      </div>
    </li>
  )
}

function Status({ group }: { group: Group }) {
  const { item, domains } = group
  const project = item.project!
  return (
    <>
      {project.failures.map((f) => (
        <FailureNote key={f.job} item={item} project={project} failure={f} />
      ))}
      <Notes item={item} project={project} />
      <section>
        <h2>
          網域
          <Link to={`/new?project=${project.id}`}>新增網域</Link>
        </h2>
        <DomainMap items={domains} settings />
      </section>
      <section className="servers">
        <h2>
          伺服器
          <Link to={`/new?add=${project.id}`}>新增伺服器</Link>
        </h2>
        <ul>
          {project.servers.map((s) => (
            <ServerRow key={s.path} group={group} server={s} />
          ))}
        </ul>
      </section>
      {(project.folders.length > 1 || project.copies.length > 1) && <Copies project={project} />}
      <Recent items={domains} page={item} />
    </>
  )
}

/** 整個專案：資料夾在哪裡、有哪些網域和伺服器、每個分支。 */
export function ProjectDetail({ group, tab }: { group: Group; tab: Tab }) {
  const { item, domains } = group
  const project = item.project!
  const [folder] = project.folders
  return (
    <>
      <title>{`${project.name} - DevDomain`}</title>
      <Head
        title={<span className="domain">{project.name}</span>}
        below={
          <StatusLine item={item}>
            {project.folders.length === 1 && folder!.branch && <span className="status-copy">{folder!.branch}</span>}
            <span className="status-copy status-folder" title={project.folder}>
              <code>{project.folder}</code>
            </span>
          </StatusLine>
        }
      >
        <OpenButton url={item.url} tone={item.tone === 'on' ? 'fill' : 'plain'}>
          <ExternalLink />
          打開
        </OpenButton>
        {item.tone !== 'paused' && <Power project={project} />}
        <OnOff item={item} sites={domains.flatMap((d) => d.site ?? [])} />
        <ItemMenu item={item} name={project.name} />
      </Head>
      <Tabs label={project.name} items={tabs.map((t) => ({ to: tabPath(item, t), title: titles[t], current: t === tab }))} />
      <div className="body" key={`${item.key}/${tab}`}>
        {tab === 'status' && <Status group={group} />}
        {tab === 'log' && <ServerLog project={project} />}
        {tab === 'requests' && <Requests items={domains} />}
        {tab === 'settings' && <ProjectForm project={project} />}
      </div>
    </>
  )
}
