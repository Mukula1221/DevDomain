import { CornerUpRight, Folder, Lock, LockOpen, MessageSquareText, Wifi, X } from 'lucide-react'
import { type ReactNode, useEffect, useRef, useState } from 'react'
import { useLive } from '../hooks'
import { api } from '../lib/api'
import { isDirect, type Item, itemOfHost, type Line, lineOf, linesOf } from '../lib/items'
import { type Live, requests } from '../lib/live'
import { tabPath } from '../lib/places'
import { after, before, currentCopy, offUsual, serverTitle } from '../lib/projects'
import type { Failure, LogEntry, Project } from '../lib/types'
import { Link } from '../router'
import { useApp } from '../state'
import { Button, IconButton } from '../ui/controls'
import { Confirm } from '../ui/overlay'
import { Empty } from '../ui/page'
import { Copies } from './copies'
import { usePower } from './power'
import { RequestTable } from './requests'

const typeIcons = { files: Folder, redirect: CornerUpRight, respond: MessageSquareText }

/** 每條線從打開這個畫面之後經過幾次連線，用來讓光點跑過去。 */
function useTrips(item: Item, live: Live<LogEntry>): Record<string, number> {
  const rows = useLive(live)
  const [trips, setTrips] = useState<Record<string, number>>({})
  const seen = useRef<number | null>(null)
  const latest = useRef(item)
  latest.current = item
  useEffect(() => {
    if (!rows) return
    const since = seen.current
    seen.current = rows[0]?.id ?? 0
    if (since === null) return // 打開畫面之前的不算
    const keys = rows.filter((r) => r.id > since).map((r) => lineOf(latest.current, r)).filter((k) => k !== null)
    if (keys.length > 0) setTrips((old) => keys.reduce((all, k) => ({ ...all, [k]: (all[k] ?? 0) + 1 }), old))
  }, [rows])
  return trips
}

function MapLine({ line, item, trips }: { line: Line; item: Item; trips: number }) {
  const branch = !line.url
  const Kind = item.site && line.key === item.site.id && item.site.type in typeIcons ? typeIcons[item.site.type as keyof typeof typeIcons] : null
  return (
    <li className="line" data-tone={line.tone} data-branch={branch || undefined}>
      <span className="end">{!branch && (line.url!.startsWith('https') ? <Lock /> : <LockOpen />)}</span>
      <span className="from">
        {branch ? (
          <span>{line.from}</span>
        ) : (
          <a href={line.url} target="_blank" rel="noreferrer">
            {line.from}
          </a>
        )}
        {line.also.length > 0 && <small>也用 {line.also.join('、')}</small>}
      </span>
      <span className="wire" aria-hidden="true">
        {trips > 0 && line.tone === 'on' && <i key={trips} />}
      </span>
      <span className="end">{line.tone === 'bad' ? <X /> : Kind && <Kind />}</span>
      <span className="to">
        <b>{line.to}</b>
        {line.detail && <small>{line.detail}</small>}
      </span>
      <span className="state">{line.text}</span>
    </li>
  )
}

/** 啟動失敗，或跑到一半自己停掉的說明。 */
function FailureNote({ item, project, failure }: { item: Item; project: Project; failure: Failure }) {
  const { run } = useApp()
  const { start, blocked } = usePower(project)
  const server = project.servers.find((s) => s.path === failure.path)
  const name = (server ? serverTitle(project, server) : failure.path) + (project.folders.length > 1 ? `（${failure.title}）` : '')
  return (
    <div className="failure" role="status">
      <header>
        <b>
          {before(name)}
          {failure.ran ? '自己停掉了' : '沒有啟動成功'}
        </b>
        {failure.code !== 0 && <small>結束代碼 {failure.code}</small>}
        <span className="grow" />
        <Button className="btn-small" disabled={blocked} onClick={() => start(failure.copy, { servers: [failure.path] })}>
          再試一次
        </Button>
        {failure.log && (
          <Link className="btn btn-quiet btn-small" to={`${tabPath(item, 'log')}?${new URLSearchParams({ server: failure.path, copy: failure.copy })}`}>
            看 log
          </Link>
        )}
        <IconButton label="關閉" onClick={() => run(`failure:${failure.job}`, () => api.host.clearFailure(failure.job))}>
          <X />
        </IconButton>
      </header>
      {failure.lines.length > 0 && <pre>{failure.lines.join('\n')}</pre>}
    </div>
  )
}

