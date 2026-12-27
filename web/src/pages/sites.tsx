import { Copy, CopyPlus, CornerUpRight, Ellipsis, Folder, Globe, List, Lock, LockOpen, MessageSquareText, Pencil, Search, Trash2, X } from 'lucide-react'
import { type FormEvent, useEffect, useRef, useState } from 'react'
import { api } from '../lib/api'
import { browserReaches, copyText } from '../lib/browser'
import { errorsFrom, type FieldErrors, messageOf } from '../lib/problems'
import { completeDomain, describeAction, isLocalTarget, type LineState, lineState, siteUrl } from '../lib/sites'
import type { Action, AppState, Config, Reach, Site } from '../lib/types'
import { Link, navigate } from '../router'
import { useApp } from '../state'
import { Button, Switch } from '../ui/controls'
import { Copyable, Dialog, Menu } from '../ui/overlay'
import { SiteEditor } from './site-editor'
import { Guide, useGuide } from './guide'
import { Projects } from './projects'
import { lineKey, useTraffic } from './traffic'
import { useTrust } from './trust'

const typeIcons = { files: Folder, redirect: CornerUpRight, respond: MessageSquareText }

/** 目標連不到時，用瀏覽器再試一次，分辨是 server 沒開，還是 container 連不到。 */
function useBrowserReach(action: Action, state: LineState): boolean | null {
  const target = action.targets[0] ?? ''
  const worthTrying = state === 'down' && action.scheme === 'http' && isLocalTarget(target)
  const [result, setResult] = useState<boolean | null>(null)
  useEffect(() => {
    setResult(null)
    if (!worthTrying) return
    let stopped = false
    const test = async () => {
      const ok = await browserReaches(target)
      if (!stopped) setResult(ok)
    }
    void test()
    const timer = window.setInterval(test, 6000)
    return () => {
      stopped = true
      window.clearInterval(timer)
    }
  }, [target, worthTrying])
  return result
}

function Leg({ site, action, path, reach, paused, trips }: { site: Site; action: Action; path?: string; reach: Record<string, Reach>; paused: boolean; trips: number }) {
  const state = lineState(action, paused, reach)
  const browserOk = useBrowserReach(action, state)
  const [fixing, setFixing] = useState(false)
  const { state: app } = useApp()
  const TypeIcon = action.type === 'proxy' ? null : typeIcons[action.type]

  let text = { ok: action.type === 'proxy' ? '正常' : '', paused: '暫停中', checking: '檢查中', down: '連不到' }[state]
  if (state === 'down') {
    if (action.targets.every((t) => reach[t] === 'unresolved')) text = '找不到這台主機'
    else if (browserOk === false) text = 'server 還沒開'
    else if (browserOk) text = 'server 有開，但是連不到'
  }

  return (
    <div className={path ? 'leg leg-branch' : 'leg'} data-state={state}>
      <div className="from">
        {path ? (
          <span className="path">{path}</span>
        ) : (
          <>
            <span className="node node-start">{site.options.https === 'off' ? <LockOpen /> : <Lock />}</span>
            <a className="domain" href={siteUrl(site, app!.app)} target="_blank" rel="noreferrer">
              {site.domains[0]}
            </a>
          </>
        )}
        <span className="wire">{trips > 0 && state !== 'paused' && <i key={trips} className="train" />}</span>
        {!path && (site.name || site.domains.length > 1) && <small>{[site.name, site.domains.length > 1 && `也用 ${site.domains.slice(1).join('、')}`].filter(Boolean).join('，')}</small>}
      </div>
      <div className="to">
        <span className="node node-end">{state === 'down' ? <X /> : TypeIcon && <TypeIcon />}</span>
        <span className="names">
          <span className="target">{describeAction(action)}</span>
          {text && (
            <small className="condition">
              {text}
              {browserOk && (
                <button type="button" className="text-btn" onClick={() => setFixing(true)}>
                  怎麼修
                </button>
              )}
            </small>
          )}
        </span>
      </div>
      {fixing && <FixDialog target={action.targets[0]!} listen={app!.app.listenHint} onClose={() => setFixing(false)} />}
    </div>
  )
}

function FixDialog({ target, listen, onClose }: { target: string; listen: string; onClose: () => void }) {
  return (
    <Dialog title={`讓 DevDomain 連得到 ${target}`} onClose={onClose}>
      <p>
        server 有開，但是開在 container 連不到的位址。重新啟動 server，加上 <code>--host {listen}</code> 就會通。
      </p>
      <h3>Vite</h3>
      <Copyable label="Vite 的指令" text={`npm run dev -- --host ${listen}`} />
      <h3>Angular</h3>
      <Copyable label="Angular 的指令" text={`ng serve --host ${listen}`} />
      <h3>其他工具</h3>
      <p>
        把監聽位址（host）改成 <code>{listen}</code>。
      </p>
    </Dialog>
  )
}

