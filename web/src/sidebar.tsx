import { Activity, Boxes, ChevronRight, CircleHelp, LayoutDashboard, Palette, Pause, Play, Plus, Power as PowerIcon, RotateCw, Search, Settings, Stethoscope } from 'lucide-react'
import { type CSSProperties, type DragEvent, type HTMLAttributes, type KeyboardEvent, useEffect, useEffectEvent, useRef, useState } from 'react'
import { api } from './lib/api'
import { type Group, moved, orderOf } from './lib/groups'
import { type Item, matches, shortName, type Stray } from './lib/items'
import type { AppState } from './lib/types'
import { useRemembered } from './preferences'
import { Link, navigate } from './router'
import { QuickPower, usePauseAll, useStopAll } from './site/power'
import { useApp } from './state'
import { Appearance } from './ui/appearance'
import { IconButton } from './ui/controls'
import { Dialog, Menu } from './ui/overlay'
import { Dot } from './ui/page'

/** 整個服務現在怎樣，寫在左下角。 */
function headline(state: AppState | null, offline: boolean, active: number): { tone: Item['tone']; text: string } {
  if (offline) return { tone: 'bad', text: '連不到 DevDomain' }
  if (!state) return { tone: 'moving', text: '讀取中' }
  const { service, config } = state
  if (service.state === 'preparing') {
    const percent = service.total > 0 ? ` ${Math.floor((service.done / service.total) * 100)}%` : ''
    return { tone: 'moving', text: `正在準備 Caddy${percent}` }
  }
  if (service.state === 'starting') return { tone: 'moving', text: '正在啟動' }
  if (service.state === 'restarting') return { tone: 'bad', text: 'Caddy 停止了，正在重試' }
  if (!config) return { tone: 'bad', text: '設定檔讀不出來' }
  if (config.paused) return { tone: 'paused', text: '全部暫停中' }
  return { tone: 'on', text: active > 0 ? `${active} 個在跑` : '已就緒' }
}

/** 換位置時，每一列靠這個名稱對到原本在哪裡。 */
const rowName = (item: Item) => ({ '--row': `item-${item.key}` }) as CSSProperties

interface RowProps {
  item: Item
  name: string
  current: boolean
  /** 圓點。專案底下只有一個網域時，狀態跟專案一樣，不用再畫一次。 */
  dot?: boolean
  power?: boolean
}

