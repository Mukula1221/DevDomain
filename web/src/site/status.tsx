import { X } from 'lucide-react'
import { type ReactNode, useState } from 'react'
import { api } from '../lib/api'
import { certNote } from '../lib/certs'
import { type Item, nameOf } from '../lib/items'
import { list, rich, t } from '../lib/lang'
import { linkOf } from '../lib/launch'
import { reasonOf } from '../lib/log'
import { tabPath } from '../lib/places'
import { currentCopy, mainServer, missing, offUsual, serverDomain, serverTitle } from '../lib/projects'
import { describeAction, dials } from '../lib/sites'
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
  const link = <Link to={item.path}>{nameOf(item)}</Link>
  const who = !brief ? title : project.servers.length > 1 ? rich('{name}的{server}', { name: link, server: title }) : link
  const what = project.folders.length > 1 ? rich('{what}（{copy}）', { what: who, copy: failure.title }) : who
  return (
    <Alarm
      title={failure.ran ? rich('{what}異常停止', { what }) : rich('{what}啟動失敗', { what })}
      detail={brief ? reasonOf(failure) : failure.lines.join('\n')}
    >
      {failure.code !== 0 && <small>{t('結束代碼{code}', failure.code)}</small>}
      <span className="grow" />
      <Button className="btn-small" disabled={blocked} onClick={() => start(failure.copy, [failure.path])}>
        {t('重試')}
      </Button>
      {failure.log && (
        <Link className="btn btn-quiet btn-small" to={`${tabPath(item, 'log')}?${new URLSearchParams({ server: failure.path, copy: failure.copy })}`}>
          {t('檢視 log')}
        </Link>
      )}
      <IconButton label={t('關閉')} onClick={() => run(`failure:${failure.job}`, () => api.host.clearFailure(failure.job))}>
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
        {t('停止佔用的程式')}
      </button>
      {asking && now && (
        <Confirm title={t('要停止{by}的伺服器嗎？', conflict.by)} confirm={t('停止')} busyKey={`project:${project.id}`} onClose={() => setAsking(false)} onConfirm={() => run(`project:${project.id}`, () => api.host.stop({ pid: conflict.pid }), { done: t('已停止，並接管{port}', conflict.port) })}>
          <p>{t('{port}將改由{title}使用。由 Visual Studio 啟動時，偵錯也會結束。', conflict.port, now.title)}</p>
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
      {rich('{domain}目前對應到{what}。', { domain, what: <Link to={`/site/${site.id}`}>{taker}</Link> })}
    </Note>
  )
}

/** 專案裡要使用者決定或知道的事。都沒有的時候什麼都不顯示。 */
export function Notes({ item, project }: { item: Item; project: Project }) {
  const { run } = useApp()
  const { ask, dialog } = useRemove(item)
  const { blocked } = usePower(project)
  const now = currentCopy(project)
  const usual = list(offUsual(project))
  const unknown = project.off ? [] : missing(project).filter((s) => !s.command && !project.guesses[s.path])
  return (
    <>
      {project.gone && (
        <Note>
          {rich('找不到{folder}，可能已刪除或移動。', { folder: <code>{project.folder}</code> })}{' '}
          <button type="button" className="text-btn" onClick={ask}>
            {t('刪除')}
          </button>
        </Note>
      )}
      <TakenNote project={project} />
      {unknown.length > 0 && (
        <Note>
          {t('尚未設定{servers}的啟動指令。', list(unknown.map((s) => serverTitle(project, s))))} <Link to={tabPath(item, 'settings') + '?edit=command'}>{t('填寫啟動指令')}</Link>
        </Note>
      )}
      {usual && now && (
        <Note>
          {t('未使用固定的{port}。', usual)}{' '}
          <button type="button" className="text-btn" disabled={blocked} onClick={() => run(`project:${project.id}`, () => api.host.use(project.id, now.key), { done: t('已接管{port}', usual) })}>
            {t('接管{port}', usual)}
          </button>
        </Note>
      )}
      {project.conflicts.map((c) => (
        <Note key={c.port}>
          <span className="error">{t('{port}被{by}佔用，無法接管。', c.port, c.by)}</span>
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
  const expiring = tone !== 'paused' && site ? certNote(state!.certs[site.options.cert], state!.config!.settings.certWarn, Date.now()) : ''
  const hidden = tone !== 'paused' && site && [site, ...site.rules].some((a) => dials(a) && a.targets.some((t) => state!.reach[t] === 'hidden'))
  return (
    <>
      {!site && project && <TakenNote project={project} />}
      {expiring && <Note>{expiring}</Note>}
      {hidden && (
        <Note>
          {rich('伺服器執行中，但 DevDomain 無法連線。啟動時請加上{option}。', { option: <code>{`--host ${state!.app.listenHint}`}</code> })}
        </Note>
      )}
    </>
  )
}