function Note({ icon, children }: { icon?: ReactNode; children: ReactNode }) {
  return (
    <p className="note">
      {icon}
      <span>{children}</span>
    </p>
  )
}

/** 要使用者決定或知道的事。都沒有的時候什麼都不顯示。 */
function Notes({ item, project, onForget }: { item: Item; project: Project; onForget: () => void }) {
  const { run, state } = useApp()
  const { blocked } = usePower(project)
  const [stopping, setStopping] = useState<Project['conflicts'][number] | null>(null)
  const now = currentCopy(project)
  const usual = offUsual(project)
  const key = `project:${project.id}`
  const clash = !item.site && state?.config?.sites.find((s) => s.domains.includes(item.domain))
  const exposed = now?.servers.filter((s) => s.open) ?? []
  return (
    <>
      {project.gone && (
        <Note>
          找不到 <code>{project.folder}</code>，可能刪掉或移走了。
          {!item.site && (
            <button type="button" className="text-btn" onClick={onForget}>
              從清單移除
            </button>
          )}
        </Note>
      )}
      {clash && (
        <Note>
          {item.domain} 現在用的是<Link to={`/site/${clash.id}`}>自己新增的那一個</Link>。
        </Note>
      )}
      {usual.length > 0 && now && (
        <Note>
          不是開在平常的 {usual.join('、')}。
          <button type="button" className="text-btn" disabled={blocked} onClick={() => run(key, () => api.host.use(project.id, now.key), { done: `${usual.join('、')} 已經接過來` })}>
            把 {usual.join('、')} 接過來
          </button>
        </Note>
      )}
      {project.conflicts.map((c) => (
        <Note key={c.port}>
          <span className="error">{`${c.port} 被${before(after(c.by))}佔住，還接不過來。`}</span>
          {c.pid > 0 && (
            <button type="button" className="text-btn" onClick={() => setStopping(c)}>
              停掉佔住的
            </button>
          )}
        </Note>
      ))}
      {exposed.length > 0 && (
        <Note icon={<Wifi className="warn" aria-hidden="true" />}>
          同一個網路的人也連得到。啟動指令加上 <code>--host 127.0.0.1</code>（Next.js 是 <code>-H 127.0.0.1</code>），就只有這台電腦能連。
        </Note>
      )}
      {stopping && now && (
        <Confirm title={`要停掉${before(after(stopping.by))}的 server 嗎？`} confirm="停掉" busyKey={key} onClose={() => setStopping(null)} onConfirm={() => run(key, () => api.host.stop({ pid: stopping.pid }), { done: `已停掉，${stopping.port} 接過來了` })}>
          <p>{`${stopping.port} 會空出來，馬上接到${after(now.title)}。從 Visual Studio 開的話，偵錯也會結束。`}</p>
        </Confirm>
      )}
    </>
  )
}

const RECENT = 6

function Recent({ item }: { item: Item }) {
  const { own, auto } = useApp()
  const rows = useLive(requests)
  const mine = rows?.filter((r) => itemOfHost([...own, ...auto], r.host)?.key === item.key)
  if (!mine) return null
  return (
    <section>
      <h2>
        最近的連線
        {mine.length > RECENT && <Link to={tabPath(item, 'requests')}>看全部</Link>}
      </h2>
      {mine.length === 0 ? <Empty>還沒有人打開過。</Empty> : <RequestTable rows={mine.slice(0, RECENT)} host={new Set(mine.map((r) => r.host)).size > 1} />}
    </section>
  )
}

export function Overview({ item, onForget }: { item: Item; onForget: () => void }) {
  const { state } = useApp()
  const trips = useTrips(item, requests)
  const { project, site } = item
  const unreached = item.tone !== 'paused' && site && [site, ...site.rules].some((a) => isDirect(a) && a.targets.every((t) => state!.reach[t] && state!.reach[t] !== 'ok'))
  return (
    <>
      {project?.failures.map((f) => (
        <FailureNote key={f.job} item={item} project={project} failure={f} />
      ))}
      <ul className="map" aria-label="網域接到哪裡">
        {linesOf(item, state!).map((line) => (
          <MapLine key={line.key} line={line} item={item} trips={trips[line.key] ?? 0} />
        ))}
      </ul>
      {unreached && (
        <Note>
          server 已經開了還是連不到的話，啟動時加上 <code>--host {state!.app.listenHint}</code>。
        </Note>
      )}
      {project && <Notes item={item} project={project} onForget={onForget} />}
      {project && <Copies project={project} />}
      <Recent item={item} />
    </>
  )
}
