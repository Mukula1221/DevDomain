import { ExternalLink, FolderOpen, Square } from 'lucide-react'
import { useState } from 'react'
import { api } from '../lib/api'
import { secureUrl } from '../lib/items'
import { after, before, copyDomain, mainServer, portsText } from '../lib/projects'
import type { Project, ProjectCopy } from '../lib/types'
import { useApp } from '../state'
import { Button, IconButton } from '../ui/controls'
import { Confirm } from '../ui/overlay'
import { Dot } from '../ui/page'
import { StartCopy, usePower } from './power'

/** 停掉某一份。不是從這裡開的要先問，從 Visual Studio 開的話，偵錯也會結束。 */
function StopCopy({ project, copy }: { project: Project; copy: ProjectCopy }) {
  const { run } = useApp()
  const { stop, blocked } = usePower(project)
  const [asking, setAsking] = useState(false)
  const others = copy.servers.some((s) => !s.ours)
  const key = `project:${project.id}`
  return (
    <>
      <Button className="btn-small" disabled={blocked || copy.servers.every((s) => s.state === 'stopping')} onClick={() => (others ? setAsking(true) : stop(copy.key))}>
        <Square />
        停止
      </Button>
      {asking && (
        <Confirm title={`要停掉${after(copy.title)}的 server 嗎？`} confirm="停掉" busyKey={key} onClose={() => setAsking(false)} onConfirm={() => run(key, () => api.host.stop({ project: project.id, copy: copy.key, servers: project.only }), { done: `已停掉${after(copy.title)}` })}>
          <p>裡面有不是從 DevDomain 啟動的。從 Visual Studio 開的話，偵錯也會結束。</p>
        </Confirm>
      )}
    </>
  )
}

/** 主資料夾和每個分支各一列：在不在跑、網址現在接到哪一份。 */
export function Copies({ project }: { project: Project }) {
  const { state, run } = useApp()
  const { use, blocked } = usePower(project)
  // 使用者自己指定、或剛建好的那一份，可能還不在資料夾的清單上
  const rows = [...project.folders, ...project.copies.filter((c) => !project.folders.some((f) => f.key === c.key))]
  if (rows.length === 0) return null
  return (
    <section className="copies">
      <h2>{rows.length > 1 ? '分支' : '資料夾'}</h2>
      <ul>
        {rows.map((row) => {
          const copy = project.copies.find((c) => c.key === row.key)
          const now = project.now === row.key
          const moving = copy?.servers.some((s) => s.state !== 'running')
          const url = secureUrl(copyDomain(project, row.key, mainServer(project)), state!.app.httpsPort)
          return (
            <li key={row.key} data-now={(now && rows.length > 1) || undefined}>
              <Dot tone={copy ? (moving ? 'moving' : 'on') : 'off'} label={copy ? (moving ? '正在變' : '在跑') : '沒有在跑'} />
              <div className="copy-name">
                <b>{row.title}</b>
                {row.branch && row.branch !== row.title && <small>{row.branch}</small>}
              </div>
              <span className="copy-ports">{portsText(project, copy)}</span>
              <div className="copy-actions">
                {rows.length > 1 &&
                  (now ? (
                    <span className="chip">使用中</span>
                  ) : (
                    copy && (
                      <Button className="btn-small" disabled={blocked} aria-label={`把網址切換到${after(row.title)}`} onClick={() => use(row.key, row.title)}>
                        切換
                      </Button>
                    )
                  ))}
                {copy && <StopCopy project={project} copy={copy} />}
                {!project.off && <StartCopy project={project} copy={row.key} />}
                {copy && rows.length > 1 && (
                  <a className="icon-btn" href={url} target="_blank" rel="noreferrer" title="打開這一份" aria-label={`打開${after(row.title)}`}>
                    <ExternalLink />
                  </a>
                )}
                {project.folders.some((f) => f.key === row.key) && (
                  <IconButton label={`打開${before(after(row.title))}的資料夾`} onClick={() => run(`open:${row.key}`, () => api.host.open(project.id, row.key))}>
                    <FolderOpen />
                  </IconButton>
                )}
              </div>
            </li>
          )
        })}
      </ul>
    </section>
  )
}
