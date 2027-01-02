import { Activity, Cable, ChevronRight, CircleHelp, Container, FolderTree, LayoutDashboard, Mail, Palette, PanelLeftClose, PanelLeftOpen, Play, Plus, Power as PowerIcon, RotateCw, Search, Settings, Stethoscope } from 'lucide-react'
import { type CSSProperties, type DragEvent, type HTMLAttributes, type KeyboardEvent, type MouseEvent, type RefObject, useEffect, useEffectEvent, useRef, useState } from 'react'
import { useWide } from './hooks'
import { api } from './lib/api'
import { crateMatches } from './lib/bundles'
import { crateLink, whereIs } from './lib/crates'
import { troubled } from './lib/edge'
import { focusStill } from './lib/focus'
import { type Group, looseTitle, moved, orderOf } from './lib/groups'
import { type Item, matches, noteOf, shortName, type Stray } from './lib/items'
import { t } from './lib/lang'
import { groupStatus, statesOf } from './lib/project-groups'
import type { AppState, ProjectGroup } from './lib/types'
import { countRunning } from './lib/zones'
import { useRemembered } from './preferences'
import { Link, navigate } from './router'
import { useCrates } from './site/crates'
import { QuickGroup } from './site/group-power'
import { QuickPower, usePauseAll, useStopAll } from './site/power'
import { useApp } from './state'
import { Appearance } from './ui/appearance'
import { IconButton, PauseIcon } from './ui/controls'
import { Dialog, Menu } from './ui/overlay'
import { Brand, Dot, Slide } from './ui/page'

/** 整個服務現在怎樣，寫在左下角。 */
function headline(state: AppState | null, offline: boolean, active: number): { tone: Item['tone']; text: string } {
  if (offline) return { tone: 'bad', text: t('無法連線到 DevDomain') }
  if (!state) return { tone: 'moving', text: t('讀取中') }
  const { service, config } = state
  if (service.state === 'preparing') {
    const percent = service.total > 0 && `${Math.floor((service.done / service.total) * 100)}%`
    return { tone: 'moving', text: percent ? t('正在準備 Caddy：{percent}', percent) : t('正在準備 Caddy') }
  }
  if (service.state === 'starting') return { tone: 'moving', text: t('正在啟動') }
  if (service.state === 'restarting') return { tone: 'bad', text: t('Caddy 停止了，正在重試') }
  if (!config) return { tone: 'bad', text: t('無法讀取設定檔') }
  if (config.paused) return { tone: 'paused', text: t('已全部暫停') }
  return { tone: 'on', text: active > 0 ? t('{n}個執行中', active) : t('已就緒') }
}

/** 換位置時，每一列靠這個名稱對到原本在哪裡。 */
const rowName = (item: Item) => ({ '--row': `item-${item.key}` }) as CSSProperties

interface RowProps {
  item: Item
  name: string
  current: boolean
  /** 專案底下的網域。啟動和停止在專案那一列。 */
  inside?: boolean
  /** 圓點。專案底下只有一個網域時，狀態跟專案一樣，不用再畫一次。 */
  dot?: boolean
}

function Row({ item, name, current, inside, dot = true }: RowProps) {
  return (
    <div className="entry">
      <Link to={item.path} className="item" aria-current={current ? 'page' : undefined} title={noteOf(item) || undefined} draggable={false}>
        {dot && <Dot tone={item.tone} label={item.text} />}
        <span className="item-name">{name}</span>
        {!inside && item.hint && <small>{item.hint}</small>}
      </Link>
      {!inside && item.project && <QuickPower className="quick" item={item} />}
    </div>
  )
}

/** 可以拖拉換順序，專案和沒有專案的網域各排各的，first 是後面那一種從第幾個開始。鍵盤用「更多操作」的「往上移」「往下移」。
 * 回傳每一列要加的屬性，at 是第幾個，不能拖的是 -1。 */
