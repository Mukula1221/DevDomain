import { useEffect, useMemo, useRef, useState } from 'react'
import { Banners } from './banners'
import { currentOS } from './lib/browser'
import { checkAll } from './lib/checks'
import type { Item } from './lib/items'
import { itemAt, movedTo, parsePlace, type Place, tabPath } from './lib/places'
import { onAsk } from './lib/route'
import { HelpPage } from './pages/help'
import { LogsPage } from './pages/logs'
import { NewPage, StrayPage } from './pages/new'
import { SettingsPage } from './pages/settings'
import { Welcome } from './pages/welcome'
import { Link, navigate, usePath, useSearch } from './router'
import { Sidebar } from './sidebar'
import { Detail } from './site/detail'
import { useApp } from './state'
import { Discard, Toasts } from './ui/overlay'
import { Empty, Head, Loading } from './ui/page'

const LAST = 'devdomain-last'

/** 右邊要打開哪一列。首頁打開上次看的，只記在這個瀏覽器裡，不用存到後端。 */
function useOpenItem(place: Place, items: Item[]): Item | undefined {
  const before = useRef<string | null>(null)
  const item = place.page === 'home' ? (items.find((i) => i.key === localStorage.getItem(LAST)) ?? items[0]) : itemAt(place, items, before.current)
  const key = item?.key
  useEffect(() => {
    if (!key) return
    before.current = key
    localStorage.setItem(LAST, key)
  }, [key])
  return item
}

function Page({ place, item }: { place: Place; item: Item | undefined }) {
  const { host } = useApp().state!
  const lost = place.page === 'project' && host.enabled && !host.online // 背景程式停了，專案還在
  switch (place.page) {
    case 'new':
      return <NewPage />
    case 'server':
      return <StrayPage port={place.port} key={place.port} />
    case 'logs':
      return <LogsPage />
    case 'settings':
      return <SettingsPage section={place.section} />
    case 'help':
      return <HelpPage />
    case 'home':
      return item ? <Detail key={item.key} item={item} tab="overview" /> : <Welcome />
  }
  if (item) return <Detail key={item.key} item={item} tab={place.tab} />
  return (
    <>
      <title>DevDomain</title>
      <Head title={lost ? '現在看不到這個專案' : '找不到這個網域'} />
      <div className="body">
        <Empty>
          {lost ? '背景程式恢復之後就會回來，設定都還在。' : '可能已經刪除了。'}
          <Link to="/">回到網域</Link>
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
  const path = usePath()
  const search = useSearch()
  const { state, own, auto, trusted } = useApp()
  const items = useMemo(() => [...own, ...auto], [own, auto])
  const place = useMemo(() => parsePlace(path), [path])
  const item = useOpenItem(place, items)
  const here = item && 'tab' in place ? tabPath(item, place.tab) : path
  const moved = state && (movedTo(path, search, items) ?? (here === path ? null : here + search))
  useEffect(() => {
    if (moved) navigate(moved, { replace: true, same: true })
  }, [moved])
  const problems = state ? checkAll(state, trusted, currentOS()).filter((c) => c.tone === 'bad').length : 0
  return (
    <div className="app" data-page={place.page === 'home' && !item ? 'welcome' : place.page}>
      <a className="skip" href="#main">
        跳到內容
      </a>
      <Sidebar currentPath={item?.path ?? path} page={place.page} problems={problems} />
      <main id="main" tabIndex={-1}>
        <Banners cert={item !== undefined || place.page === 'new'} />
        {state ? <Page place={place} item={item} /> : <Loading />}
      </main>
      <Toasts />
      <LeaveGuard />
    </div>
  )
}
