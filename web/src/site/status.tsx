import { CornerUpRight, Folder, Lock, LockOpen, MessageSquareText, Settings, Wifi, X } from 'lucide-react'
import { type ReactNode, useState } from 'react'
import { useLive, useTrips } from '../hooks'
import { api } from '../lib/api'
import { isDirect, type Item, type Line, lineOf, linesOf, shortName } from '../lib/items'
import { requests } from '../lib/live'
import { reasonOf } from '../lib/log'
import { tabPath } from '../lib/places'
import { linkOf } from '../lib/launch'
import { after, before, currentCopy, offUsual, serverTitle } from '../lib/projects'
import { describeAction } from '../lib/sites'
import type { Failure, Project } from '../lib/types'
import { Link } from '../router'
import { useApp } from '../state'
import { Button, IconButton } from '../ui/controls'
import { Confirm } from '../ui/overlay'
import { Empty } from '../ui/page'
import { Copies } from './copies'
import { usePower } from './power'
import { useRemove } from './remove'
import { isOf, RequestTable } from './requests'

const typeIcons = { files: Folder, redirect: CornerUpRight, respond: MessageSquareText }

interface MapLineProps {
  line: Line
  item: Item
  trips: number
  /** 後面要不要有到那個網域的「設定」。 */
  settings?: boolean
}

function MapLine({ line, item, trips, settings }: MapLineProps) {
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
      {settings &&
        ((item.site ? line.key === item.site.id : line.from === item.domain) ? (
          <Link className="icon-btn" to={tabPath(item, 'settings')} title="設定" aria-label={`設定 ${line.from}`}>
            <Settings />
          </Link>
        ) : (
          <span />
        ))}
    </li>
  )
}

/** 線路圖：每個網域接到哪個伺服器。settings 是每個網域後面加上「設定」。 */
export function DomainMap({ items, settings }: { items: Item[]; settings?: boolean }) {
  const { state } = useApp()
  const lines = new Map(items.flatMap((item) => linesOf(item, state!).map((line) => [line.key, { line, item }] as const)))
  const trips = useTrips((r) => items.map((item) => lineOf(item, r)).find((key) => key !== null))
  return (
    <ul className="map" aria-label="網域接到哪裡" data-settings={settings || undefined}>
      {[...lines.values()].map(({ line, item }) => (
        <MapLine key={line.key} line={line} item={item} trips={trips[line.key] ?? 0} settings={settings} />
      ))}
    </ul>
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
        <Confirm title={`要停掉${before(after(conflict.by))}的伺服器嗎？`} confirm="停掉" busyKey={`project:${project.id}`} onClose={() => setAsking(false)} onConfirm={() => run(`project:${project.id}`, () => api.host.stop({ pid: conflict.pid }), { done: `已停掉，${conflict.port} 接過來了` })}>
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
export function Notes({ item, project }: { item: Item; project: Project }) {
  const { run, state } = useApp()
  const { ask, dialog } = useRemove(item)
  const { blocked } = usePower(project)
  const now = currentCopy(project)
  const usual = offUsual(project)
  // 沒有接到專案的網域用了同一個名稱時，打開的是那一個
  const clash = item.path.startsWith('/auto/') && state?.config?.sites.find((s) => s.domains.includes(item.domain))
  const taker = clash ? (linkOf(clash, state?.host.state?.projects)?.project.name ?? describeAction(clash)) : ''
  const exposed = now?.servers.filter((s) => s.open) ?? []
  return (
    <>
      {project.gone && (
        <Note>
          找不到 <code>{project.folder}</code>，可能刪掉或移走了。
          <button type="button" className="text-btn" onClick={ask}>
            刪除
          </button>
        </Note>
      )}
      {clash && (
        <Note>
          {`${item.domain} 現在接到${after(taker) === taker ? '' : ' '}`}
          <Link to={`/site/${clash.id}`}>{taker}</Link>。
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
      {dialog}
    </>
  )
}

const RECENT = 6

/** items 是要看哪幾個網域的，page 是「看全部」要去哪一頁。 */
export function Recent({ items, page }: { items: Item[]; page: Item }) {
  const { own, auto } = useApp()
  const rows = useLive(requests)
  const mine = rows?.filter(isOf(items, [...own, ...auto]))
  if (!mine) return null
  return (
    <section>
      <h2>
        最近的連線
        {mine.length > RECENT && <Link to={tabPath(page, 'requests')}>看全部</Link>}
      </h2>
      {mine.length === 0 ? <Empty>還沒有人打開過。</Empty> : <RequestTable rows={mine.slice(0, RECENT)} host={new Set(mine.map((r) => r.host)).size > 1} />}
    </section>
  )
}

/** 這個網域現在怎樣：接到哪裡、每個分支在不在跑、失敗的原因、最近的連線。 */
export function StatusTab({ item }: { item: Item }) {
  const { state } = useApp()
  const { project, site } = item
  const unreached = item.tone !== 'paused' && site && [site, ...site.rules].some((a) => isDirect(a) && a.targets.every((t) => state!.reach[t] && state!.reach[t] !== 'ok'))
  return (
    <>
      {project?.failures.map((f) => (
        <FailureNote key={f.job} item={item} project={project} failure={f} />
      ))}
      <DomainMap items={[item]} />
      {unreached && (
        <Note>
          伺服器已經開了還是連不到的話，啟動時加上 <code>--host {state!.app.listenHint}</code>。
        </Note>
      )}
      {project && <Notes item={item} project={project} />}
      {project && <Copies project={project} />}
      <Recent items={[item]} page={item} />
    </>
  )
}