function useSort(order: string[][], first: number, on: boolean) {
  const { run } = useApp()
  const [dragged, setDragged] = useState(-1)
  const [over, setOver] = useState(-1)
  return (at: number): HTMLAttributes<HTMLLIElement> & { 'data-over'?: true } => {
    if (!on || at < 0) return {}
    const fits = dragged >= 0 && dragged < first === at < first
    return {
      draggable: true,
      'data-over': (over === at && dragged !== at) || undefined,
      onDragStart: (e: DragEvent) => {
        e.dataTransfer.effectAllowed = 'move'
        setDragged(at)
      },
      onDragOver: (e: DragEvent) => {
        if (!fits) return
        e.preventDefault()
        setOver(at)
      },
      onDragLeave: () => setOver(-1),
      onDragEnd: () => (setDragged(-1), setOver(-1)),
      onDrop: (e: DragEvent) => {
        e.preventDefault()
        setOver(-1)
        if (fits && dragged !== at) void run('order', () => api.reorder(moved(order, dragged, at)))
      },
    }
  }
}

interface GroupRowProps {
  group: Group
  /** 要列出來的網域，搜尋時可能只有幾個。 */
  domains: Item[]
  folded: boolean
  onFold: (folded: boolean) => void
  currentPath: string
  sort: HTMLAttributes<HTMLLIElement>
}

/** 一個專案，下面是接到它的網域。 */
function GroupRow({ group: { item, domains: all }, domains, folded, onFold, currentPath, sort }: GroupRowProps) {
  const { name } = item.project!
  const inside = domains.some((d) => d.path === currentPath)
  return (
    <li className="group" style={rowName(item)} {...sort}>
      <button type="button" className="fold" aria-expanded={!folded} aria-label={t('{name}的網域', name)} onClick={() => onFold(!folded)}>
        <ChevronRight />
      </button>
      <Row item={item} name={name} current={item.path === currentPath || (folded && inside)} />
      <Slide open={!folded}>
        <ul>
          {domains.map((d) => (
            <li key={d.key} style={rowName(d)}>
              <Row item={d} name={d.domain} current={d.path === currentPath} dot={all.length > 1 || d.tone !== item.tone} inside />
            </li>
          ))}
        </ul>
      </Slide>
    </li>
  )
}

interface TeamRowProps {
  team: ProjectGroup
  folded: boolean
  onFold: (folded: boolean) => void
  currentPath: string
}

/** 一個群組，下面是裡面的專案。 */
function TeamRow({ team, folded, onFold, currentPath }: TeamRowProps) {
  const { state, groups } = useApp()
  const projects = state!.host.state!.projects
  const { tone, text } = groupStatus(team, projects)
  const inside = [...new Set(statesOf(team, projects).flat().flatMap((m) => (m.supply ? [] : m.project)))].flatMap((id) => groups.find((g) => g.item.project!.id === id)?.item ?? [])
  const path = `/group/${team.id}`
  return (
    <li className="group">
      {inside.length > 0 && (
        <button type="button" className="fold" aria-expanded={!folded} aria-label={t('{name}的專案', team.name)} onClick={() => onFold(!folded)}>
          <ChevronRight />
        </button>
      )}
      <div className="entry">
        <Link to={path} className="item" aria-current={currentPath === path || currentPath === `${path}/settings` ? 'page' : undefined} title={team.note || undefined} draggable={false}>
          <Dot tone={tone} label={text} />
          <span className="item-name">{team.name}</span>
        </Link>
        <QuickGroup group={team} />
      </div>
      <Slide open={!folded && inside.length > 0}>
        <ul>
          {inside.map((item) => (
            <li key={item.key}>
              <Row item={item} name={item.project!.name} current={false} inside />
            </li>
          ))}
        </ul>
      </Slide>
    </li>
  )
}

