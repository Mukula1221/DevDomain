import { Activity, CircleHelp, LayoutDashboard, Palette, Pause, Play, Plus, Power as PowerIcon, RotateCw, Search, Settings, Square, Stethoscope } from 'lucide-react'
import { type CSSProperties, type DragEvent, type KeyboardEvent, useEffect, useEffectEvent, useRef, useState } from 'react'
import { api } from './lib/api'
import { type Item, matches, powerOf, shortName, type Stray } from './lib/items'
import type { AppState } from './lib/types'
import { Link, navigate } from './router'
import { usePower, useStopAll } from './site/power'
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

function QuickPower({ item }: { item: Item }) {
  const project = item.project!
  const { start, stop, blocked } = usePower(project)
  const what = item.tone === 'paused' ? null : powerOf(project)
  if (!what) return null
  return (
    <IconButton className="quick" label={`${what === 'start' ? '啟動' : '停止'} ${shortName(item.domain)}`} disabled={blocked} onClick={() => (what === 'start' ? start() : stop())}>
      {what === 'start' ? <Play /> : <Square />}
    </IconButton>
  )
}

function Row({ item, current }: { item: Item; current: boolean }) {
  return (
    <>
      <Link to={item.path} className="item" aria-current={current ? 'page' : undefined} title={item.site?.name || undefined} draggable={false}>
        <Dot tone={item.tone} label={item.text} />
        <span className="item-name">{shortName(item.domain)}</span>
        {item.hint && <small>{item.hint}</small>}
      </Link>
      {item.project && <QuickPower item={item} />}
    </>
  )
}

/** 換位置時，每一列靠這個名稱對到原本在哪裡。 */
const rowName = (item: Item) => ({ '--row': `item-${item.key}` }) as CSSProperties

/** 自己新增的可以拖拉換順序。鍵盤用右邊的「往上移」「往下移」。 */
function OwnList({ items, all, currentPath }: { items: Item[]; all: Item[]; currentPath: string }) {
  const { run } = useApp()
  const [dragged, setDragged] = useState<string | null>(null)
  const [over, setOver] = useState<string | null>(null)
  const sortable = items.length === all.length && items.length > 1
  const drop = (e: DragEvent, target: string) => {
    e.preventDefault()
    setOver(null)
    if (!dragged || dragged === target) return
    const ids = all.map((i) => i.site!.id)
    const [from, to] = [ids.indexOf(dragged), ids.indexOf(target)]
    ids.splice(to, 0, ...ids.splice(from, 1))
    void run('order', () => api.reorder(ids))
  }
  return (
    <ul>
      {items.map((item) => {
        const { id } = item.site!
        return (
          <li
            key={item.key}
            style={rowName(item)}
            draggable={sortable}
            data-over={(over === id && dragged !== id) || undefined}
            onDragStart={(e) => {
              e.dataTransfer.effectAllowed = 'move'
              setDragged(id)
            }}
            onDragOver={(e) => {
              if (!dragged) return
              e.preventDefault()
              setOver(id)
            }}
            onDragLeave={() => setOver(null)}
            onDragEnd={() => (setDragged(null), setOver(null))}
            onDrop={(e) => drop(e, id)}
          >
            <Row item={item} current={item.path === currentPath} />
          </li>
        )
      })}
    </ul>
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
  const paused = state?.config?.paused ?? false
  const usable = !offline && state?.config != null && state.service.state === 'running'
  const stopAll = useStopAll()
  return (
    <Menu
      label={`${text}，打開選單`}
      className="status-btn"
      up
      align="start"
      items={[
        [
          { label: paused ? '全部啟動' : '全部暫停', icon: paused ? <Play /> : <Pause />, disabled: !usable || isBusy('service'), run: () => void run('service', () => api.service(paused ? 'start' : 'pause'), { done: paused ? '已啟動全部網域' : '已暫停全部網域' }) },
          { label: '重新啟動 Caddy', icon: <RotateCw />, disabled: !usable || isBusy('restart'), run: () => void run('restart', () => api.service('restart'), { done: '已重新啟動' }) },
        ],
        stopAll ? [{ label: stopAll.label, icon: <PowerIcon />, disabled: stopAll.busy, run: stopAll.stop }] : [],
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
  const { own, auto, stray, state } = useApp()
  const [query, setQuery] = useState('')
  const [choosing, setChoosing] = useState(false)
  const search = useRef<HTMLInputElement>(null)
  const root = useRef<HTMLElement>(null)
  useSearchKey(() => search.current?.select())

  const words = query.trim().toLowerCase()
  const [shownOwn, shownAuto] = [own, auto].map((list) => list.filter((i) => !words || matches(i, words))) as [Item[], Item[]]
  const shownStray = stray.filter((s) => !words || `localhost:${s.port} ${s.command}`.toLowerCase().includes(words))
  const none = words !== '' && shownOwn.length + shownAuto.length + shownStray.length === 0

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
          aria-label="搜尋網域"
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
      {own.length + auto.length > 0 && (
        <nav className="pages" aria-label="總覽">
          <Link to="/overview" aria-current={page === 'home' || page === 'overview' ? 'page' : undefined}>
            <LayoutDashboard />
            總覽
          </Link>
        </nav>
      )}
      <nav className="lists" aria-label="網域" onKeyDown={onKeyDown}>
        {shownOwn.length > 0 && (
          <section>
            <h2>自己新增的</h2>
            <OwnList items={shownOwn} all={own} currentPath={currentPath} />
          </section>
        )}
        {shownAuto.length > 0 && (
          <section>
            <h2>自動接上的</h2>
            <ul>
              {shownAuto.map((item) => (
                <li key={item.key} style={rowName(item)}>
                  <Row item={item} current={item.path === currentPath} />
                </li>
              ))}
            </ul>
          </section>
        )}
        {shownStray.length > 0 && (
          <section>
            <h2>還沒有網域的 server</h2>
            <ul>
              {shownStray.map((s) => (
                <li key={`${s.pid}:${s.port}`}>
                  <StrayRow stray={s} current={s.path === currentPath} />
                </li>
              ))}
            </ul>
          </section>
        )}
        {none && <p className="fine">沒有符合「{query.trim()}」的網域。</p>}
        {!words && state?.config && own.length + auto.length === 0 && <p className="fine">還沒有網域。</p>}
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
