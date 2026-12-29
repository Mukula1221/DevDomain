import { Play, Search, Trash2 } from 'lucide-react'
import { type ReactNode, useState } from 'react'
import { useLive } from '../hooks'
import { api } from '../lib/api'
import { type Item, itemOfHost } from '../lib/items'
import { t } from '../lib/lang'
import { type Live, messages, requests, type Row } from '../lib/live'
import { clock } from '../lib/time'
import type { LogEntry, MessageEntry } from '../lib/types'
import { useRemembered } from '../preferences'
import { useApp } from '../state'
import { Button, Check, PauseIcon } from '../ui/controls'
import { Empty, Loading } from '../ui/page'

/** 這幾個網域的連線。all 是全部的網域，要都看過才知道是誰的。 */
export const isOf = (items: Item[], all: Item[]) => (r: LogEntry) => {
  const key = itemOfHost(all, r.host)?.key
  return items.some((i) => i.key === key)
}

const tone = (status: number) => (status >= 500 || status === 0 ? 'bad' : status >= 400 ? 'warn' : 'ok')
const duration = (ms: number) => (ms >= 1000 ? `${(ms / 1000).toFixed(1)} s` : `${Math.max(1, Math.round(ms))} ms`)

/** 連線記錄的表格。只看一個網域時不用再寫網域。 */
export function RequestTable({ rows, host = true }: { rows: Row<LogEntry>[]; host?: boolean }) {
  return (
    <div className="scroll">
      <table className="log">
        <thead>
          <tr>
            <th>{t('時間')}</th>
            <th>{t('狀態')}</th>
            <th>{t('方法')}</th>
            <th>{t('網址')}</th>
            <th className="num">{t('花費')}</th>
          </tr>
        </thead>
        <tbody>
          {rows.map((r) => (
            <tr key={r.id}>
              <td>{clock(r.time)}</td>
              <td className="code" data-tone={tone(r.status)}>
                {r.status || t('中斷')}
              </td>
              <td>{r.method}</td>
              <td className="url">
                {host && <b>{r.host}</b>}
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
function useHeld<T>(live: Live<T>, on: boolean) {
  const rows = useLive(live, on)
  const [held, setHeld] = useState<Row<T>[] | null>(null)
  return { rows: held ?? rows, live: held === null, setLive: (go: boolean) => setHeld(go ? null : (rows ?? [])) }
}

function ClearButton() {
  const { run, isBusy } = useApp()
  const clear = async () => {
    if (!(await run('clear-logs', api.clearLogs, { done: t('已清除記錄') }))) return
    requests.restart()
    messages.restart()
  }
  return (
    <Button busy={isBusy('clear-logs')} onClick={clear}>
      <Trash2 />
      {t('清除')}
    </Button>
  )
}

/** 連線記錄。有 items 就只看那幾個網域的。 */
export function Requests({ items, children }: { items?: Item[]; children?: ReactNode }) {
  const { own, auto } = useApp()
  const { rows, live, setLive } = useHeld(requests, true)
  const [query, setQuery] = useState('')
  const [problems, setProblems] = useRemembered('logs-problems', '')
  const words = query.trim().toLowerCase()
  const mine = items ? rows?.filter(isOf(items, [...own, ...auto])) : rows
  const shown = mine?.filter((r) => (!problems || r.status >= 400 || r.status === 0) && (!words || `${r.method} ${r.host}${r.uri} ${r.status}`.toLowerCase().includes(words)))
  return (
    <>
      <LogToolbar live={live} onLive={setLive} query={query} onQuery={setQuery} extra={!items && <ClearButton />}>
        {children}
        <Check checked={problems !== ''} label={t('只看有問題的')} onChange={(on) => setProblems(on ? '1' : '')} />
      </LogToolbar>
      {!mine || !shown ? (
        <Loading />
      ) : mine.length === 0 ? (
        <Empty>{items ? t('還沒有連線記錄。用瀏覽器打開這個網域就會出現。') : t('還沒有連線記錄。用瀏覽器打開任何一個網域就會出現。')}</Empty>
      ) : shown.length === 0 ? (
        <Empty>{t('沒有符合條件的記錄。')}</Empty>
      ) : (
        <RequestTable rows={shown} host={!items || new Set(mine.map((r) => r.host)).size > 1} />
      )}
    </>
  )
}

/** Caddy 自己的訊息，例如憑證和設定的問題。 */
export function Messages({ children }: { children?: ReactNode }) {
  const { rows, live, setLive } = useHeld(messages, true)
  const [query, setQuery] = useState('')
  const [problems, setProblems] = useRemembered('logs-problems', '')
  const words = query.trim().toLowerCase()
  const shown = rows?.filter((r) => (!problems || r.level === 'WARN' || r.level === 'ERROR') && (!words || r.text.toLowerCase().includes(words)))
  return (
    <>
      <LogToolbar live={live} onLive={setLive} query={query} onQuery={setQuery} extra={<ClearButton />}>
        {children}
        <Check checked={problems !== ''} label={t('只看有問題的')} onChange={(on) => setProblems(on ? '1' : '')} />
      </LogToolbar>
      {!shown ? <Loading /> : shown.length === 0 ? <Empty>{t('沒有符合條件的訊息。')}</Empty> : <MessageTable rows={shown} />}
    </>
  )
}