function StrayRow({ stray, current }: { stray: Stray; current: boolean }) {
  return (
    <Link to={stray.path} className="item" aria-current={current ? 'page' : undefined} title={stray.command}>
      <Dot tone="off" />
      <span className="item-name">localhost:{stray.port}</span>
      <small>{stray.command.split(' ')[0]}</small>
    </Link>
  )
}

/** 平常不在清單上，搜尋才找得到的。點了到它在的那一頁。 */
const Found = ({ to, on, name, note }: { to: string; on: boolean; name: string; note?: string }) => (
  <Link to={to} className="item">
    <Dot tone={on ? 'on' : 'off'} label={on ? t('執行中') : t('未執行')} />
    <span className="item-name">{name}</span>
    {note && <small>{note}</small>}
  </Link>
)

function StatusMenu() {
  const { state, groups, loose, boxes, offline, run, isBusy } = useApp()
  const { tone, text } = headline(state, offline, countRunning({ groups, loose, boxes }))
  const usable = !offline && state?.config != null && state.service.state === 'running'
  const stopAll = useStopAll()
  const pauseAll = usePauseAll()
  return (
    <>
      <Menu
        label={t('{what}，開啟選單', text)}
        className="status-btn"
        up
        align="start"
        items={[
          [
            { label: pauseAll.label, icon: pauseAll.paused ? <Play /> : <PauseIcon />, disabled: pauseAll.disabled || pauseAll.busy, run: pauseAll.flip },
            { label: t('重新啟動 Caddy'), icon: <RotateCw />, disabled: !usable || isBusy('restart'), run: () => void run('restart', () => api.service('restart'), { done: t('已重新啟動') }) },
          ],
          !stopAll.none ? [{ label: stopAll.label, icon: <PowerIcon />, disabled: stopAll.busy, run: stopAll.ask }] : [],
          [{ label: t('檢查環境'), icon: <Stethoscope />, run: () => navigate('/help') }],
        ]}
      >
        <Dot tone={tone} />
        <span role="status">{text}</span>
      </Menu>
      {stopAll.dialog}
    </>
  )
}

