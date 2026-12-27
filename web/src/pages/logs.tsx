import { Pause, Play, Search, Trash2 } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { api, type LogPage } from '../lib/api'
import { type LogView, viewToShow } from '../lib/logs'
import { projectOfHost, projectSite } from '../lib/projects'
import { siteOfHost } from '../lib/sites'
import { clock } from '../lib/time'
import type { LogEntry, MessageEntry } from '../lib/types'
import { useQuery } from '../router'
import { useRemembered } from '../preferences'
import { useApp } from '../state'
import { Button, Check, Segmented, Select } from '../ui/controls'
import { type LogTarget, ServerLog, ServerLogPicker, useServerLog } from './server-log'

const KEEP = 1000

/** 每一列有固定的編號。前面加了新的，舊的列才不會整個重做，正在選取的文字也不會不見。 */
type Row<T> = T & { id: number }

/** 每秒接著上次的位置往下讀，新的放前面。 */
function useLiveLog<T>(read: (cursor: string) => Promise<LogPage<T>>, live: boolean, version: number): Row<T>[] | null {
  const [rows, setRows] = useState<Row<T>[] | null>(null)
  const cursor = useRef('')
  const nextId = useRef(0)

  useEffect(() => {
    cursor.current = ''
    setRows(null)
  }, [read, version])

  useEffect(() => {
    if (!live) return
    let timer = 0
    let stopped = false
    const tick = async () => {
      window.clearTimeout(timer)
      if (document.hidden) return
      try {
        const page = await read(cursor.current)
        if (stopped) return
        cursor.current = page.next
        const newest = page.entries.map((e) => ({ ...e, id: nextId.current++ })).toReversed()
        setRows((old) => (old && newest.length === 0 ? old : [...newest, ...(old ?? [])].slice(0, KEEP)))
      } catch {
        // 斷線時最上面的色塊會說明，這裡繼續試就好
      }
      if (!stopped) timer = window.setTimeout(tick, 1000)
    }
    void tick()
    document.addEventListener('visibilitychange', tick)
    return () => {
      stopped = true
      window.clearTimeout(timer)
      document.removeEventListener('visibilitychange', tick)
    }
  }, [read, live, version])
  return rows
}

const tone = (status: number) => (status >= 500 ? 'bad' : status >= 400 ? 'warn' : 'ok')
const duration = (ms: number) => (ms >= 1000 ? `${(ms / 1000).toFixed(1)} s` : `${Math.max(1, Math.round(ms))} ms`)

