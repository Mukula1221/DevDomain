import { Plus } from 'lucide-react'
import type { Group } from '../lib/groups'
import { type Item, launchPort, shortName } from '../lib/items'
import { tabPath } from '../lib/places'
import { Link } from '../router'
import { ItemMenu } from '../site/item-menu'
import { QuickPower } from '../site/power'
import { useApp } from '../state'
import { Dot, Empty, Head } from '../ui/page'

/** 只寫最想知道的，其他的點進去看。整張卡都能點，按鈕除外。 */
function Card({ group: { item, domains } }: { group: Group }) {
  const { name } = item.project!
  return (
    <li>
      <Dot tone={item.tone} />
      <div className="card-text">
        <Link to={item.path} className="card-name">
          {name}
        </Link>
        <small>{domains.length > 1 ? `${domains.length} 個網域` : item.domain}</small>
      </div>
      <small>{item.text}</small>
      <div className="idle-actions">
        <QuickPower item={item} name={name} />
        <ItemMenu item={item} name={name} settings />
      </div>
    </li>
  )
}

/** 接到這台電腦的一個 port，但是還不知道是哪個專案的網域。 */
function Unset({ item, port }: { item: Item; port: number }) {
  const name = shortName(item.domain)
  return (
    <li>
      <Dot tone={item.tone} />
      <Link to={item.path} className="idle-name">
        {name}
      </Link>
      <small>{port}</small>
      <Link className="btn btn-quiet btn-small" to={tabPath(item, 'settings')}>
        設定啟動方式
      </Link>
      <div className="idle-actions">
        <ItemMenu item={item} name={name} />
      </div>
    </li>
  )
}

/** 全部的專案，一個一張卡。 */
export function ProjectsPage() {
  const { state, groups, loose } = useApp()
  const unset = loose.map((item) => ({ item, port: launchPort(item.site!, state!.host) })).filter((x) => x.port > 0)
  return (
    <>
      <title>專案 - DevDomain</title>
      <Head title="專案">
        <Link to="/new" className="btn btn-plain">
          <Plus />
          新增專案
        </Link>
      </Head>
      <div className="body">
        {groups.length === 0 && <Empty>{state!.host.online ? '還沒有專案。把開發伺服器開起來就會自己出現，也可以選資料夾新增。' : '背景程式恢復之後就看得到專案，設定都還在。'}</Empty>}
        {groups.length > 0 && (
          <ul className="cards">
            {groups.map((group) => (
              <Card key={group.item.key} group={group} />
            ))}
          </ul>
        )}
        {unset.length > 0 && (
          <section>
            <h2>還沒設定啟動方式的</h2>
            <ul className="idle">
              {unset.map((x) => (
                <Unset key={x.item.key} {...x} />
              ))}
            </ul>
          </section>
        )}
      </div>
    </>
  )
}
