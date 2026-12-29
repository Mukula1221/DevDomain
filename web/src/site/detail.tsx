import { Copy } from 'lucide-react'
import { useCopy } from '../hooks'
import { type Item, serverStatus, shortName } from '../lib/items'
import { t } from '../lib/lang'
import { type DomainTab, domainTabs, tabPath } from '../lib/places'
import { mainServer } from '../lib/projects'
import { Link } from '../router'
import { IconButton } from '../ui/controls'
import { Dot, Head, Tabs } from '../ui/page'
import { ItemMenu } from './item-menu'
import { OpenItem } from './power'
import { titles } from './project-detail'
import { Recent } from './recent'
import { Requests } from './requests'
import { DomainForm } from './site-form'
import { DomainNotes } from './status'

/** 一個網域：接到哪裡，和誰打開過。伺服器怎麼啟動、每個分支在不在跑，都在專案裡面。 */
export function Detail({ item, tab: open }: { item: Item; tab: DomainTab }) {
  const copy = useCopy()
  const { site, project } = item
  const short = shortName(item.domain)
  const main = project && mainServer(project)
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
            <IconButton label={t('複製網址')} onClick={() => copy(item.url, t('已複製網址'))}>
              <Copy />
            </IconButton>
          </>
        }
        below={
          <p className="status" data-tone={item.tone}>
            <Dot tone={item.tone} />
            <span>{item.text}</span>
            {site?.name && <span className="status-copy">{site.name}</span>}
            {project && (
              <Link className="status-copy" to={`/project/${project.id}`}>
                {t('專案{name}', project.name)}
              </Link>
            )}
          </p>
        }
      >
        <OpenItem item={item} name={short} up={main ? serverStatus(project, main).tone === 'on' : undefined} />
        <ItemMenu item={item} />
      </Head>
      <Tabs label={item.domain} items={domainTabs.map((tab) => ({ to: tabPath(item, tab), title: titles()[tab], current: tab === open }))} />
      <div className="body" key={`${item.key}/${open}`}>
        {open === 'settings' && (
          <>
            <DomainNotes item={item} />
            <DomainForm item={item} />
          </>
        )}
        {open === 'requests' && (
          <>
            <Recent scope={{ items: [item] }} of={item.key} />
            <Requests scope={{ items: [item] }} of={item.key} />
          </>
        )}
      </div>
    </>
  )
}
