import { Play } from 'lucide-react'
import { type Address, type Branch, branchesOf, type BranchServer, type Remote } from '../lib/branches'
import type { Group } from '../lib/groups'
import type { Status } from '../lib/items'
import { after } from '../lib/projects'
import type { Project } from '../lib/types'
import { Link } from '../router'
import { useApp } from '../state'
import { Button, IconButton } from '../ui/controls'
import { Dot } from '../ui/page'
import { StartCopy, StopButton, useAway, usePower } from './power'

/** 正在變的和失敗的才寫字。在跑和沒在跑的，看圓點和按鈕就知道。 */
const spelled = ({ tone }: Status) => tone === 'moving' || tone === 'bad'

function StatusDot({ status, shown }: { status: Status; /** 旁邊有寫字。 */ shown: boolean }) {
  return <Dot tone={status.tone} label={shown ? undefined : status.text} />
}

const StatusText = ({ status }: { status: Status }) => (
  <span className="state" data-tone={status.tone}>
    {status.text}
  </span>
)

/** 會打開這裡的網址。several 是有好幾個分支，要分得出哪些會跟著換。 */
function Addresses({ list, several }: { list: Address[]; several: boolean }) {
  if (list.length === 0) return null
  return (
    <ul className="addresses">
      {list.map((a) => (
        <li key={a.text}>
          <a href={a.url} target="_blank" rel="noreferrer" data-follows={a.follows || undefined} title={several ? (a.follows ? '跟著使用中的分支換' : '固定打開這個分支') : undefined}>
            {a.text}
          </a>
          {a.paused && <small>暫停中</small>}
        </li>
      ))}
    </ul>
  )
}

/** 啟動途中印出來的最新一行。 */
const Line = ({ text }: { text?: string }) => (text ? <code title={text}>{text}</code> : null)

interface ServerLineProps {
  project: Project
  branch: Branch
  at: BranchServer
  several: boolean
}

/** 分支裡的一個伺服器，可以只開關這一個。 */
function ServerLine({ project, branch, at, several }: ServerLineProps) {
  const power = usePower(project)
  const { server, title, running, addresses } = at
  const shown = spelled(at)
  return (
    <li data-tone={at.tone}>
      <StatusDot status={at} shown={shown} />
      <b>{title}</b>
      <div className="branch-text">
        {shown && <StatusText status={at} />}
        <Addresses list={addresses} several={several} />
        <Line text={running?.line} />
      </div>
      {running ? (
        <StopButton project={project} power={power} name={title} copy={branch.copy} server={server} icon />
      ) : (
        !project.off &&
        (server.command || project.guesses[server.path] ? (
          <IconButton label={`啟動${after(title)}`} disabled={power.blocked} onClick={() => power.start(branch.key, [server.path])}>
            {power.busy ? <span className="spin" aria-hidden="true" /> : <Play />}
          </IconButton>
        ) : (
          <Link className="btn btn-quiet btn-small" to={`/project/${project.id}/settings?edit=command`}>
            填啟動指令
          </Link>
        ))
      )}
    </li>
  )
}

interface BranchRowProps {
  project: Project
  branch: Branch
  several: boolean
  /** 整個專案都沒有在跑。 */
  idle: boolean
}

function BranchRow({ project, branch, several, idle }: BranchRowProps) {
  const power = usePower(project)
  const { key, title, copy, used, servers } = branch
  // 有好幾個伺服器時一個一個列。沒在跑的分支沒有網址可以打開，收成一列
  const open = project.servers.length > 1 && (used || copy !== undefined)
  const shown = !open && spelled(branch)
  return (
    <li data-used={(used && several) || undefined} data-tone={branch.tone}>
      <div className="branch-head">
        <StatusDot status={branch} shown={shown} />
        <div className="branch-name">
          <b>{title}</b>
          {used && several && <span className="sr-only">使用中</span>}
          {branch.branch && <small title={branch.branch}>{branch.branch}</small>}
        </div>
        {shown && <StatusText status={branch} />}
        <div className="row-actions">
          {copy && !used && !project.off && (
            <Button className="btn-small" disabled={power.blocked} aria-label={`改用這個分支：${title}`} onClick={() => power.use(key, title)}>
              改用這個分支
            </Button>
          )}
          {copy ? <StopButton project={project} power={power} name={title} copy={copy} /> : !project.off && <StartCopy project={project} copy={key} name={title} power={power} fill={idle && used} open={open} />}
        </div>
      </div>
      {open ? (
        <ul className="branch-servers">
          {servers.map((s) => (
            <ServerLine key={s.server.path} project={project} branch={branch} at={s} several={several} />
          ))}
        </ul>
      ) : (
        <div className="branch-text">
          <Addresses list={servers.flatMap((s) => s.addresses)} several={several} />
          <Line text={servers.find((s) => s.running?.line)?.running?.line} />
        </div>
      )}
    </li>
  )
}

/** 改用別台主機的伺服器：網址打開的是那一台，不是任何一個分支。 */
function RemoteRow({ project, remote, several }: { project: Project; remote: Remote; several: boolean }) {
  const { isBusy } = useApp()
  const flip = useAway(project)
  return (
    <li>
      <div className="branch-head">
        <Dot tone="on" label="改用別台主機" />
        <div className="branch-name">
          <b>{remote.host}</b>
          {remote.title && <small>{remote.title}</small>}
        </div>
        <div className="row-actions">
          <Button className="btn-small" aria-label={`${remote.title && `${remote.title} `}改回這台電腦`} busy={isBusy(`project:${project.id}`)} onClick={() => flip(remote.server)}>
            改回這台電腦
          </Button>
        </div>
      </div>
      <div className="branch-text">
        <Addresses list={remote.addresses} several={several} />
      </div>
    </li>
  )
}

/** 專案的每個分支：在不在跑，和哪些網址會打開它。 */
export function Branches({ group }: { group: Group }) {
  const { state } = useApp()
  const project = group.item.project!
  const { remotes, branches } = branchesOf(group, state!)
  const several = branches.length > 1
  if (remotes.length + branches.length === 0) return null
  return (
    <ul className="branches">
      {remotes.map((r) => (
        <RemoteRow key={r.server.path} project={project} remote={r} several={several} />
      ))}
      {branches.map((b) => (
        <BranchRow key={b.key} project={project} branch={b} several={several} idle={project.copies.length + remotes.length === 0} />
      ))}
    </ul>
  )
}
