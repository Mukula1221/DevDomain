import type { Group } from '../lib/groups'
import { t } from '../lib/lang'
import { type DomainTab, type Tab, tabPath, tabs } from '../lib/places'
import { Dot, Head, Tabs } from '../ui/page'
import { Bench } from './bench'
import { Branches } from './branches'
import { CaptureButton } from './capture-bar'
import { DomainCards } from './domain-cards'
import { ActiveFilters } from './filter-fields'
import { Together } from './groups'
import { ItemMenu } from './item-menu'
import { Kind } from './kind'
import { ServerLog } from './log'
import { OpenItem } from './power'
import { ProjectForm } from './project-form'
import { Recent } from './recent'
import { Requests } from './requests'
import { ShareMark } from './share'
import { FailureNote, Notes } from './status'

export const titles = (): Record<Tab | DomainTab, string> => ({ status: t('狀態'), log: t('log｜分頁的名稱'), targets: t('目標'), requests: t('連線'), bench: t('壓力測試'), try: t('模擬｜分頁的名稱'), settings: t('設定') })

/** 整個專案：每個分支在不在跑、哪些網址會打開它、log 和設定。 */
export function ProjectDetail({ group, tab: open }: { group: Group; tab: Tab }) {
  const { item, domains } = group
  const project = item.project!
  const of = domains.length > 1 ? item.key : domains[0]!.key // 只有一個網域時，選單上沒有整個專案的
  return (
    <>
      <title>{`${project.name} - DevDomain`}</title>
      <Head
        title={
          <>
            <Kind of="project" />
            <span className="domain">{project.name}</span>
          </>
        }
        note={project.note}
        below={
          <>
            <p className="status">
              {item.tone === 'paused' && (
                <>
                  <Dot tone="paused" />
                  <span>{item.text}</span>
                </>
              )}
              <code>{project.folder}</code>
            </p>
            <ShareMark item={item} />
            <ActiveFilters items={domains} />
          </>
        }
      >
        <OpenItem item={item} name={project.name} sites={domains.flatMap((d) => d.site ?? [])} />
        <ItemMenu item={item} name={project.name} />
      </Head>
      <Tabs label={project.name} items={tabs.map((tab) => ({ to: tabPath(item, tab), title: titles()[tab], current: tab === open }))} />
      <div className="body" key={`${item.key}/${open}`}>
        {open === 'status' && (
          <>
            {project.failures.map((f) => (
              <FailureNote key={f.job} item={item} project={project} failure={f} />
            ))}
            <Notes item={item} project={project} />
            <Together project={project} />
            <Branches group={group} />
            <DomainCards project={project} domains={domains} />
          </>
        )}
        {open === 'log' && <ServerLog project={project} />}
        {open === 'requests' && (
          <>
            <Recent scope={{ items: domains }} of={of} />
            <Requests scope={{ items: domains }} of={of} record={<CaptureButton items={domains} />} />
          </>
        )}
        {open === 'bench' && <Bench scope={{ items: domains }} />}
        {open === 'settings' && <ProjectForm group={group} />}
      </div>
    </>
  )
}
