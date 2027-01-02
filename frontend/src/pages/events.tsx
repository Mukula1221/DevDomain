import { ArrowRightLeft, BellOff, CircleCheck, Eraser, GitBranch, HardDrive, type LucideIcon, Pause, Pencil, Play, Plus, Power, RotateCcw, RotateCw, Server, Settings, Smartphone, Square, Trash2, TriangleAlert } from 'lucide-react'
import type { ReactNode } from 'react'
import { useLog } from '../hooks'
import { api } from '../lib/api'
import { isFiltered } from '../lib/filter'
import { allOf } from '../lib/items'
import { current, t } from '../lib/lang'
import type { Row } from '../lib/live'
import { eventsOf, type Scope } from '../lib/scope'
import { dayClock } from '../lib/time'
import type { EventEntry } from '../lib/types'
import { Link } from '../router'
import { ClearButton } from '../site/clear'
import { ExportNotes } from '../site/export'
import { FilterButton, FilterChips } from '../site/log-filter'
import { LogToolbar, MoreRows, useFilter } from '../site/requests'
import { useApp } from '../state'
import { Empty, Loading } from '../ui/page'

const icons: Record<string, LucideIcon> = {
  start: Play, ready: CircleCheck, restart: RotateCw, stop: Square, crash: TriangleAlert, fail: TriangleAlert, switch: GitBranch, add: Plus, change: Pencil, remove: Trash2,
  pause: Pause, resume: Play, settings: Settings, restore: RotateCcw, caddy: Server, app: Power, clear: Eraser, down: TriangleAlert, up: CircleCheck, alert: BellOff, share: Smartphone, disk: HardDrive,
}

/** 誰做的。DevDomain 自己做的是空白。 */
export function whoOf(by = ''): string {
  const known: Record<string, string> = { web: t('網頁'), command: t('指令'), tray: t('系統匣圖示'), visit: t('開啟網址'), outside: t('其他地方') }
  return known[by] ?? by.replace(/^ai:/, '')
}

/** 點了要去哪裡。已經刪掉的沒有地方可以去。 */
export function pathOfEvent({ project, site, crate, kind, at, server, run }: EventEntry, { own, groups, state }: Pick<ReturnType<typeof useApp>, 'own' | 'groups' | 'state'>): string | undefined {
  if (crate) return `/containers?${new URLSearchParams({ find: crate })}`
  if (kind === 'disk') return '/settings/storage'
  const forward = site && state?.config?.forwards.find((f) => f.id === site)
  if (forward) return `/ports/${forward.id}`
  const path = own.find((i) => i.site?.id === site)?.path ?? groups.find((g) => g.item.project!.id === project)?.item.path
  if (!path || !project || (kind !== 'crash' && kind !== 'fail')) return path
  if (run) return `${path}/log?${new URLSearchParams({ server: server ?? '', run })}`
  return server === undefined ? `${path}/log?${new URLSearchParams({ at })}` : path // 以前的事件沒有記是哪一次，用時間找
}

export function EventTable({ rows }: { rows: Row<EventEntry>[] }) {
  const app = useApp()
  return (
    <div className="scroll">
      <table className="log events">
        <thead>
          <tr>
            <th>{t('時間')}</th>
            <th>{t('事件內容')}</th>
            <th>{t('操作者')}</th>
          </tr>
        </thead>
        <tbody>
          {rows.map((e) => {
            const Icon = icons[e.kind] ?? ArrowRightLeft
            const to = pathOfEvent(e, app)
            const who = whoOf(e.by)
            return (
              <tr key={e.id} data-tone={e.bad ? 'bad' : e.kind === 'ready' ? 'ok' : undefined}>
                <td>{dayClock(e.at)}</td>
                <td className="url">
                  <span>
                    <Icon aria-hidden="true" />
                    <span>
                      {e.bad && <span className="sr-only">{t('錯誤｜事件')}</span>}
                      {to ? <Link className="name-link" to={to}>{e.text}</Link> : e.text}
                      {who && <small>{who}</small>}
                    </span>
                  </span>
                </td>
                <td>{who}</td>
              </tr>
            )
          })}
        </tbody>
      </table>
    </div>
  )
}

/** 發生過的事，新的在上面。children 是選網域的那一格。 */
export function Events({ scope, children }: { scope?: Scope; children: ReactNode }) {
  const app = useApp()
  const { filter, query, all, set, live, pause } = useFilter(eventsOf(scope, allOf(app)))
  // 文字是後端翻好的，換了語言要重新讀
  const { page, loading, more, restart } = useLog(api.events, `${query}&lang=${current()}`)
  const filtered = isFiltered(filter)
  // 電腦那邊的和 container 這邊的分開讀進來，晚到的可能比較早發生
  const rows = page?.rows.toSorted((a, b) => Date.parse(b.at) - Date.parse(a.at))
  return (
    <>
      <LogToolbar
        live={live}
        onLive={(go) => pause(go, rows?.[0]?.at)}
        query={filter.search}
        onQuery={(search) => set({ search })}
        extra={
          <>
            <ExportNotes title={t('匯出事件')} saying={t('正在匯出事件')} path="/api/events/export" query={query} all={filtered ? all : undefined} />
            {!scope && <ClearButton work={api.clearEvents} done={t('已清除事件')} onDone={restart} ask={{ title: t('清除事件'), text: t('會刪除全部的事件，無法復原。') }} />}
          </>
        }
      >
        {children}
        <FilterButton value={filter} onChange={set} plain />
      </LogToolbar>
      {filtered && <FilterChips value={filter} total={page?.total} onChange={set} />}
      {!page || !rows ? (
        <Loading />
      ) : rows.length === 0 ? (
        <Empty>{filtered ? t('沒有符合條件的事件。') : t('尚無事件。')}</Empty>
      ) : (
        <div>
          <EventTable rows={rows} />
          <MoreRows shown={rows.length} total={page.total} loading={loading} onMore={more} />
        </div>
      )}
    </>
  )
}