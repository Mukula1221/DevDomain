import { ArrowLeftRight, Copy, Ellipsis, List, Lock, Pencil, Play, RotateCw, Square, Trash2, Wifi } from 'lucide-react'
import { useRef, useState } from 'react'
import { api } from '../lib/api'
import { copyText } from '../lib/browser'
import { after, currentCopy, hostOf, offUsual, ours, portsText, projectSite, serverTitle } from '../lib/projects'
import type { Config, HostState, Project, ProjectCopy } from '../lib/types'
import { Link, navigate } from '../router'
import { useApp } from '../state'
import { Button, Switch } from '../ui/controls'
import { Confirm, Menu, type MenuItem } from '../ui/overlay'
import { FailureNote, logPath, Power, StartDialog } from './power'
import { useOpened } from './guide'
import { ProjectEditor } from './project-editor'
import { lineKey } from './traffic'

/** 網域是 https 開在 443 以外時，網址要帶 port。 */
const urlOf = (domain: string, httpsPort: number) => `https://${domain}${httpsPort === 443 ? '' : `:${httpsPort}`}`

function Notes({ project, now, clash }: { project: Project; now: ProjectCopy; clash: boolean }) {
  const { run, isBusy } = useApp()
  const [stopping, setStopping] = useState<Project['conflicts'][number] | null>(null)
  const usual = offUsual(project)
  const key = `project:${project.id}`
  const [first] = ours(project)
  return (
    <>
      <small title={now.branch}>
        {portsText(project, now)}
        {now.servers.some((s) => s.open) && (
          <Link className="open-mark" to="/help" title="同一個網路的人也連得到，按一下看怎麼改">
            <Wifi aria-label="同一個網路的人也連得到，看怎麼改" />
          </Link>
        )}
        {first && (
          <Link className="note-link" to={logPath(project.id, first.path, now.key)}>
            看 log
          </Link>
        )}
        {usual.length > 0 && (
          <button type="button" className="text-btn" disabled={isBusy(key)} onClick={() => run(key, () => api.host.use(project.id, now.key), { done: `${usual.join('、')} 已經接過來` })}>
            接到平常的 {usual.join('、')}
          </button>
        )}
      </small>
      {project.conflicts.map((c) => (
        <small key={c.port} className="error">
          {`${c.port} 被${after(c.by)}佔住，還接不過來`}
          {c.pid > 0 && (
            <button type="button" className="text-btn" onClick={() => setStopping(c)}>
              停掉
            </button>
          )}
        </small>
      ))}
      {clash && <small className="error">跟手動新增的網域同名，現在用的是手動的</small>}
      {stopping && (
        <Confirm title={`要停掉${after(stopping.by)}的 server 嗎？`} text={`${stopping.port} 會空出來，馬上接到${after(now.title)}。從 Visual Studio 開的話，偵錯也會結束。`} confirm="停掉" busyKey={key} onClose={() => setStopping(null)} onConfirm={() => run(key, () => api.host.stop({ pid: stopping.pid }), { done: `已停掉，${stopping.port} 接過來了` })} />
      )}
    </>
  )
}

