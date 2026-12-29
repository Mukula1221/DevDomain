import { Play, Search } from 'lucide-react'
import { type ReactNode, useMemo, useState } from 'react'
import { useLive, useNow } from '../hooks'
import { api } from '../lib/api'
import { merge, type RequestRow, rowOf } from '../lib/captures'
import { allOf } from '../lib/items'
import { t } from '../lib/lang'
import { captures, messages, requests, type Row } from '../lib/live'
import { duration, isCut, isFailed, toneOf, wordsOf } from '../lib/requests'
import { inScope, type Scope } from '../lib/scope'
import { clock } from '../lib/time'
import type { MessageEntry } from '../lib/types'
import { useRemembered } from '../preferences'
import { useApp } from '../state'
import { Button, Check, PauseIcon } from '../ui/controls'
import { Empty, Loading } from '../ui/page'
import { Marks } from './capture'
import { ClearButton } from './clear'
import { ExportNotes, ExportRequests } from './export'
import { RequestDetail } from './request-detail'

/** 還沒結束的，時間一直往上加。 */
function Elapsed({ since }: { since: string }) {
  return duration(Math.max(0, useNow(1000) - Date.parse(since)))
}

const keyOf = (r: RequestRow) => r.uuid ?? r.id

/** 連線記錄的表格，點一列看詳細。只看一個網域時不用再寫網域。 */
export function RequestTable({ rows, host = true }: { rows: RequestRow[]; host?: boolean }) {
  const [open, setOpen] = useState<RequestRow | null>(null)
  // 開著的時候清單可能又多了新的，從現在的位置找前後一筆
  const at = open ? rows.findIndex((r) => keyOf(r) === keyOf(open)) : -1
  const go = (to: number) => (at >= 0 && rows[to] ? () => setOpen(rows[to]!) : undefined)
  return (
    <>
      <div className="scroll">
        <table className="log">
          <thead>
            <tr>
              <th>{t('時間')}</th>
              <th>{t('狀態')}</th>
              <th>{t('方法')}</th>
              <th>{t('網址')}</th>
              <th className="where">{t('目標')}</th>
              <th className="num">{t('花費')}</th>
            </tr>
          </thead>
          <tbody>
            {rows.map((r) => (
              // 選取網址來複製時不要打開
              <tr key={keyOf(r)} onClick={() => window.getSelection()?.isCollapsed !== false && setOpen(r)}>
                <td>
                  <button type="button" className="row-open" aria-label={t('{time}，看詳細', clock(r.time))} aria-haspopup="dialog">
                    {clock(r.time)}
                  </button>
                </td>
                <td className="code" data-tone={r.running ? 'none' : toneOf(r.status)}>
                  {r.running ? t('進行中') : r.status || t('中斷')}
                </td>
                <td>{r.method}</td>
                <td className="url">
                  {host && <b>{r.host}</b>}
                  {r.uri}
                  <Marks row={r} />
                </td>
                <td className="where">
                  {r.target}
                  {r.branch && <small>{r.branch}</small>}
                </td>
                <td className="num">{r.running ? <Elapsed since={r.time} /> : isCut(r) ? '—' : duration(r.millis)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {open && <RequestDetail request={rows[at] ?? open} newer={go(at - 1)} older={go(at + 1)} onOpen={(capture) => setOpen(rowOf(capture))} onClose={() => setOpen(null)} />}
    </>
  )
}

const levels = (): Record<string, [text: string, tone: string]> => ({ DEBUG: [t('細節'), 'none'], INFO: [t('訊息'), 'none'], WARN: [t('注意'), 'warn'], ERROR: [t('錯誤'), 'bad'] })

function MessageTable({ rows }: { rows: Row<MessageEntry>[] }) {
  return (
    <div className="scroll">
      <table className="log">
        <thead>
          <tr>
            <th>{t('時間')}</th>
            <th>{t('等級')}</th>
            <th>{t('內容｜Caddy 的訊息')}</th>
          </tr>
        </thead>
        <tbody>
          {rows.map((r) => (
            <tr key={r.id}>
              <td>{clock(r.time)}</td>
              <td className="code" data-tone={levels()[r.level]?.[1]}>
                {levels()[r.level]?.[0] ?? r.level}
              </td>
              <td className="url">{r.text}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

interface ToolbarProps {
  live: boolean
  onLive: (on: boolean) => void
  query: string
  onQuery: (text: string) => void
  /** 各自的篩選，放在搜尋旁邊。 */
  children?: ReactNode
  /** 放在最右邊的按鈕。 */
  extra?: ReactNode
}

/** 記錄上面那一排：搜尋、篩選、停在這裡。 */
export function LogToolbar({ live, onLive, query, onQuery, children, extra }: ToolbarProps) {
  return (
    <div className="toolbar">
      <label className="search">
        <Search aria-hidden="true" />
        <input type="search" aria-label={t('搜尋記錄')} placeholder={t('搜尋')} value={query} onChange={(e) => onQuery(e.target.value)} />
      </label>
      {children}
      <span className="grow" />
      {extra}
      <Button onClick={() => onLive(!live)}>
        {live ? <PauseIcon /> : <Play />}
        {live ? t('停在這裡') : t('繼續更新')}
      </Button>
    </div>
  )
}

/** 停在這裡時，畫面上留著按下去那時候的。背景照樣在讀，繼續更新就接得上。 */
export function useHeld<T>(rows: T[] | null) {
  const [held, setHeld] = useState<T[] | null>(null)
  return { rows: held ?? rows, live: held === null, setLive: (go: boolean) => setHeld(go ? null : (rows ?? [])) }
}

/** 連線記錄。有 scope 就只看那幾個網域的，of 是同樣的範圍寫在網址上的樣子。 */
export function Requests({ scope, of = '', children }: { scope?: Scope; of?: string; children?: ReactNode }) {
  const app = useApp()
  const logged = useLive(requests)
  const kept = useLive(captures)
  const { rows, live, setLive } = useHeld(useMemo(() => logged && merge(logged, kept ?? []), [logged, kept]))
  const [query, setQuery] = useState('')
  const [problems, setProblems] = useRemembered('logs-problems', '')
  const words = query.trim().toLowerCase()
  const wanted = inScope(scope, allOf(app))
  const mine = rows?.filter((r) => wanted(r.host))
  const shown = mine?.filter((r) => (!problems || isFailed(r)) && (!words || wordsOf(r).includes(words)))
  const restart = () => {
    requests.restart()
    captures.restart()
  }
  return (
    <>
      <LogToolbar live={live} onLive={setLive} query={query} onQuery={setQuery} extra={
        <>
          <ExportRequests of={scope ? of : ''} search={query} problems={problems !== ''} />
          {!scope && <ClearButton work={api.clearLogs} done={t('已清除記錄')} onDone={restart} />}
        </>
      }>
        {children}
        <Check checked={problems !== ''} label={t('只看有問題的')} onChange={(on) => setProblems(on ? '1' : '')} />
      </LogToolbar>
      {!mine || !shown ? (
        <Loading />
      ) : mine.length === 0 ? (
        <Empty>{scope ? t('還沒有連線記錄。用瀏覽器打開這個網域就會出現。') : t('還沒有連線記錄。用瀏覽器打開任何一個網域就會出現。')}</Empty>
      ) : shown.length === 0 ? (
        <Empty>{t('沒有符合條件的記錄。')}</Empty>
      ) : (
        <RequestTable rows={shown} host={!scope || new Set(mine.map((r) => r.host)).size > 1} />
      )}
    </>
  )
}

/** Caddy 自己的訊息，例如憑證和設定的問題。 */
export function Messages() {
  const { rows, live, setLive } = useHeld(useLive(messages))
  const [query, setQuery] = useState('')
  const [problems, setProblems] = useRemembered('logs-problems', '')
  const words = query.trim().toLowerCase()
  const shown = rows?.filter((r) => (!problems || r.level === 'WARN' || r.level === 'ERROR') && (!words || r.text.toLowerCase().includes(words)))
  return (
    <>
      <LogToolbar live={live} onLive={setLive} query={query} onQuery={setQuery} extra={
        <>
          <ExportNotes title={t('匯出 Caddy 訊息')} path="/api/messages/export" />
          <ClearButton work={api.clearMessages} done={t('已清除記錄')} onDone={() => messages.restart()} />
        </>
      }>
        <Check checked={problems !== ''} label={t('只看有問題的')} onChange={(on) => setProblems(on ? '1' : '')} />
      </LogToolbar>
      {!shown ? <Loading /> : shown.length === 0 ? <Empty>{t('沒有符合條件的訊息。')}</Empty> : <MessageTable rows={shown} />}
    </>
  )
}