interface RowProps {
  site: Site
  index: number
  config: Config
  reach: Record<string, Reach>
  trips: Record<string, number>
  fresh: boolean
  onEdit: (site: Site) => void
}

function RouteRow({ site, index, config, reach, trips, fresh, onEdit }: RowProps) {
  const { state, run, isBusy, notify } = useApp()
  const paused = config.paused || site.paused
  const title = site.name || site.domains[0]!
  const url = siteUrl(site, state!.app)

  const remove = () =>
    run(`site:${site.id}`, () => api.deleteSite(site.id), {
      done: `已刪除 ${title}`,
      action: { label: '復原', run: () => void run('undo', () => api.createSite({ site, position: index }), { done: `已復原 ${title}` }) },
    })

  return (
    <li className="route" data-fresh={fresh || undefined} data-branches={site.rules.length > 0 || undefined}>
      <Leg site={site} action={site} reach={reach} paused={paused} trips={trips[lineKey(site.id)] ?? 0} />
      {site.rules.map((r) => (
        <Leg key={r.path} site={site} action={r} path={r.path} reach={reach} paused={paused} trips={trips[lineKey(site.id, r.path)] ?? 0} />
      ))}
      <div className="route-actions">
        <Button tone="quiet" onClick={() => onEdit(site)} aria-label={`編輯 ${title}`}>
          <Pencil />
          編輯
        </Button>
        <Switch
          checked={!site.paused}
          label={`啟動 ${title}`}
          busy={isBusy(`site:${site.id}`)}
          onChange={(on) => run(`site:${site.id}`, () => api.siteAction(site.id, on ? 'start' : 'pause'), { done: on ? `已啟動 ${title}` : `已暫停 ${title}` })}
        />
        <Menu
          label={`${title} 的更多操作`}
          icon={<Ellipsis />}
          items={[
            { label: '複製網址', icon: <Copy />, run: async () => ((await copyText(url)) ? notify('已複製網址') : notify('複製不了，請自己選取', 'bad')) },
            { label: '看連線記錄', icon: <List />, run: () => navigate(`/logs?site=${site.id}`) },
            { label: '複製一份', icon: <CopyPlus />, run: () => onEdit({ ...structuredClone(site), id: '', rev: 0, domains: [], name: site.name && `${site.name} 2` }) },
            { label: '刪除', icon: <Trash2 />, danger: true, run: () => void remove() },
          ]}
        />
      </div>
    </li>
  )
}

/** 還沒接上的一條線：填好兩端就會變成真的網域。 */
function Composer({ app, defaults, onAdded, onMore }: { app: AppState['app']; defaults: Site; onAdded: (site: Site) => void; onMore: (draft: Site) => void }) {
  const [domain, setDomain] = useState('')
  const [target, setTarget] = useState('')
  const [errors, setErrors] = useState<FieldErrors>({})
  const [busy, setBusy] = useState(false)
  const { notify, refresh } = useApp()
  const first = useRef<HTMLInputElement>(null)
  const draft = (): Site => ({ ...structuredClone(defaults), domains: domain.trim() ? [domain.trim()] : [], targets: target.trim() ? [target.trim()] : [] })
  const full = completeDomain(domain)

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setErrors({})
    try {
      const saved = await api.createSite({ site: draft() })
      await refresh()
      setDomain('')
      setTarget('')
      onAdded(saved)
      notify(`已新增 ${saved.domains[0]}`, 'ok', { label: '打開', run: () => window.open(siteUrl(saved, app), '_blank', 'noreferrer') })
      first.current?.focus()
    } catch (err) {
      const found = errorsFrom(err)
      setErrors(found ?? { other: messageOf(err) })
    } finally {
      setBusy(false)
    }
  }

  return (
    <form className="composer leg" onSubmit={submit} aria-label="新增網域">
      <div className="from">
        <span className="node node-start" />
        <span className="names">
          <span className="typed">
            <input ref={first} className="input" aria-label="網域" placeholder="shop" value={domain} onChange={(e) => setDomain(e.target.value)} autoComplete="off" autoCapitalize="none" spellCheck={false} aria-invalid={errors.domains ? true : undefined} />
            {(!domain.trim() || full !== domain.trim().toLowerCase()) && <span className="suffix">.localhost</span>}
          </span>
          {errors.domains && <p className="error">{errors.domains}</p>}
        </span>
        <span className="wire" />
      </div>
      <div className="to">
        <span className="node node-end" />
        <span className="names">
          <span className="typed">
            {/^\d*$/.test(target.trim()) && <span className="suffix">localhost:</span>}
            <input className="input" aria-label="開發 server 的 port 或位址" placeholder="5173" value={target} onChange={(e) => setTarget(e.target.value)} autoComplete="off" autoCapitalize="none" spellCheck={false} aria-invalid={errors.targets ? true : undefined} />
          </span>
          {errors.targets && <p className="error">{errors.targets}</p>}
          {errors.other && <p className="error">{errors.other}</p>}
        </span>
      </div>
      <div className="route-actions">
        <Button tone="fill" type="submit" busy={busy}>
          新增
        </Button>
        <Button tone="quiet" onClick={() => onMore(draft())}>
          更多設定
        </Button>
      </div>
    </form>
  )
}