function ProjectRow({ project, config, trips, onEdit }: { project: Project; config: Config; trips: number; onEdit: () => void }) {
  const { state, run, isBusy, notify } = useApp()
  const [stopping, setStopping] = useState<ProjectCopy | null>(null)
  const [starting, setStarting] = useState(false)
  const [removing, setRemoving] = useState(false)
  const [, markOpened] = useOpened()
  const now = currentCopy(project)
  const away = project.servers.some((s) => s.away)
  const domain = `${project.name}.localhost`
  const url = urlOf(domain, state!.app.httpsPort)
  const key = `project:${project.id}`
  const clash = config.sites.some((s) => s.domains.includes(domain))
  const working = (!!now || away) && !project.off && !config.paused
  const many = project.copies.length > 1

  const items: MenuItem[] = [
    { label: '複製網址', icon: <Copy />, run: async () => ((await copyText(url)) ? notify('已複製網址') : notify('複製不了，請自己選取', 'bad')) },
    { label: '看連線記錄', icon: <List />, run: () => navigate(`/logs?site=${projectSite(project.id)}`) },
    ...(!project.off && (project.folders.length > 1 || project.servers.length > 1) ? [{ label: '選擇要啟動的', icon: <Play />, run: () => setStarting(true) }] : []),
    ...(now && ours(project).length > 0 ? [{ label: '重新啟動', icon: <RotateCw />, run: () => void run(key, () => api.host.restart({ project: project.id, copy: now.key })) }] : []),
    ...project.servers
      .filter((s) => s.remote)
      .map((s) => {
        const name = project.servers.length > 1 ? serverTitle(project, s) : ''
        const flip = () => api.host.save({ ...project, servers: project.servers.map((x) => (x === s ? { ...x, away: !x.away } : x)) })
        return { label: s.away ? `${name}改回這台電腦` : `${name}改用 ${hostOf(s.remote)}`, icon: <ArrowLeftRight />, run: () => void run(key, flip) }
      }),
    // 目前這一份如果都是從這裡啟動的，外面已經有「停止」
    ...project.copies
      .filter((c) => c !== now || c.servers.some((s) => !s.ours))
      .map((c) => ({ label: many ? `停掉${after(c.title)}` : '停掉 server', icon: <Square />, danger: true, run: () => setStopping(c) })),
  ]
  // 還在跑的移除之後馬上又會出現，所以不給
  if (!now) items.push({ label: '從清單移除', icon: <Trash2 />, danger: true, run: () => setRemoving(true) })

  return (
    <li className="route">
      <div className="leg" data-state={working ? 'ok' : 'paused'}>
        <div className="from">
          <span className="node node-start">
            <Lock />
          </span>
          <a className="domain" href={url} target="_blank" rel="noreferrer" onClick={markOpened}>
            {domain}
          </a>
          <span className="wire">{trips > 0 && working && <i key={trips} className="train" />}</span>
          {project.title && <small>{project.title}</small>}
        </div>
        <div className="to">
          <span className="node node-end" />
          <span className={now && many ? 'names choose' : 'names'}>
            <span className="lead">
              {now && many ? (
                <select
                  className="input select"
                  aria-label={`${project.name} 目前使用`}
                  title={now.branch}
                  value={now.key}
                  disabled={isBusy(key)}
                  onChange={(e) => {
                    const next = project.copies.find((c) => c.key === e.target.value)!
                    void run(key, () => api.host.use(project.id, next.key), { done: `現在用${after(next.title)}，打開的頁面要重新整理` })
                  }}
                >
                  {project.copies.map((c) => (
                    <option key={c.key} value={c.key}>
                      {c.title}
                    </option>
                  ))}
                </select>
              ) : (
                <span className="target" title={now?.branch}>
                  {now ? now.title : away ? '別台主機' : project.gone ? '找不到資料夾' : '沒有在跑'}
                </span>
              )}
              <Power project={project} />
              {!now && project.gone && (
                <Button className="btn-small" disabled={isBusy(key)} onClick={() => setRemoving(true)}>
                  <Trash2 />
                  移除
                </Button>
              )}
            </span>
            {now ? <Notes project={project} now={now} clash={clash} /> : <small>{portsText(project, undefined) || (project.gone ? project.folder : `平常是 ${project.servers.map((s) => s.port).join('、')}`)}</small>}
          </span>
        </div>
      </div>
      <div className="route-actions">
        <Button tone="quiet" onClick={onEdit} aria-label={`編輯 ${project.name}`}>
          <Pencil />
          編輯
        </Button>
        <Switch
          checked={!project.off}
          label={`自動接上 ${project.name}`}
          busy={isBusy(key)}
          onChange={(on) => run(key, () => api.host.save({ ...project, off: !on }), { done: on ? `已啟動 ${project.name}` : `已暫停 ${project.name}` })}
        />
        <Menu label={`${project.name} 的更多操作`} icon={<Ellipsis />} items={items} />
      </div>
      {project.failures.map((f) => (
        <FailureNote key={f.job} project={project} failure={f} />
      ))}
      {starting && <StartDialog project={project} onClose={() => setStarting(false)} />}
      {stopping && (
        <Confirm title={`要停掉 ${project.name} ${stopping.title}的 server 嗎？`} text={stopping.servers.every((s) => s.ours) ? '之後可以再啟動。' : '從 Visual Studio 開的話，偵錯也會結束。'} confirm="停掉" busyKey={key} onClose={() => setStopping(null)} onConfirm={() => run(key, () => api.host.stop({ project: project.id, copy: stopping.key }), { done: `已停掉 ${project.name} 的${stopping.title}` })} />
      )}
      {removing && (
        <Confirm title={`要從清單移除 ${project.name} 嗎？`} text="在「編輯」改過的設定和 server log 會一起刪掉，不能復原。專案本身不會動到，再開 server 就會重新出現。" confirm="移除" busyKey={key} onClose={() => setRemoving(false)} onConfirm={() => run(key, () => api.host.forget(project.id), { done: `已移除 ${project.name}` })} />
      )}
    </li>
  )
}

