import { type Item, serverStatus, shortName } from '../lib/items'
import { type DomainTab, domainTabs, tabPath } from '../lib/places'
import { mainServer } from '../lib/projects'
import type { Scope } from '../lib/scope'
import { splits } from '../lib/targets'
import { Dot, Head, Tabs } from '../ui/page'
import { Bench } from './bench'
import { CaptureButton } from './capture-bar'
import { SiteCrates } from './crates'
import { DomainTitle } from './domain-title'
import { ActiveFilters } from './filter-fields'
import { ItemMenu } from './item-menu'
import { OpenItem } from './power'
import { titles } from './project-detail'
import { Recent } from './recent'
import { Requests } from './requests'
import { ShareMark } from './share'
import { DomainForm, DomainTools } from './site-form'
import { DomainNotes } from './status'
import { ProjectTag } from './tags'
import { Targets } from './targets'

/** 一個網域：接到哪裡，和誰打開過。伺服器怎麼啟動、每個分支在不在跑，都在專案裡面。 */
export function Detail({ item, tab }: { item: Item; tab: DomainTab }) {
  const { site, project } = item
  const several = site !== undefined && splits(site).length > 0
  const open = tab === 'targets' && !several ? 'settings' : tab
  const short = shortName(item.domain)
  const main = project && mainServer(project)
  const scope: Scope = item.derived ? { host: item.domain } : { items: [item] }
  const of = item.derived ? item.domain : item.key
  return (
    <>
      <title>{`${short} - DevDomain`}</title>
      <Head
        title={<DomainTitle item={item} />}
        note={site?.name}
        below={
          <>
            <p className="status" data-tone={item.tone}>
              <Dot tone={item.tone} />
              <span>{item.text}</span>
              {project && <ProjectTag id={project.id} name={project.name} />}
            </p>
            {!item.derived && <ShareMark item={item} />}
            <ActiveFilters items={[item]} />
          </>
        }
      >
        <OpenItem item={item} name={short} up={main ? serverStatus(project, main).tone === 'on' : undefined} />
        {!item.derived && <ItemMenu item={item} />}
      </Head>
      <Tabs label={item.domain} items={domainTabs.filter((tab) => tab !== 'targets' || several).map((tab) => ({ to: tabPath(item, tab), title: titles()[tab], current: tab === open }))} />
      <div className="body" key={`${item.key}/${open}`}>
        {open === 'settings' && (
          <>
            <DomainNotes item={item} />
            {site && <SiteCrates site={site} />}
            <DomainForm item={item} />
          </>
        )}
        {open === 'targets' && <Targets site={site!} />}
        {open === 'requests' && (
          <>
            <Recent scope={scope} of={of} />
            <Requests scope={scope} of={of} record={item.derived ? undefined : <CaptureButton items={[item]} />} />
          </>
        )}
        {open === 'bench' && <Bench scope={scope} />}
        {open === 'try' && <DomainTools item={item} />}
      </div>
    </>
  )
}
