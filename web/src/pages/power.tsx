import { Play, Square, X } from 'lucide-react'
import { type FormEvent, useEffect, useState } from 'react'
import { api } from '../lib/api'
import { errorsFrom, messageOf } from '../lib/problems'
import { currentCopy, missing, ours, serverTitle, startable } from '../lib/projects'
import type { Failure, Project } from '../lib/types'
import { Link } from '../router'
import { useApp } from '../state'
import { Button, Check, Field, IconButton, Select } from '../ui/controls'
import { Dialog } from '../ui/overlay'

export const logPath = (project: string, server: string, copy: string) => `/logs?${new URLSearchParams({ view: 'server', project, server, copy })}`

/** 應該一起啟動、但是開不了的專案，說明原因。 */
function explain({ skipped }: { skipped: string[] }, notify: (text: string, tone: 'bad') => void) {
  for (const why of skipped) notify(why, 'bad')
}

const REST = 1000

/** 「啟動」和「停止」出現在同一個位置。換成另一個之後停一下才能按，連點兩下才不會啟動後馬上停掉。 */
function useRest(): [resting: boolean, rest: () => void] {
  const [resting, setResting] = useState(false)
  useEffect(() => {
    if (!resting) return
    const timer = window.setTimeout(() => setResting(false), REST)
    return () => window.clearTimeout(timer)
  }, [resting])
  return [resting, () => setResting(true)]
}

/** 目前使用的那一份的啟動和停止。別的程式開的 server 不在這裡停，免得不小心關掉 Visual Studio 的偵錯。 */
export function Power({ project }: { project: Project }) {
  const { run, isBusy, notify } = useApp()
  const [resting, rest] = useRest()
  const key = `project:${project.id}`
  const act = async (work: () => Promise<unknown>) => {
    await run(key, work)
    rest()
  }
  const need = missing(project)
  const mine = ours(project)
  const some = (currentCopy(project)?.servers.length ?? 0) > 0
  const what = some ? need.map((s) => serverTitle(project, s)).join('、') : ''
  return (
    <>
      {need.length > 0 && (
        <Button className="btn-small" disabled={isBusy(key) || resting} onClick={() => act(async () => explain(await api.host.start({ project: project.id, copy: project.now }), notify))}>
          <Play />
          {/^[\x21-\x7e]/.test(what) ? `啟動 ${what}` : `啟動${what}`}
        </Button>
      )}
      {mine.length > 0 && (
        <Button className="btn-small" disabled={isBusy(key) || resting || mine.every((s) => s.state === 'stopping')} onClick={() => act(() => api.host.stop({ project: project.id, copy: project.now, ours: true }))}>
          <Square />
          停止
        </Button>
      )}
    </>
  )
}

/** 啟動失敗，或跑到一半自己停掉的說明。 */
export function FailureNote({ project, failure }: { project: Project; failure: Failure }) {
  const { run, isBusy } = useApp()
  const key = `project:${project.id}`
  const server = project.servers.find((s) => s.path === failure.path)
  const name = server ? serverTitle(project, server) : failure.path
  const where = project.folders.length > 1 ? `（${failure.title}）` : ''
  return (
    <div className="failure" role="status">
      <p>
        <b>
          {name}
          {where}
          {/[\x21-\x7e]$/.test(name + where) ? ' ' : ''}
          {failure.ran ? '自己停掉了' : '沒有啟動成功'}
        </b>
        {failure.code !== 0 && <span>結束代碼 {failure.code}</span>}
        {failure.log && <Link to={logPath(project.id, failure.path, failure.copy)}>看 log</Link>}
        <button type="button" className="text-btn" disabled={isBusy(key)} onClick={() => run(key, () => api.host.start({ project: project.id, copy: failure.copy, servers: [failure.path] }))}>
          再試一次
        </button>
        <IconButton label="關閉" onClick={() => run(`failure:${failure.job}`, () => api.host.clearFailure(failure.job))}>
          <X />
        </IconButton>
      </p>
      {failure.lines.length > 0 && <pre>{failure.lines.join('\n')}</pre>}
    </div>
  )
}

/** 選擇要啟動哪一份的哪些 server。 */
export function StartDialog({ project, onClose }: { project: Project; onClose: () => void }) {
  const { refresh, notify } = useApp()
  const [copy, setCopy] = useState(() => (project.folders.find((f) => startable(project, f.key).length > 0 && !project.copies.some((c) => c.key === f.key)) ?? project.folders[0])?.key ?? 'main')
  const servers = startable(project, copy)
  const [picked, setPicked] = useState<Record<string, boolean>>({})
  const [use, setUse] = useState(true)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const chosen = servers.filter((s) => picked[s.path] ?? s.together)
  const elsewhere = copy !== project.now && project.copies.length > 0
  const isBranch = copy !== 'main'

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setError('')
    try {
      explain(await api.host.start({ project: project.id, copy, servers: chosen.map((s) => s.path), use: elsewhere ? use : true, together: true }), notify)
      await refresh()
      onClose()
    } catch (err) {
      setError(errorsFrom(err)?.other ?? messageOf(err))
      setBusy(false)
    }
  }

  return (
    <Dialog
      title={`啟動 ${project.name}`}
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>取消</Button>
          <Button tone="fill" type="submit" form="start-form" busy={busy} disabled={chosen.length === 0}>
            啟動
          </Button>
        </>
      }
    >
      <form id="start-form" onSubmit={submit}>
        {error && (
          <p className="form-error" role="alert">
            {error}
          </p>
        )}
        {project.folders.length > 1 && (
          <Field label="哪一份" wide>
            {(p) => <Select {...p} value={copy} options={project.folders.map((f) => [f.key, f.branch && f.branch !== f.title ? `${f.title}（${f.branch}）` : f.title] as const)} onChange={setCopy} />}
          </Field>
        )}
        <div>
          {servers.map((s) => (
            <div className="start-server" key={s.path}>
              <Check checked={picked[s.path] ?? s.together} label={s.title} onChange={(on) => setPicked({ ...picked, [s.path]: on })} />
              <code>{s.command || '還沒有啟動指令，在「編輯」填'}</code>
            </div>
          ))}
          {servers.length === 0 && <p>這一份都在跑了。</p>}
          {isBranch && servers.length > chosen.length && <p className="fine">沒有啟動的，會用主資料夾的。</p>}
        </div>
        {elsewhere && <Check checked={use} label="開好之後切換過去" onChange={setUse} />}
      </form>
    </Dialog>
  )
}