function Welcome({ defaults, onAdded }: { defaults: Site; onAdded: (site: Site) => void }) {
  const { run, isBusy } = useApp()
  const sample = async () => {
    const site: Site = {
      ...structuredClone(defaults),
      name: '範例',
      domains: ['hello.localhost'],
      type: 'respond',
      contentType: 'text/html; charset=utf-8',
      body: '<!doctype html><meta charset="utf-8"><title>接通了</title><body style="font:600 32px/1.5 system-ui;display:grid;place-items:center;height:100vh;margin:0"><p>接通了，https 也正常。</p>',
    }
    onAdded(await api.createSite({ site }))
  }
  return (
    <section className="welcome">
      <h2>還沒有網域</h2>
      <p>上面填網域和開發 server 的 port，就能用 https 打開。</p>
      <div className="row">
        <Button busy={isBusy('sample')} onClick={() => run('sample', sample, { done: '已新增 hello.localhost' })}>
          <Globe />
          先用範例試試
        </Button>
        <Link to="/cert">讓瀏覽器信任憑證</Link>
      </div>
    </section>
  )
}

export function SitesPage() {
  const { state } = useApp()
  const [editing, setEditing] = useState<Site | null>(null)
  const [query, setQuery] = useState('')
  const [fresh, setFresh] = useState('')
  const trips = useTraffic(state?.config?.sites ?? [], state?.host.state?.projects ?? [])
  const trusted = useTrust(state?.app.trustUrl ?? '', state?.service.state === 'running')

  const guided = useGuide(state, trusted)

  if (!state) return <div className="skeleton" role="status" aria-label="讀取中" />
  const { config, app, defaults, reach, host } = state
  if (!config) return null

  const words = query.trim().toLowerCase()
  const shown = config.sites
    .map((site, index) => ({ site, index }))
    .filter(({ site }) => !words || [site.name, ...site.domains, describeAction(site), ...site.rules.flatMap((r) => [r.path, describeAction(r)])].join(' ').toLowerCase().includes(words))

  return (
    <>
      <div className="page-head">
        <h1>網域</h1>
        {config.sites.length + (host.state?.projects.length ?? 0) > 5 && (
          <label className="search">
            <Search aria-hidden="true" />
            <input type="search" aria-label="搜尋網域" placeholder="搜尋" value={query} onChange={(e) => setQuery(e.target.value)} />
          </label>
        )}
      </div>
      {guided && <Guide state={state} trusted={trusted} />}
      {trusted === false && !guided && (
        <p className="nudge">
          這個瀏覽器還不信任 DevDomain 的憑證，打開網域會出現警告。<Link to="/cert">現在處理</Link>
        </p>
      )}
      {host.enabled && <h2 className="group-title">自己新增的網域</h2>}
      <Composer app={app} defaults={defaults.site} onAdded={(s) => setFresh(s.id)} onMore={setEditing} />
      {config.sites.length === 0 ? (
        !host.state?.projects.length && !guided && <Welcome defaults={defaults.site} onAdded={(s) => setFresh(s.id)} />
      ) : (
        <ul className="routes">
          {shown.map(({ site, index }) => (
            <RouteRow key={site.id} site={site} index={index} config={config} reach={reach} trips={trips} fresh={fresh === site.id} onEdit={setEditing} />
          ))}
        </ul>
      )}
      {config.sites.length > 0 && shown.length === 0 && <p className="empty">沒有符合「{query}」的網域。</p>}
      {host.state && <Projects host={host.state} config={config} trips={trips} words={words} guided={guided} />}
      {editing && (
        <SiteEditor
          initial={editing}
          onClose={() => setEditing(null)}
          onSaved={(s) => {
            setFresh(s.id)
            setEditing(null)
          }}
        />
      )}
    </>
  )
}
