import { CornerUpRight, Folder, Lock, LockOpen, MessageSquareText, Wifi, X } from 'lucide-react'
import { type ReactNode, useState } from 'react'
import { useLive, useTrips } from '../hooks'
import { api } from '../lib/api'
import { isDirect, type Item, itemOfHost, type Line, lineOf, linesOf, shortName } from '../lib/items'
import { requests } from '../lib/live'
import { reasonOf } from '../lib/log'
import { tabPath } from '../lib/places'
import { after, before, currentCopy, offUsual, serverTitle } from '../lib/projects'
import type { Failure, Project } from '../lib/types'
import { Link } from '../router'
import { useApp } from '../state'
import { Button, IconButton } from '../ui/controls'
import { Confirm } from '../ui/overlay'
import { Empty } from '../ui/page'
import { Copies } from './copies'
import { usePower } from './power'
import { RequestTable } from './requests'

const typeIcons = { files: Folder, redirect: CornerUpRight, respond: MessageSquareText }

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

/** 紅色的一塊：哪裡有問題、旁邊可以按什麼、下面是細節。 */
export function Alarm({ title, detail = '', children }: { title: ReactNode; detail?: string; children: ReactNode }) {
  return (
    <div className="failure" role="status">
      <header>
        <b>{title}</b>
        {children}
      </header>
      {detail && <pre>{detail}</pre>}
    </div>
  )
}

/** 啟動失敗，或跑到一半自己停掉的說明。brief 是放在總覽裡的：寫出是哪個網域，原因只寫一行。 */
export function FailureNote({ item, project, failure, brief }: { item: Item; project: Project; failure: Failure; brief?: boolean }) {
  const { run } = useApp()
  const { start, blocked } = usePower(project)
  const server = project.servers.find((s) => s.path === failure.path)
  const title = server ? serverTitle(project, server) : failure.path
  const which = brief ? (project.servers.length > 1 ? ` 的${after(title)}` : '') : title
  const name = which + (project.folders.length > 1 ? `（${failure.title}）` : '')
  return (
    <Alarm
      title={
        <>
          {brief && <Link to={item.path}>{shortName(item.domain)}</Link>}
          {before(name) || ' '}
          {failure.ran ? '自己停掉了' : '沒有啟動成功'}
        </>
      }
      detail={brief ? reasonOf(failure) : failure.lines.join('\n')}
    >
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
    </Alarm>
  )
}

/** 停掉佔住 port 的程式。從 Visual Studio 開的話，偵錯也會結束，所以要先問。 */
export function FreePort({ project, conflict, className }: { project: Project; conflict: Project['conflicts'][number]; className: string }) {
  const { run } = useApp()
  const [asking, setAsking] = useState(false)
  const now = currentCopy(project)
  if (conflict.pid === 0) return null
  return (
    <>
      <button type="button" className={className} onClick={() => setAsking(true)}>
        停掉佔住的
      </button>
      {asking && now && (
        <Confirm title={`要停掉${before(after(conflict.by))}的 server 嗎？`} confirm="停掉" busyKey={`project:${project.id}`} onClose={() => setAsking(false)} onConfirm={() => run(`project:${project.id}`, () => api.host.stop({ pid: conflict.pid }), { done: `已停掉，${conflict.port} 接過來了` })}>
          <p>{`${conflict.port} 會空出來，馬上接到${after(now.title)}。從 Visual Studio 開的話，偵錯也會結束。`}</p>
        </Confirm>
      )}
    </>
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
  const now = currentCopy(project)
  const usual = offUsual(project)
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
          <button type="button" className="text-btn" disabled={blocked} onClick={() => run(`project:${project.id}`, () => api.host.use(project.id, now.key), { done: `${usual.join('、')} 已經接過來` })}>
            把 {usual.join('、')} 接過來
          </button>
        </Note>
      )}
      {project.conflicts.map((c) => (
        <Note key={c.port}>
          <span className="error">{`${c.port} 被${before(after(c.by))}佔住，還接不過來。`}</span>
          <FreePort project={project} conflict={c} className="text-btn" />
        </Note>
      ))}
      {exposed.length > 0 && (
        <Note icon={<Wifi className="warn" aria-hidden="true" />}>
          同一個網路的人也連得到。啟動指令加上 <code>--host 127.0.0.1</code>（Next.js 是 <code>-H 127.0.0.1</code>），就只有這台電腦能連。
        </Note>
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

/** 這個網域現在怎樣：接到哪裡、每個分支在不在跑、失敗的原因、最近的連線。 */
export function StatusTab({ item, onForget }: { item: Item; onForget: () => void }) {
  const { state } = useApp()
  const trips = useTrips((r) => lineOf(item, r))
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
