import { Palette, Pause, Play, RotateCw } from 'lucide-react'
import { useEffect, useState } from 'react'
import { Banners } from './banners'
import { api } from './lib/api'
import { onAsk } from './lib/route'
import type { AppState } from './lib/types'
import { CertPage } from './pages/cert'
import { HelpPage } from './pages/help'
import { HistoryPage } from './pages/history'
import { LogsPage } from './pages/logs'
import { SettingsPage } from './pages/settings'
import { SitesPage } from './pages/sites'
import { VersionPage } from './pages/version'
import { Link, usePath } from './router'
import { useApp } from './state'
import { Appearance } from './ui/appearance'
import { Button, IconButton } from './ui/controls'
import { Dialog, Discard, Toasts } from './ui/overlay'

const pages = [
  { path: '/', title: '網域', view: SitesPage },
  { path: '/logs', title: '連線記錄', view: LogsPage },
  { path: '/cert', title: '憑證', view: CertPage },
  { path: '/version', title: 'Caddy 版本', view: VersionPage },
  { path: '/history', title: '變更紀錄', view: HistoryPage },
  { path: '/settings', title: '設定', view: SettingsPage },
  { path: '/help', title: '說明', view: HelpPage },
]

type Tone = 'running' | 'paused' | 'waiting' | 'bad'

export function headline(state: AppState | null, offline: boolean): { tone: Tone; text: string } {
  if (offline) return { tone: 'bad', text: '連不到 DevDomain' }
  if (!state) return { tone: 'waiting', text: '讀取中' }
  const { service, config } = state
  if (service.state === 'preparing') {
    const percent = service.total > 0 ? ` ${Math.floor((service.done / service.total) * 100)}%` : ''
    return { tone: 'waiting', text: `正在準備 Caddy${percent}` }
  }
  if (service.state === 'starting') return { tone: 'waiting', text: '正在啟動' }
  if (service.state === 'restarting') return { tone: 'bad', text: 'Caddy 停止了，正在重試' }
  if (!config) return { tone: 'bad', text: '設定檔讀不出來' }
  if (config.paused) return { tone: 'paused', text: '全部暫停中' }
  const projects = state.host.state?.projects.filter((p) => !p.off && (p.copies.length > 0 || p.servers.some((s) => s.away))).length ?? 0
  const active = config.sites.filter((s) => !s.paused).length + projects
  return { tone: 'running', text: active > 0 ? `${active} 個網域執行中` : '已就緒' }
}

function Strip() {
  const path = usePath()
  const { state, offline, isBusy, run } = useApp()
  const { tone, text } = headline(state, offline)
  const paused = state?.config?.paused ?? false
  const usable = !offline && state?.config != null && state.service.state === 'running'
  const newer = state?.caddy.newer && !state.caddy.skipped
  const [choosing, setChoosing] = useState(false)

  return (
    <header className="strip" data-tone={tone}>
      <div className="strip-top">
        <Link to="/" className="brand">
          <svg viewBox="0 0 32 32" aria-hidden="true">
            <path d="M8 10h9a6 6 0 0 1 6 6v6" />
            <circle cx="8" cy="10" r="4.5" />
            <circle cx="23" cy="23" r="4.5" className="solid" />
          </svg>
          DevDomain
        </Link>
        <p className="headline" role="status">
          <span className="lamp" aria-hidden="true" />
          {text}
        </p>
        <div className="master">
          <Button tone="fill" busy={isBusy('service')} disabled={!usable} onClick={() => run('service', () => api.service(paused ? 'start' : 'pause'), { done: paused ? '已啟動全部網域' : '已暫停全部網域' })}>
            {paused ? <Play /> : <Pause />}
            {paused ? '全部啟動' : '全部暫停'}
          </Button>
          <Button tone="quiet" busy={isBusy('restart')} disabled={!usable} onClick={() => run('restart', () => api.service('restart'), { done: '已重新啟動' })}>
            <RotateCw />
            重新啟動
          </Button>
          <IconButton label="外觀" onClick={() => setChoosing(true)}>
            <Palette />
          </IconButton>
        </div>
      </div>
      <nav aria-label="主選單">
        {pages.map((p) => (
          <Link key={p.path} to={p.path} aria-current={p.path === path ? 'page' : undefined}>
            {p.title}
            {p.path === '/version' && newer && <span className="badge">有新版</span>}
          </Link>
        ))}
      </nav>
      {choosing && (
        <Dialog title="外觀" onClose={() => setChoosing(false)}>
          <Appearance />
        </Dialog>
      )}
    </header>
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
  const page = pages.find((p) => p.path === path) ?? pages[0]!
  const View = page.view
  return (
    <>
      <a className="skip" href="#main">
        跳到內容
      </a>
      <title>{page.path === '/' ? 'DevDomain' : `${page.title} - DevDomain`}</title>
      <Strip />
      <main id="main">
        <Banners />
        <View />
      </main>
      <Toasts />
      <LeaveGuard />
    </>
  )
}