/** 按 / 或 Ctrl+K 直接搜尋。正在打字時不搶。 */
function useSearchKey(focus: () => void) {
  const onKey = useEffectEvent((e: globalThis.KeyboardEvent) => {
    const typing = (e.target as HTMLElement).closest('input, textarea, select, [contenteditable], dialog')
    const quick = (e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k'
    if (!quick && (e.key !== '/' || typing || e.ctrlKey || e.metaKey || e.altKey)) return
    if (document.querySelector('dialog[open]')) return
    e.preventDefault()
    focus()
  })
  useEffect(() => {
    document.addEventListener('keydown', onKey)
    return () => document.removeEventListener('keydown', onKey)
  }, [])
}

const pages = (local: boolean) => [
  ...(local ? [{ to: '/containers', title: t('Containers｜頁面的名稱'), icon: <Container /> }] : []),
  { to: '/ports', title: t('Port 轉送'), icon: <Cable /> },
  { to: '/mail', title: t('信件'), icon: <Mail /> },
  { to: '/logs', title: t('記錄'), icon: <Activity /> },
  { to: '/settings', title: t('設定'), icon: <Settings /> },
  { to: '/help', title: t('說明'), icon: <CircleHelp /> },
]

/** 開合的動畫要多久，跟 base.css 的 --turn 一樣，多留一點才不會切掉最後面。 */
const TURNING = 320

/** 收成窄窄一條。收合時清單平常看不到，按了才從旁邊浮出來，shown 是打開時游標要放在哪裡。 */
function useNarrow(root: RefObject<HTMLElement | null>) {
  const [remembered, remember] = useRemembered('side', '')
  const wide = useWide()
  const narrow = remembered !== '' && wide
  const [turning, setTurning] = useState(false)
  const [panel, setPanel] = useState<'search' | 'list' | null>(null)
  const shown = narrow ? panel : null
  // 只有按了才播，重新整理時直接是上次的樣子
  useEffect(() => {
    if (!turning) return
    const timer = window.setTimeout(() => setTurning(false), TURNING)
    return () => window.clearTimeout(timer)
  }, [turning, narrow])
  useEffect(() => {
    if (!shown) return
    const list = root.current?.querySelector('.side-list')
    const places = shown === 'search' ? ['input'] : ['.lists .item[aria-current]', '.lists .item', 'input'] // 照順序找，不是看誰在前面
    focusStill(places.map((at) => list?.querySelector<HTMLElement>(at)).find(Boolean))
    const outside = (e: PointerEvent) => {
      const at = e.target as Element
      if (!list?.contains(at) && !at.closest('[aria-controls="side-list"], dialog')) setPanel(null)
    }
    document.addEventListener('pointerdown', outside)
    return () => document.removeEventListener('pointerdown', outside)
  }, [shown, root])
  return {
    narrow, turning, shown,
    turn: () => {
      setPanel(null)
      setTurning(true)
      remember(remembered === '' ? 'narrow' : '')
    },
    /** 再按一次就關掉。 */
    toggle: (want: 'search' | 'list') => setPanel(shown === want ? null : want),
    /** back 是游標要回到打開它的那個圖示。 */
    close: (back = false) => {
      if (back) focusStill(root.current?.querySelector<HTMLElement>('.rail [aria-expanded="true"]'))
      setPanel(null)
    },
  }
}

interface SidebarProps {
  /** 現在在哪一列。 */
  currentPath: string
  page: string
  /** 說明頁有幾項要處理。 */
  problems: number
}

export function Sidebar({ currentPath, page, problems }: SidebarProps) {
  const { groups, loose, boxes, stray, state } = useApp()
  const [query, setQuery] = useState('')
  const [remembered, remember] = useRemembered('unfolded', '')
  const [openTeams, rememberTeams] = useRemembered('unfolded-groups', '')
  const [choosing, setChoosing] = useState(false)
  const search = useRef<HTMLInputElement>(null)
  const root = useRef<HTMLElement>(null)
  const { narrow, turning, shown, turn, toggle, close } = useNarrow(root)
  // 上次搜尋的字不留著，打開時看到的是全部
  const openList = (want: 'search' | 'list') => {
    if (!shown) setQuery('')
    toggle(want)
  }
  useSearchKey(() => (narrow && shown !== 'search' ? openList('search') : search.current?.select()))

  const words = query.trim().toLowerCase()
  const found = (i: Item) => !words || matches(i, words)
  // 專案對得上就列出全部的網域，不然只列對得上的
  const shownGroups = groups.map((group) => ({ group, domains: matches({ ...group.item, domain: '' }, words) ? group.domains : group.domains.filter(found) })).filter((g) => g.domains.length > 0)
  const shownLoose = loose.filter(found)
  const shownBoxes = boxes.filter(found)
  const shownStray = stray.filter((s) => !words || `localhost:${s.port} ${s.command}`.toLowerCase().includes(words))
  const { found: listed } = useCrates({ on: words !== '' && (state?.host.online ?? false) })
  const shownCrates = crateMatches(listed?.containers ?? [], boxes, words)
  const teams = state?.host.state?.groups ?? []
  const shownTeams = teams.filter((g) => g.name.toLowerCase().includes(words))
  const none = words !== '' && shownGroups.length + shownLoose.length + shownBoxes.length + shownStray.length + shownCrates.length + shownTeams.length === 0
  const unfolded = remembered.split(',')
  // 不在清單上的專案順便拿掉，記的東西才不會越來越多
  const unfold = (id: string, on: boolean) => remember(groups.map((g) => g.item.project!.id).filter((x) => (x === id ? on : unfolded.includes(x))).join())
  const unfoldTeam = (id: string, on: boolean) => rememberTeams(teams.map((g) => g.id).filter((x) => (x === id ? on : openTeams.split(',').includes(x))).join())
  const order = orderOf({ groups, loose })
  const sort = useSort(order, order.length - loose.length, words === '')
  const closed = state ? troubled(state.config?.forwards, state.edge) : 0
  const unread = state?.edge.state?.mail.unread ?? 0
  const placeOf = (items: Item[]) => order.findIndex((ids) => items.some((i) => i.site && ids.includes(i.site.id)))

  // 在搜尋和清單裡用上下鍵移動，Enter 打開
  const onKeyDown = (e: KeyboardEvent) => {
    if (e.nativeEvent.isComposing) return // 輸入法正在選字
    if (e.key === 'Escape' && query) return setQuery('')
    if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp') return
    const all = [search.current, ...(root.current?.querySelectorAll<HTMLElement>('.item:not([inert] *)') ?? [])] // 正在收起來的不算
    const next = all[all.indexOf(document.activeElement as HTMLInputElement) + (e.key === 'ArrowDown' ? 1 : -1)]
    if (!next) return
    e.preventDefault()
    focusStill(next)
  }

  const overview = groups.length + loose.length + boxes.length > 0 && (
    <Link to="/overview" title={narrow ? t('總覽') : undefined} aria-current={page === 'home' || page === 'overview' ? 'page' : undefined}>
      <LayoutDashboard />
      <span>{t('總覽')}</span>
    </Link>
  )
  // 點了項目就關掉。啟動、停止和展開專案的按鈕不是連結，不會關
  const onPick = (e: MouseEvent) => {
    if ((e.target as Element).closest('a')) close()
  }

  return (
    <aside className="side" ref={root} data-narrow={narrow || undefined} data-turning={turning || undefined}>
      <div className="side-top">
        <Link to="/" className="brand" title={narrow ? 'DevDomain' : undefined}>
          <Brand />
        </Link>
        <IconButton className="turn side-turn" label={narrow ? t('展開側邊欄') : t('收合側邊欄')} aria-expanded={!narrow} onClick={turn}>
          {narrow ? <PanelLeftOpen /> : <PanelLeftClose />}
        </IconButton>
        <Link to="/new" className="icon-btn side-new" title={t('新增')} aria-label={t('新增')} aria-current={page === 'new' ? 'page' : undefined}>
          <Plus />
        </Link>
      </div>
      <div className="side-middle">
        <div className="pages rail" inert={!narrow}>
          <button type="button" aria-label={t('搜尋')} title={t('搜尋')} aria-expanded={shown === 'search'} aria-controls="side-list" onClick={() => openList('search')}>
            <Search />
          </button>
          <button type="button" aria-label={t('專案和群組')} title={t('專案和群組')} aria-expanded={shown === 'list'} aria-controls="side-list" onClick={() => openList('list')}>
            <FolderTree />
          </button>
          {overview}
        </div>
        <div
          className="side-list"
          id="side-list"
          inert={narrow && !shown}
          data-shown={shown ? true : undefined}
          onClick={onPick}
          onKeyDown={(e) => {
            if (shown && e.key === 'Escape' && !query && !e.nativeEvent.isComposing) close(true)
          }}
        >
          <label className="search">
            <Search aria-hidden="true" />
            <input
              ref={search}
              type="search"
              aria-label={t('搜尋專案和網域')}
              placeholder={t('搜尋')}
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              onKeyDown={(e) => {
                onKeyDown(e)
                if (e.key === 'Enter' && !e.nativeEvent.isComposing) root.current?.querySelector<HTMLElement>('.item')?.click()
              }}
            />
            <kbd aria-hidden="true">/</kbd>
          </label>
          {overview && (
            <nav className="pages" aria-label={t('全部的專案和網域')}>
              {overview}
            </nav>
          )}
          <nav className="lists" aria-label={t('專案和網域')} data-scrolls onKeyDown={onKeyDown}>
            {shownTeams.length > 0 && (
              <section>
                <h2>{t('群組')}</h2>
                <ul className="groups">
                  {shownTeams.map((g) => (
                    <TeamRow key={g.id} team={g} folded={!openTeams.split(',').includes(g.id)} onFold={(on) => unfoldTeam(g.id, !on)} currentPath={currentPath} />
                  ))}
                </ul>
              </section>
            )}
            {shownGroups.length > 0 && (
              <section>
                <h2>{t('專案｜標題，好幾個')}</h2>
                <ul className="groups">
                  {shownGroups.map(({ group, domains }) => {
                    const { id } = group.item.project!
                    return <GroupRow key={group.item.key} group={group} domains={domains} folded={words === '' && !unfolded.includes(id)} onFold={(on) => unfold(id, !on)} currentPath={currentPath} sort={sort(placeOf(group.domains))} />
                  })}
                </ul>
              </section>
            )}
            {shownLoose.length > 0 && (
              <section>
                <h2>{looseTitle({ groups })}</h2>
                <ul>
                  {shownLoose.map((item) => (
                    <li key={item.key} style={rowName(item)} {...sort(placeOf([item]))}>
                      <Row item={item} name={shortName(item.domain)} current={item.path === currentPath} />
                    </li>
                  ))}
                </ul>
              </section>
            )}
            {shownBoxes.length + shownCrates.length > 0 && (
              <section>
                <h2>{t('container｜標題，好幾個')}</h2>
                <ul>
                  {shownBoxes.map((item) => (
                    <li key={item.key} style={rowName(item)}>
                      <Row item={item} name={shortName(item.domain)} current={item.path === currentPath} />
                    </li>
                  ))}
                  {shownCrates.map((c) => (
                    <li key={`${c.engine} ${c.name}`}>
                      <Found to={crateLink(c)} on={c.state !== 'stopped'} name={c.name} note={whereIs(c.engine)} />
                    </li>
                  ))}
                </ul>
              </section>
            )}
            {shownStray.length > 0 && (
              <section>
                <h2>{t('尚無網域的伺服器')}</h2>
                <ul>
                  {shownStray.map((s) => (
                    <li key={`${s.pid}:${s.port}`}>
                      <StrayRow stray={s} current={s.path === currentPath} />
                    </li>
                  ))}
                </ul>
              </section>
            )}
            {none && <p className="fine">{t('沒有符合「{what}」的結果。', query.trim())}</p>}
            {!words && state?.config && groups.length + loose.length + boxes.length === 0 && <p className="fine">{t('尚無網域。')}</p>}
          </nav>
        </div>
      </div>
      <div className="side-bottom">
        <nav className="pages" aria-label={t('其他頁面')}>
          {pages(state?.host.enabled ?? false).map((p) => (
            <Link key={p.to} to={p.to} title={narrow ? p.title : undefined} aria-current={p.to === `/${page}` ? 'page' : undefined}>
              {p.icon}
              <span>{p.title}</span>
              {p.to === '/ports' && closed > 0 && <span className="count" aria-label={t('{n}項需要處理', closed)}>{closed}</span>}
              {p.to === '/mail' && unread > 0 && <span className="count" data-tone="new" aria-label={t('{n}封未讀', unread)}>{unread}</span>}
              {p.to === '/help' && problems > 0 && <span className="count" aria-label={t('{n}項需要處理', problems)}>{problems}</span>}
              {p.to === '/settings' && state && [state.caddy, state.release].some((v) => v.newer && !v.skipped) && <span className="count" aria-label={t('有新版')} />}
            </Link>
          ))}
        </nav>
        <div className="side-status">
          <StatusMenu />
          <IconButton label={t('外觀和語言')} inert={narrow} onClick={() => setChoosing(true)}>
            <Palette />
          </IconButton>
        </div>
      </div>
      {choosing && (
        <Dialog title={t('外觀和語言')} onClose={() => setChoosing(false)}>
          <Appearance />
        </Dialog>
      )}
    </aside>
  )
}
