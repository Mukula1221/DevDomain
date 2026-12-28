import { X } from 'lucide-react'
import { type ReactNode, useState } from 'react'
import { api } from '../lib/api'
import { type Item, nameOf } from '../lib/items'
import { linkOf } from '../lib/launch'
import { reasonOf } from '../lib/log'
import { tabPath } from '../lib/places'
import { after, before, currentCopy, mainServer, missing, offUsual, serverDomain, serverTitle } from '../lib/projects'
import { describeAction } from '../lib/sites'
import type { Failure, Project } from '../lib/types'
import { Link } from '../router'
import { useApp } from '../state'
import { Button, IconButton } from '../ui/controls'
import { Confirm } from '../ui/overlay'
import { usePower } from './power'
import { useRemove } from './remove'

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

/** 啟動失敗，或跑到一半自己停掉的說明。brief 是放在總覽裡的：寫出是哪個專案，原因只寫一行。 */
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
          {brief && <Link to={item.path}>{nameOf(item)}</Link>}
          {before(name) || ' '}
          {failure.ran ? '自己停掉了' : '沒有啟動成功'}
        </>
      }
      detail={brief ? reasonOf(failure) : failure.lines.join('\n')}
    >
      {failure.code !== 0 && <small>結束代碼 {failure.code}</small>}
      <span className="grow" />
      <Button className="btn-small" disabled={blocked} onClick={() => start(failure.copy, [failure.path])}>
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

const Note = ({ children }: { children: ReactNode }) => <p className="note">{children}</p>

/** 專案自動的網域跟別的網域同名時，打開的是那一個。 */
function TakenNote({ project }: { project: Project }) {
  const { state } = useApp()
  const domain = serverDomain(project, mainServer(project))
  const site = state?.config?.sites.find((s) => s.domains.includes(domain) && !(s.type === 'project' && s.project === project.id))
  if (!site) return null
  const taker = linkOf(site, state?.host.state?.projects)?.project.name ?? describeAction(site)
  return (
    <Note>
      {`${domain} 現在接到${after(taker) === taker ? '' : ' '}`}
      <Link to={`/site/${site.id}`}>{taker}</Link>。
    </Note>
  )
}

/** 專案裡要使用者決定或知道的事。都沒有的時候什麼都不顯示。 */
export function Notes({ item, project }: { item: Item; project: Project }) {
  const { run } = useApp()
  const { ask, dialog } = useRemove(item)
  const { blocked } = usePower(project)
  const now = currentCopy(project)
  const usual = offUsual(project).join('、')
  const unknown = project.off ? [] : missing(project).filter((s) => !s.command && !project.guesses[s.path])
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
      <TakenNote project={project} />
      {unknown.length > 0 && (
        <Note>
          還不知道怎麼啟動{after(unknown.map((s) => serverTitle(project, s)).join('、'))}。<Link to={tabPath(item, 'settings') + '?edit=command'}>填啟動指令</Link>
        </Note>
      )}
      {usual && now && (
        <Note>
          不是開在平常的 {usual}。
          <button type="button" className="text-btn" disabled={blocked} onClick={() => run(`project:${project.id}`, () => api.host.use(project.id, now.key), { done: `${usual} 已經接過來` })}>
            把 {usual} 接過來
          </button>
        </Note>
      )}
      {project.conflicts.map((c) => (
        <Note key={c.port}>
          <span className="error">{`${c.port} 被${before(after(c.by))}佔住，還接不過來。`}</span>
          <FreePort project={project} conflict={c} className="text-btn" />
        </Note>
      ))}
      {dialog}
    </>
  )
}

/** 網域打不開的時候，除了伺服器沒開之外的原因。 */
export function DomainNotes({ item: { site, project, tone } }: { item: Item }) {
  const { state } = useApp()
  const hidden = tone !== 'paused' && site && [site, ...site.rules].some((a) => a.type === 'proxy' && a.targets.some((t) => state!.reach[t] === 'hidden'))
  return (
    <>
      {!site && project && <TakenNote project={project} />}
      {hidden && (
        <Note>
          伺服器有開，但是 DevDomain 連不到。啟動時加上 <code>--host {state!.app.listenHint}</code> 就會通。
        </Note>
      )}
    </>
  )
}