function Unknown({ host }: { host: HostState }) {
  const { run, isBusy } = useApp()
  if (host.unknown.length === 0) return null
  return (
    <details className="unknown">
      <summary>認不出專案的 server（{host.unknown.length}）</summary>
      <ul>
        {host.unknown.map((u) => (
          <li key={`${u.pid}:${u.port}`}>
            <b>localhost:{u.port}</b>
            <code>{u.command}</code>
            {host.projects.length > 0 && (
              <select
                className="input select"
                aria-label={`指定 localhost:${u.port} 的專案`}
                value=""
                disabled={isBusy(`unknown:${u.pid}`)}
                onChange={(e) => {
                  const [id, path] = JSON.parse(e.target.value) as [string, string]
                  void run(`unknown:${u.pid}`, () => api.host.assign(u.pid, id, path), { done: '已指定，server 停掉就會忘記' })
                }}
              >
                <option value="" disabled>
                  指定專案
                </option>
                {host.projects.flatMap((p) =>
                  p.servers.map((s) => (
                    <option key={p.id + s.path} value={JSON.stringify([p.id, s.path])}>
                      {p.servers.length > 1 ? `${p.name} 的${serverTitle(p, s)}` : p.name}
                    </option>
                  )),
                )}
              </select>
            )}
          </li>
        ))}
      </ul>
    </details>
  )
}

/** 在跑的專案會排前面，但是頁面開著時順序不變。不然按下「啟動」的瞬間，滑鼠底下會變成別的專案。 */
function useSteadyOrder(projects: Project[]): Project[] {
  const order = useRef<string[]>([])
  order.current = [...order.current.filter((id) => projects.some((p) => p.id === id)), ...projects.map((p) => p.id).filter((id) => !order.current.includes(id))]
  return projects.toSorted((a, b) => order.current.indexOf(a.id) - order.current.indexOf(b.id))
}

/** 自動接上的專案，排在自己新增的網域下面。words 是搜尋的字，空白就全部列出來。 */
export function Projects({ host, config, trips, words, guided }: { host: HostState; config: Config; trips: Record<string, number>; words: string; guided: boolean }) {
  const [editing, setEditing] = useState<Project | null>(null)
  const inOrder = useSteadyOrder(host.projects)
  const shown = inOrder.filter((p) => !words || [p.name, p.title, ...p.copies.flatMap((c) => [c.title, c.branch])].join(' ').toLowerCase().includes(words))
  return (
    <>
      <h2 className="group-title">自動接上的專案</h2>
      {host.projects.length === 0 && !guided && <p className="fine">把專案的開發 server 開起來，這裡就會自己出現。</p>}
      {host.elevated && host.projects.length > 0 && <p className="nudge">DevDomain 現在有系統管理員權限，從這裡啟動的 server 也會有。平常用一般的終端機執行 devdomain up 就好。</p>}
      {shown.length > 0 && (
        <ul className="routes">
          {shown.map((p) => (
            <ProjectRow key={p.id} project={p} config={config} trips={trips[lineKey(projectSite(p.id))] ?? 0} onEdit={() => setEditing(p)} />
          ))}
        </ul>
      )}
      <Unknown host={host} />
      {editing && <ProjectEditor initial={editing} others={host.projects.filter((p) => p.id !== editing.id)} onClose={() => setEditing(null)} />}
    </>
  )
}