function Row({ item, name, current, dot = true, power = true }: RowProps) {
  return (
    <div className="entry">
      <Link to={item.path} className="item" aria-current={current ? 'page' : undefined} title={item.site?.name || undefined} draggable={false}>
        {dot && <Dot tone={item.tone} label={item.text} />}
        <span className="item-name">{name}</span>
        {power && item.hint && <small>{item.hint}</small>}
      </Link>
      {power && item.project && <QuickPower className="quick" item={item} name={name} />}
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
      <button type="button" className="fold" aria-expanded={!folded} aria-label={`${name} 的網域`} onClick={() => onFold(!folded)}>
        <ChevronRight />
      </button>
      <Row item={item} name={name} current={item.path === currentPath || (folded && inside)} />
      {!folded && (
        <ul>
          {domains.map((d) => (
            <li key={d.key} style={rowName(d)}>
              <Row item={d} name={d.domain} current={d.path === currentPath} dot={all.length > 1 || d.tone !== item.tone} power={all.length > 1} />
            </li>
          ))}
        </ul>
      )}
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

function StatusMenu() {
  const { state, own, auto, offline, run, isBusy } = useApp()
  const active = [...own, ...auto].filter((i) => i.tone === 'on' || i.tone === 'moving').length
  const { tone, text } = headline(state, offline, active)
  const usable = !offline && state?.config != null && state.service.state === 'running'
  const stopAll = useStopAll()
  const pauseAll = usePauseAll()
  return (
    <Menu
      label={`${text}，打開選單`}
      className="status-btn"
      up
      align="start"
      items={[
        [
          { label: pauseAll.label, icon: pauseAll.paused ? <Play /> : <Pause />, disabled: pauseAll.disabled || pauseAll.busy, run: pauseAll.flip },
          { label: '重新啟動 Caddy', icon: <RotateCw />, disabled: !usable || isBusy('restart'), run: () => void run('restart', () => api.service('restart'), { done: '已重新啟動' }) },
        ],
        !stopAll.none ? [{ label: stopAll.label, icon: <PowerIcon />, disabled: stopAll.busy, run: stopAll.stop }] : [],
        [{ label: '檢查環境', icon: <Stethoscope />, run: () => navigate('/help') }],
      ]}
    >
      <Dot tone={tone} />
      <span role="status">{text}</span>
    </Menu>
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

const pages = [
  { to: '/logs', title: '連線記錄', icon: <Activity /> },
  { to: '/settings', title: '設定', icon: <Settings /> },
  { to: '/help', title: '說明', icon: <CircleHelp /> },
]

interface SidebarProps {
  /** 現在在哪一列。 */
  currentPath: string
  page: string
  /** 說明頁有幾項要處理。 */
  problems: number
}

export function Sidebar({ currentPath, page, problems }: SidebarProps) {
  const { groups, loose, stray, state } = useApp()
  const [query, setQuery] = useState('')
  const [remembered, remember] = useRemembered('folded', '')
  const [choosing, setChoosing] = useState(false)
  const search = useRef<HTMLInputElement>(null)
  const root = useRef<HTMLElement>(null)
  useSearchKey(() => search.current?.select())

  const words = query.trim().toLowerCase()
  const found = (i: Item) => !words || matches(i, words)
  // 專案對得上就列出全部的網域，不然只列對得上的
  const shownGroups = groups.map((group) => ({ group, domains: matches({ ...group.item, domain: '' }, words) ? group.domains : group.domains.filter(found) })).filter((g) => g.domains.length > 0)
  const shownLoose = loose.filter(found)
  const shownStray = stray.filter((s) => !words || `localhost:${s.port} ${s.command}`.toLowerCase().includes(words))
  const none = words !== '' && shownGroups.length + shownLoose.length + shownStray.length === 0
  const folded = remembered.split(',')
  // 不在清單上的專案順便拿掉，記的東西才不會越來越多
  const fold = (id: string, on: boolean) => remember(groups.map((g) => g.item.project!.id).filter((x) => (x === id ? on : folded.includes(x))).join())
  const order = orderOf({ groups, loose })
  const sort = useSort(order, order.length - loose.length, words === '')
  const placeOf = (items: Item[]) => order.findIndex((ids) => items.some((i) => i.site && ids.includes(i.site.id)))

  // 在搜尋和清單裡用上下鍵移動，Enter 打開
  const onKeyDown = (e: KeyboardEvent) => {
    if (e.nativeEvent.isComposing) return // 輸入法正在選字
    if (e.key === 'Escape' && query) return setQuery('')
    if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp') return
    const all = [search.current, ...(root.current?.querySelectorAll<HTMLElement>('.item') ?? [])]
    const next = all[all.indexOf(document.activeElement as HTMLInputElement) + (e.key === 'ArrowDown' ? 1 : -1)]
    if (!next) return
    e.preventDefault()
    next.focus()
  }

  return (
    <aside className="side" ref={root}>
      <div className="side-top">
        <Link to="/" className="brand">
          <svg viewBox="0 0 32 32" aria-hidden="true">
            <path d="M8 10h9a6 6 0 0 1 6 6v6" />
            <circle cx="8" cy="10" r="4.5" />
            <circle cx="23" cy="23" r="4.5" className="solid" />
          </svg>
          DevDomain
        </Link>
        <Link to="/new" className="icon-btn" title="新增專案或網域" aria-label="新增專案或網域" aria-current={page === 'new' ? 'page' : undefined}>
          <Plus />
        </Link>
      </div>
      <label className="search">
        <Search aria-hidden="true" />
        <input
          ref={search}
          type="search"
          aria-label="搜尋專案和網域"
          placeholder="搜尋"
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          onKeyDown={(e) => {
            onKeyDown(e)
            if (e.key === 'Enter' && !e.nativeEvent.isComposing) root.current?.querySelector<HTMLElement>('.item')?.click()
          }}
        />
        <kbd aria-hidden="true">/</kbd>
      </label>
      <nav className="pages" aria-label="總覽和專案">
        {groups.length + loose.length > 0 && (
          <Link to="/overview" aria-current={page === 'home' || page === 'overview' ? 'page' : undefined}>
            <LayoutDashboard />
            總覽
          </Link>
        )}
        {state?.host.enabled && (
          <Link to="/projects" aria-current={page === 'projects' ? 'page' : undefined}>
            <Boxes />
            專案
          </Link>
        )}
      </nav>
      <nav className="lists" aria-label="專案和網域" onKeyDown={onKeyDown}>
        {shownGroups.length > 0 && (
          <ul className="groups">
            {shownGroups.map(({ group, domains }) => {
              const { id } = group.item.project!
              return <GroupRow key={group.item.key} group={group} domains={domains} folded={words === '' && folded.includes(id)} onFold={(on) => fold(id, on)} currentPath={currentPath} sort={sort(placeOf(group.domains))} />
            })}
          </ul>
        )}
        {shownLoose.length > 0 && (
          <section>
            <h2>{groups.length > 0 ? '沒有專案的網域' : '網域'}</h2>
            <ul>
              {shownLoose.map((item) => (
                <li key={item.key} style={rowName(item)} {...sort(placeOf([item]))}>
                  <Row item={item} name={shortName(item.domain)} current={item.path === currentPath} />
                </li>
              ))}
            </ul>
          </section>
        )}
        {shownStray.length > 0 && (
          <section>
            <h2>還沒有網域的伺服器</h2>
            <ul>
              {shownStray.map((s) => (
                <li key={`${s.pid}:${s.port}`}>
                  <StrayRow stray={s} current={s.path === currentPath} />
                </li>
              ))}
            </ul>
          </section>
        )}
        {none && <p className="fine">沒有符合「{query.trim()}」的。</p>}
        {!words && state?.config && groups.length + loose.length === 0 && <p className="fine">還沒有網域。</p>}
      </nav>
      <div className="side-bottom">
        <nav className="pages" aria-label="其他頁面">
          {pages.map((p) => (
            <Link key={p.to} to={p.to} aria-current={p.to === `/${page}` ? 'page' : undefined}>
              {p.icon}
              {p.title}
              {p.to === '/help' && problems > 0 && <span className="count" aria-label={`${problems} 項要處理`}>{problems}</span>}
              {p.to === '/settings' && state?.caddy.newer && !state.caddy.skipped && <span className="count" aria-label="有新版" />}
            </Link>
          ))}
        </nav>
        <div className="side-status">
          <StatusMenu />
          <IconButton label="外觀" onClick={() => setChoosing(true)}>
            <Palette />
          </IconButton>
        </div>
      </div>
      {choosing && (
        <Dialog title="外觀" onClose={() => setChoosing(false)}>
          <Appearance />
        </Dialog>
      )}
    </aside>
  )
}
