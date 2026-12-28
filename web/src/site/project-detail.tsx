import type { Group } from '../lib/groups'
import { type Tab, tabPath, tabs } from '../lib/places'
import { Dot, Head, Tabs } from '../ui/page'
import { Branches } from './branches'
import { ItemMenu } from './item-menu'
import { ServerLog } from './log'
import { OpenItem } from './power'
import { ProjectForm } from './project-form'
import { Requests } from './requests'
import { FailureNote, Notes } from './status'

export const titles: Record<Tab, string> = { status: '狀態', log: 'log', requests: '連線', settings: '設定' }

/** 整個專案：每個分支在不在跑、哪些網址會打開它、log 和設定。 */
export function ProjectDetail({ group, tab }: { group: Group; tab: Tab }) {
  const { item, domains } = group
  const project = item.project!
  return (
    <>
      <title>{`${project.name} - DevDomain`}</title>
      <Head
        title={<span className="domain">{project.name}</span>}
        below={
          <p className="status">
            {item.tone === 'paused' && (
              <>
                <Dot tone="paused" />
                <span>{item.text}</span>
              </>
            )}
            <code>{project.folder}</code>
          </p>
        }
      >
        <OpenItem item={item} name={project.name} sites={domains.flatMap((d) => d.site ?? [])} />
        <ItemMenu item={item} name={project.name} />
      </Head>
      <Tabs label={project.name} items={tabs.map((t) => ({ to: tabPath(item, t), title: titles[t], current: t === tab }))} />
      <div className="body" key={`${item.key}/${tab}`}>
        {tab === 'status' && (
          <>
            {project.failures.map((f) => (
              <FailureNote key={f.job} item={item} project={project} failure={f} />
            ))}
            <Notes item={item} project={project} />
            <Branches group={group} />
          </>
        )}
        {tab === 'log' && <ServerLog project={project} />}
        {tab === 'requests' && <Requests items={domains} />}
        {tab === 'settings' && <ProjectForm group={group} />}
      </div>
    </>
  )
}
