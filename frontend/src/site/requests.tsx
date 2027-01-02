import { Play } from 'lucide-react'
import { type ReactNode, useMemo, useState } from 'react'
import { useCaptures, useLog, useNow, useSettled } from '../hooks'
import { api } from '../lib/api'
import { merge, type RequestRow, rowOf } from '../lib/captures'
import { isFiltered, type LogFilter, noFilter, queryOf } from '../lib/filter'
import { allOf } from '../lib/items'
import { t } from '../lib/lang'
import type { Row } from '../lib/live'
import { duration, isCut, toneOf } from '../lib/requests'
import { hostsOf, type Scope } from '../lib/scope'
import { clock } from '../lib/time'
import type { MessageEntry } from '../lib/types'
import { useRemembered } from '../preferences'
import { useApp } from '../state'
import { Button, PauseIcon, SearchBox } from '../ui/controls'
import { Empty, Loading } from '../ui/page'
import { Marks } from './capture'
import { ClearButton } from './clear'
import { ClearLogs } from './clear-logs'
import { ExportNotes, ExportRequests } from './export'
import { FilterButton, FilterChips } from './log-filter'
import { RequestDetail } from './request-detail'
import { Notice } from './status'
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
              <th className="num">{t('回應時間')}</th>
            </tr>
          </thead>
          <tbody>
            {rows.map((r) => (
              // 選取網址來複製時不要打開
              <tr key={keyOf(r)} onClick={() => window.getSelection()?.isCollapsed !== false && setOpen(r)}>
                <td>
                  <button type="button" className="row-open" aria-label={t('{time}，檢視詳細資料', clock(r.time))} aria-haspopup="dialog">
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

const levels = (): Record<string, [text: string, tone: string]> => ({ DEBUG: [t('偵錯'), 'none'], INFO: [t('資訊｜記錄等級'), 'none'], WARN: [t('警告'), 'warn'], ERROR: [t('錯誤'), 'bad'] })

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

/** 記錄上面那一排：搜尋、篩選、暫停更新。 */
export function LogToolbar({ live, onLive, query, onQuery, children, extra }: ToolbarProps) {
  return (
    <div className="toolbar">
      <SearchBox label={t('搜尋記錄')} value={query} onChange={onQuery} />
      {children}
      <span className="grow" />
      {extra}
      <Button onClick={() => onLive(!live)}>
        {live ? <PauseIcon /> : <Play />}
        {live ? t('暫停更新') : t('繼續更新')}
      </Button>
    </div>
  )
}

/** 篩選和暫停更新。暫停就是只看到那一刻為止，匯出和載入更多才會跟畫面一樣。「只顯示錯誤」會記住。 */
export function useFilter(more: [string, string][] = []) {
  const [problems, setProblems] = useRemembered('logs-problems', '')
  const [rest, setRest] = useState<LogFilter>(noFilter)
  const [paused, setPaused] = useState('')
  const filter: LogFilter = { ...rest, status: rest.status || (problems ? 'problems' : '') }
  const settled = useSettled(filter.search)
  const scope = JSON.stringify([more, { ...filter, search: settled }])
  // 換了條件才重新算「最近 1 小時」是從什麼時候開始
  const wanted = useMemo(() => {
    const [more, filter] = JSON.parse(scope) as [[string, string][], LogFilter]
    return { query: queryOf(filter, Date.now(), more), all: new URLSearchParams(more).toString() }
  }, [scope])
  const until = (query: string) => {
    const q = new URLSearchParams(query)
    const set = q.get('until')
    if (paused && (!set || Date.parse(set) > Date.parse(paused))) q.set('until', paused)
    return q.toString()
  }
  return {
    filter,
    query: until(wanted.query),
    /** 同樣的範圍，沒有篩選。 */
    all: until(wanted.all),
    set: (part: Partial<LogFilter>) => {
      if (part.status !== undefined) setProblems(part.status === 'problems' ? '1' : '')
      setRest((old) => ({ ...old, ...part, ...(part.status === 'problems' && { status: '' }) }))
    },
    live: paused === '',
    /** newest 是畫面上最新的一筆的時間。電腦和 container 的時鐘可能差一點，不能用現在的時間。 */
    pause: (go: boolean, newest?: string) => setPaused(go ? '' : new Date((newest ? Date.parse(newest) : Date.now()) + 1).toISOString()),
  }
}

/** 後端一次最多給幾筆，再舊的要用時間篩選。 */
const MOST = 10_000

/** 列出來的不是全部時，下面說總共幾筆，可以再多看一些。least 是 total 沒有算完，實際上更多。 */
export function MoreRows({ shown, total, least = false, loading, onMore }: { shown: number; total: number; least?: boolean; loading: boolean; onMore: () => void }) {
  const counts = [shown.toLocaleString('en'), total.toLocaleString('en')] as const
  return (
    <div className="row more-rows">
      {(shown < total || least) && shown < MOST && (
        <Button busy={loading} onClick={onMore}>
          {t('載入更多')}
        </Button>
      )}
      <small>{least ? t('已顯示{shown}筆，共{total}筆以上', ...counts) : shown < total ? t('已顯示{shown}筆，共{total}筆', ...counts) : t('共{n}筆', total)}</small>
    </div>
  )
}

/** 連線記錄。有 scope 就只看那幾個網域的，of 是同樣的範圍寫在網址上的樣子。 */
export function Requests({ scope, of = '', children, record }: { scope?: Scope; of?: string; children?: ReactNode; record?: ReactNode }) {
  const app = useApp()
  const { filter, query, all, set, live, pause } = useFilter(hostsOf(scope, allOf(app)).map((host) => ['host', host]))
  const { page, keep, loading, more, restart } = useLog(api.logs, query)
  const { page: kept, restart: again } = useCaptures(query, keep)
  const rows = page && merge(page.rows, kept?.rows ?? [], page.rows.length < page.total || !!page.more)
  // 重送的，和連線記錄已經刪掉的那一段，只有記下的內容裡有，匯出時也有。進行中的還沒結束，不算
  const total = page && rows ? page.total + rows.filter((r) => r.id === 0 && !r.running).length + (kept?.older ?? 0) : 0
  const least = page?.more || kept?.more
  const filtered = isFiltered(filter)
  return (
    <>
      <LogToolbar
        live={live}
        onLive={(go) => pause(go, rows?.find((r) => !r.running)?.time)}
        query={filter.search}
        onQuery={(search) => set({ search })}
        extra={
          <>
            {record}
            <ExportRequests query={query} all={filtered ? all : undefined} />
            <ClearLogs of={scope ? of : ''} filter={filter} onDone={() => (restart(), again())} />
          </>
        }
      >
        {children}
        <FilterButton value={filter} onChange={set} />
      </LogToolbar>
      {kept?.stopped && <Notice title={t('已停止記錄完整內容：{why}', kept.stopped)} />}
      {filtered && <FilterChips value={filter} total={rows ? total : undefined} least={least} onChange={set} />}
      {!rows ? (
        <Loading />
      ) : rows.length === 0 ? (
        <Empty>{filtered ? t('沒有符合條件的記錄。') : t('尚無連線記錄。')}</Empty>
      ) : (
        <div>
          <RequestTable rows={rows} host={!scope || new Set(rows.map((r) => r.host)).size > 1} />
          <MoreRows shown={rows.filter((r) => !r.running).length} total={total} least={least} loading={loading} onMore={more} />
        </div>
      )}
    </>
  )
}

/** Caddy 自己的訊息，例如憑證和設定的問題。 */
export function Messages() {
  const { filter, query, all, set, live, pause } = useFilter()
  const { page, loading, more, restart } = useLog(api.messages, query)
  const filtered = isFiltered(filter)
  return (
    <>
      <LogToolbar
        live={live}
        onLive={(go) => pause(go, page?.rows[0]?.time)}
        query={filter.search}
        onQuery={(search) => set({ search })}
        extra={
          <>
            <ExportNotes title={t('匯出 Caddy 訊息')} saying={t('正在匯出 Caddy 訊息')} path="/api/messages/export" query={query} all={filtered ? all : undefined} />
            <ClearButton work={api.clearMessages} done={t('已清除記錄')} onDone={restart} ask={{ title: t('清除 Caddy 訊息'), text: t('會刪除全部的 Caddy 訊息，無法復原。') }} />
          </>
        }
      >
        <FilterButton value={filter} onChange={set} plain />
      </LogToolbar>
      {filtered && <FilterChips value={filter} total={page?.total} least={page?.more} onChange={set} />}
      {!page ? (
        <Loading />
      ) : page.rows.length === 0 ? (
        <Empty>{filtered ? t('沒有符合條件的記錄。') : t('尚無訊息。')}</Empty>
      ) : (
        <div>
          <MessageTable rows={page.rows} />
          <MoreRows shown={page.rows.length} total={page.total} least={page.more} loading={loading} onMore={more} />
        </div>
      )}
    </>
  )
}