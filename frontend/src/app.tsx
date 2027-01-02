import { useEffect, useMemo, useRef, useState } from 'react'
import { Banners } from './banners'
import { currentOS } from './lib/browser'
import { checkAll } from './lib/checks'
import type { Group } from './lib/groups'
import { allOf, type Item, serverPage } from './lib/items'
import { t, useLang } from './lib/lang'
import { itemAt, movedTo, parsePlace, type Place, tabPath } from './lib/places'
import { onAsk } from './lib/route'
import type { AppState } from './lib/types'
import { ContainersPage } from './pages/containers'
import { GroupPage } from './pages/group'
import { HelpPage } from './pages/help'
import { Login } from './pages/login'
import { LogsPage } from './pages/logs'
import { MailPage } from './pages/mail'
import { NewPage, StrayPage } from './pages/new'
import { OverviewPage } from './pages/overview'
import { PortsPage } from './pages/ports'
import { SettingsPage } from './pages/settings'
import { Welcome } from './pages/welcome'
import { Link, navigate, usePath, useSearch } from './router'
import { Sidebar } from './sidebar'
import { ContainerPage } from './site/container'
import { Detail } from './site/detail'
import { ProjectDetail } from './site/project-detail'
import { useApp } from './state'
import { Discard, Toasts } from './ui/overlay'
import { Empty, Head, Loading } from './ui/page'

/** 右邊要打開哪一列。記住剛才的，編號換了才找得到。 */
function useOpenItem(place: Place, items: Item[], own: Item[], state: AppState | null): Item | undefined {
  const before = useRef<string | null>(null)
  const item = (place.page === 'auto' && state && serverPage(place.id, state, own)) || itemAt(place, items, before.current)
  const key = item?.key
  useEffect(() => {
    if (key) before.current = key
  }, [key])
  return item
}

/** empty 是一個網域都還沒有。 */
function Page({ place, item, group, empty }: { place: Place; item: Item | undefined; group: Group | undefined; empty: boolean }) {
  const { host } = useApp().state!
  const ofProject = place.page === 'project' || place.page === 'auto'
  const ofGroup = place.page === 'group'
  const ofContainer = place.page === 'container'
  const lost = (ofProject || ofContainer || ofGroup) && host.enabled && !host.online // 背景程式停了，專案還在
  switch (place.page) {
    case 'new':
      return <NewPage />
    case 'server':
      return <StrayPage port={place.port} key={place.port} />
    case 'logs':
      return <LogsPage view={place.view} />
    case 'settings':
      return <SettingsPage section={place.section} />
    case 'help':
      return <HelpPage topic={place.topic} />
    case 'containers':
      return <ContainersPage id={place.id} />
    case 'ports':
      return <PortsPage id={place.id} tab={place.tab} />
    case 'mail':
      return <MailPage id={place.id} />
    case 'home':
    case 'overview':
      return empty ? <Welcome /> : <OverviewPage />
    case 'project':
      if (group) return <ProjectDetail key={group.item.key} group={group} tab={place.tab} />
      break
    case 'group': {
      const team = host.state?.groups.find((g) => g.id === place.id)
      if (team) return <GroupPage key={team.id} group={team} tab={place.tab} />
      break
    }
    case 'container':
      if (item) return <ContainerPage key={item.key} item={item} tab={place.tab} />
      break
    case 'site':
    case 'auto':
      if (item) return <Detail key={item.key} item={item} tab={place.tab} />
  }
  return (
    <>
      <title>DevDomain</title>
      <Head title={ofContainer ? t('找不到這個 container') : ofGroup && !lost ? t('找不到這個群組') : lost && ofGroup ? t('無法讀取這個群組') : lost ? t('無法讀取這個專案') : ofProject ? t('找不到這個專案') : t('找不到這個網域')} />
      <div className="body">
        <Empty>
          {lost ? t('背景程式恢復執行後會重新顯示，設定不受影響。') : t('可能已刪除。')}
          <Link className="btn btn-plain" to="/">{t('回到總覽')}</Link>
        </Empty>
      </div>
    </>
  )
}

/** 有還沒存的修改時，點選單或按上一頁會先問。 */
function LeaveGuard() {
  const [leave, setLeave] = useState<(() => void) | null>(null)
  useEffect(() => onAsk((go) => setLeave(() => go)), [])
  if (!leave) return null
  const stay = () => setLeave(null)
  return <Discard onStay={stay} onLeave={() => (stay(), leave())} />
}

export function App() {
  useLang() // 換語言時從這裡開始整個重畫
  const path = usePath()
  const search = useSearch()
  const { state, own, auto, boxes, groups, trusted, locked } = useApp()
  const items = useMemo(() => allOf({ own, auto, boxes }), [own, auto, boxes])
  const place = useMemo(() => parsePlace(path), [path])
  const item = useOpenItem(place, items, own, state)
  const group = place.page === 'project' ? groups.find((g) => g.item.path === `/project/${place.id}`) : undefined
  const here = item && 'tab' in place && place.page !== 'ports' && place.page !== 'group' ? tabPath(item, place.tab) : path
  const moved = state && (movedTo(path, search, items) ?? (here === path ? null : here + search))
  useEffect(() => {
    if (moved) navigate(moved, { replace: true, same: true })
  }, [moved])
  const empty = items.length === 0
  const first = place.page === 'home' || place.page === 'overview'
  const problems = state ? checkAll(state, trusted, currentOS()).filter((c) => c.tone === 'bad').length : 0
  if (locked !== null && !state) return <Login over={false} />
  return (
    <div className="app" data-page={first && empty ? 'welcome' : place.page} data-locked={locked !== null || undefined}>
      <a className="skip" href="#main">
        {t('跳到內容')}
      </a>
      <Sidebar currentPath={item?.derived ? `/project/${item.project!.id}` : ((group?.item ?? item)?.path ?? path)} page={place.page} problems={problems} />
      <main id="main" tabIndex={-1}>
        <Banners cert={item !== undefined || group !== undefined || place.page === 'new' || (first && !empty)} />
        {state ? <Page place={place} item={item} group={group} empty={empty} /> : <Loading />}
      </main>
      <Toasts />
      <LeaveGuard />
      {locked !== null && <Login over />}
    </div>
  )
}
