import { Info, TriangleAlert, X } from 'lucide-react'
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
export function Alarm({ title, detail = '', children }: { title: ReactNode; detail?: string; children?: ReactNode }) {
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

/** 不是錯誤，但是要使用者處理的事。排法跟紅色的那一塊一樣，按鈕在右邊。mild 是知道就好，names 是有哪幾個。 */
export function Notice({ title, mild = false, names = [], children }: { title: ReactNode; mild?: boolean; names?: string[]; children?: ReactNode }) {
  const Icon = mild ? Info : TriangleAlert
  return (
    <div className="failure" data-tone={mild ? 'info' : 'warn'} role="status">
      <header>
        <Icon aria-hidden="true" />
        <div>
          {title}
          {names.length > 0 && (
            <div className="names">
              {names.map((name) => (
                <span key={name}>{name}</span>
              ))}
            </div>
          )}
        </div>
        {children}
      </header>
    </div>
  )
}

/** 啟動失敗，或跑到一半自己停掉的說明。brief 是放在總覽裡的：寫出是哪個專案，原因只寫一行。 */
export function FailureNote({ item, project, failure, brief }: { item: Item; project: Project; failure: Failure; brief?: boolean }) {
  const { run } = useApp()
  const { start, blocked } = usePower(project)
  const server = project.servers.find((s) => s.path === failure.path)
  const title = server ? serverTitle(project, server) : failure.path
  const link = (
    <Link className="name-link" to={item.path}>
      {nameOf(item)}
    </Link>
  )
  const who = !brief ? title : project.servers.length > 1 ? rich('{name}的{server}', { name: link, server: title }) : link
  const what = project.folders.length > 1 ? rich('{what}（{copy}）', { what: who, copy: failure.title }) : who
  return (
    <Alarm
      title={failure.ran ? rich('{what}異常停止', { what }) : rich('{what}啟動失敗', { what })}
      detail={brief ? reasonOf(failure) : failure.lines.join('\n')}
    >
      {failure.code !== 0 && <small>{t('結束代碼{code}', failure.code)}</small>}
      <span className="grow" />
      {failure.fix === 'install' && (
        <Button className="btn-small" disabled={blocked} onClick={() => start(failure.copy, [failure.path], true)}>
          {t('安裝並啟動')}
        </Button>
      )}
      {failure.fix === 'command' && (
        <Link className="btn btn-plain btn-small" to={`/project/${project.id}/settings?edit=command`}>
          {t('填寫啟動指令')}
        </Link>
      )}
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

/** 專案自動的網域跟別的網域同名時，打開的是那一個。 */
function TakenNote({ project }: { project: Project }) {
  const { state } = useApp()
  const domain = serverDomain(project, mainServer(project))
  const site = state?.config?.sites.find((s) => s.domains.includes(domain) && !(s.type === 'project' && s.project === project.id))
  if (!site) return null
  const taker = linkOf(site, state?.host.state?.projects)?.project.name ?? describeAction(site)
  return (
    <Notice mild title={t('{domain}目前對應到{what}。', domain, taker)}>
      <Link className="btn btn-plain btn-small" to={`/site/${site.id}`}>
        {t('開啟設定')}
      </Link>
    </Notice>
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
        <Notice title={rich('找不到{folder}，可能已刪除或移動。', { folder: <code>{project.folder}</code> })}>
          <Button className="btn-small" onClick={ask}>
            {t('刪除')}
          </Button>
        </Notice>
      )}
      <TakenNote project={project} />
      {unknown.length > 0 && (
        <Notice
          title={unknown.length > 1 ? t('{n}個伺服器尚未設定啟動指令。', unknown.length) : t('尚未設定{servers}的啟動指令。', serverTitle(project, unknown[0]!))}
          names={unknown.length > 1 ? unknown.map((s) => serverTitle(project, s)) : []}
        >
          <Link className="btn btn-plain btn-small" to={tabPath(item, 'settings') + '?edit=command'}>
            {t('填寫啟動指令')}
          </Link>
        </Notice>
      )}
      {usual && now && (
        <Notice title={t('伺服器目前不在固定的 port {port}。', usual)}>
          <Button className="btn-small" title={t('接管後，用 localhost:{port}也能打開。', usual)} disabled={blocked} onClick={() => run(`project:${project.id}`, () => api.host.use(project.id, now.key), { done: t('已接管{port}', usual) })}>
            {t('接管{port}', usual)}
          </Button>
        </Notice>
      )}
      {project.conflicts.map((c) => (
        <Alarm key={c.port} title={t('{port}被{by}佔用，無法接管。', c.port, c.by)}>
          <span className="grow" />
          <FreePort project={project} conflict={c} className="btn btn-plain btn-small" />
        </Alarm>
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
      {expiring && <Notice title={expiring} />}
      {hidden && (
        <Notice title={rich('伺服器執行中，但 DevDomain 無法連線。啟動時請加上{option}。', { option: <code>{`--host ${state!.app.listenHint}`}</code> })} />
      )}
    </>
  )
}