function Requests({ rows, siteId, words, errorsOnly }: { rows: Row<LogEntry>[]; siteId: string; words: string; errorsOnly: boolean }) {
  const { state } = useApp()
  const sites = state?.config?.sites ?? []
  const projects = state?.host.state?.projects ?? []
  const owner = (host: string) => {
    const site = siteOfHost(sites, host)
    const found = site ? undefined : projectOfHost(projects, host)
    return site?.id ?? (found && projectSite(found.project.id))
  }
  const shown = rows.filter(
    (r) => (!siteId || owner(r.host) === siteId) && (!errorsOnly || r.status >= 400) && (!words || `${r.method} ${r.host}${r.uri} ${r.status}`.toLowerCase().includes(words)),
  )
  if (rows.length === 0) return <p className="empty">還沒有連線記錄。用瀏覽器打開任何一個網域就會出現。</p>
  if (shown.length === 0) return <p className="empty">沒有符合條件的記錄。</p>
  return (
    <div className="scroll">
      <table className="log">
        <thead>
          <tr>
            <th>時間</th>
            <th>狀態</th>
            <th>方法</th>
            <th>網址</th>
            <th className="num">花費</th>
          </tr>
        </thead>
        <tbody>
          {shown.map((r) => (
            <tr key={r.id}>
              <td>{clock(r.time)}</td>
              <td className={`status status-${tone(r.status)}`}>{r.status}</td>
              <td>{r.method}</td>
              <td className="url">
                <b>{r.host}</b>
                {r.uri}
              </td>
              <td className="num">{duration(r.millis)}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

const levels: Record<string, string> = { DEBUG: '細節', INFO: '訊息', WARN: '注意', ERROR: '錯誤' }

function Messages({ rows, words, errorsOnly }: { rows: Row<MessageEntry>[]; words: string; errorsOnly: boolean }) {
  const shown = rows.filter((r) => (!errorsOnly || r.level === 'WARN' || r.level === 'ERROR') && (!words || r.text.toLowerCase().includes(words)))
  if (shown.length === 0) return <p className="empty">沒有符合條件的訊息。</p>
  return (
    <div className="scroll">
      <table className="log">
        <thead>
          <tr>
            <th>時間</th>
            <th>等級</th>
            <th>內容</th>
          </tr>
        </thead>
        <tbody>
          {shown.map((r) => (
            <tr key={r.id}>
              <td>{clock(r.time)}</td>
              <td className={`status status-${r.level === 'ERROR' ? 'bad' : r.level === 'WARN' ? 'warn' : 'none'}`}>{levels[r.level] ?? r.level}</td>
              <td className="url">{r.text}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

const readLogs = (cursor: string) => api.logs(cursor)
const readMessages = (cursor: string) => api.messages(cursor)
const noTarget: LogTarget = { project: '', server: '', copy: '' }

export function LogsPage() {
  const { state, run, isBusy } = useApp()
  const query = useQuery()
  // 從別的地方點進來時照網址的，自己打開時用上次看的
  const [remembered, remember] = useRemembered('logs', 'requests')
  const [chosen, choose] = useState<LogView>(query.get('view') === 'server' ? 'server' : query.size > 0 ? 'requests' : (remembered as LogView))
  const view = viewToShow(chosen, state)
  const setView = (next: LogView) => {
    choose(next)
    remember(next)
  }
  const [target, setTarget] = useState<LogTarget>({ project: query.get('project') ?? '', server: query.get('server') ?? '', copy: query.get('copy') ?? '' })
  const [siteId, setSiteId] = useState(query.get('site') ?? '')
  const [text, setText] = useState('')
  const [problems, setProblems] = useRemembered('logs-problems', '')
  const errorsOnly = problems !== ''
  const [live, setLive] = useState(true)
  const [version, setVersion] = useState(0)
  const requests = useLiveLog(readLogs, live && view === 'requests', version)
  const messages = useLiveLog(readMessages, live && view === 'messages', version)
  const words = text.trim().toLowerCase()
  const sites = state?.config?.sites ?? []
  const projects = state?.host.state?.projects ?? []
  const rows = view === 'requests' ? requests : messages
  // 沒有指定，或專案已經移除時，先看第一個
  const known = projects.some((p) => p.id === target.project && p.servers.some((s) => s.path === target.server))
  const first = projects[0]
  const shown = known || !first ? target : { project: first.id, server: first.servers[0]?.path ?? '', copy: '' }
  const [serverRun, setServerRun] = useState('')
  const reading = useServerLog(view === 'server' ? shown : noTarget, serverRun, live)

  return (
    <>
      <div className="page-head">
        <h1>連線記錄</h1>
        <div className="row">
          <Button onClick={() => setLive(!live)}>
            {live ? <Pause /> : <Play />}
            {live ? '停在這裡' : '繼續更新'}
          </Button>
          {view !== 'server' && (
            <Button busy={isBusy('clear-logs')} onClick={async () => (await run('clear-logs', api.clearLogs, { done: '已清除記錄' })) && setVersion((v) => v + 1)}>
              <Trash2 />
              清除
            </Button>
          )}
        </div>
      </div>
      <div className="filters">
        <Segmented
          label="記錄的種類"
          value={view}
          options={[
            ['requests', '連線'],
            ['messages', 'Caddy 訊息'],
            ...(projects.length > 0 ? [['server', 'server log'] as const] : []),
          ]}
          onChange={setView}
        />
        {view === 'requests' && (
          <Select aria-label="網域" value={siteId} options={[['', '全部網域'], ...projects.map((p) => [projectSite(p.id), `${p.name}.localhost`] as const), ...sites.map((s) => [s.id, s.name || s.domains[0]!] as const)]} onChange={setSiteId} />
        )}
        {view === 'server' && (
          <ServerLogPicker
            projects={projects}
            target={shown}
            reading={reading}
            onRun={setServerRun}
            onTarget={(t) => {
              setServerRun('')
              setTarget(t)
            }}
          />
        )}
        <label className="search">
          <Search aria-hidden="true" />
          <input type="search" aria-label="搜尋記錄" placeholder="搜尋" value={text} onChange={(e) => setText(e.target.value)} />
        </label>
        {view !== 'server' && <Check checked={errorsOnly} label="只看有問題的" onChange={(on) => setProblems(on ? '1' : '')} />}
      </div>
      {view === 'server' ? (
        <ServerLog reading={reading} words={words} />
      ) : rows === null ? (
        <div className="skeleton" role="status" aria-label="讀取中" />
      ) : view === 'requests' ? (
        <Requests rows={rows as Row<LogEntry>[]} siteId={siteId} words={words} errorsOnly={errorsOnly} />
      ) : (
        <Messages rows={rows as Row<MessageEntry>[]} words={words} errorsOnly={errorsOnly} />
      )}
    </>
  )
}
