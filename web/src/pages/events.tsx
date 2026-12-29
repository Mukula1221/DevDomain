import { ArrowRightLeft, BellOff, CircleCheck, Eraser, GitBranch, type LucideIcon, Pause, Pencil, Play, Plus, Power, RotateCcw, RotateCw, Server, Settings, Smartphone, Square, Trash2, TriangleAlert } from 'lucide-react'
import { type ReactNode, useEffect, useState } from 'react'
import { useLive } from '../hooks'
import { api } from '../lib/api'
import { allOf } from '../lib/items'
import { current, t } from '../lib/lang'
import { events, type Row } from '../lib/live'
import { ownsEvent, type Scope } from '../lib/scope'
import { dayClock } from '../lib/time'
import type { EventEntry } from '../lib/types'
import { useRemembered } from '../preferences'
import { Link } from '../router'
import { ClearButton } from '../site/clear'
import { ExportNotes } from '../site/export'
import { LogToolbar, useHeld } from '../site/requests'
import { useApp } from '../state'
import { Check } from '../ui/controls'
import { Empty, Loading } from '../ui/page'

const icons: Record<string, LucideIcon> = {
  start: Play, ready: CircleCheck, restart: RotateCw, stop: Square, crash: TriangleAlert, fail: TriangleAlert, switch: GitBranch, add: Plus, change: Pencil, remove: Trash2,
  pause: Pause, resume: Play, settings: Settings, restore: RotateCcw, caddy: Server, app: Power, clear: Eraser, down: TriangleAlert, up: CircleCheck, alert: BellOff, share: Smartphone,
}

/** 誰做的。DevDomain 自己做的是空白。 */
export function whoOf(by = ''): string {
  const known: Record<string, string> = { web: t('網頁'), command: t('指令'), tray: t('右下角的圖示'), visit: t('打開網址'), outside: t('別的地方') }
  return known[by] ?? by.replace(/^ai:/, '')
}

/** 點了要去哪裡。已經刪掉的沒有地方可以去。 */
export function pathOfEvent({ project, site }: EventEntry, { own, groups, state }: Pick<ReturnType<typeof useApp>, 'own' | 'groups' | 'state'>): string | undefined {
  const forward = site && state?.config?.forwards.find((f) => f.id === site)
  if (forward) return `/ports/${forward.id}`
  return own.find((i) => i.site?.id === site)?.path ?? groups.find((g) => g.item.project!.id === project)?.item.path
}

export function EventTable({ rows }: { rows: Row<EventEntry>[] }) {
  const app = useApp()
  return (
    <div className="scroll">
      <table className="log events">
        <thead>
          <tr>
            <th>{t('時間')}</th>
            <th>{t('發生什麼事')}</th>
            <th>{t('誰做的')}</th>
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
                      {e.bad && <span className="sr-only">{t('有問題｜事件')}</span>}
                      {to ? <Link to={to}>{e.text}</Link> : e.text}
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

let said = '' // 讀進來的是哪一種語言

/** 發生過的事，新的在上面。children 是選網域的那一格。 */
export function Events({ scope, children }: { scope?: Scope; children: ReactNode }) {
  const app = useApp()
  const { rows, live, setLive } = useHeld(useLive(events))
  const [query, setQuery] = useState('')
  const [problems, setProblems] = useRemembered('logs-problems', '')
  const lang = current()
  useEffect(() => {
    if (said && said !== lang) events.restart() // 文字是後端翻好的，換了語言要重新讀
    said = lang
  }, [lang])
  const words = query.trim().toLowerCase()
  const wanted = ownsEvent(scope, allOf(app))
  const mine = rows?.filter(wanted)
  const shown = mine?.filter((e) => (!problems || e.bad) && (!words || `${e.text} ${whoOf(e.by)}`.toLowerCase().includes(words)))
  // 電腦那邊的和 container 這邊的分開讀進來，晚到的可能比較早發生
  const sorted = shown?.toSorted((a, b) => Date.parse(b.at) - Date.parse(a.at))
  return (
    <>
      <LogToolbar
        live={live}
        onLive={setLive}
        query={query}
        onQuery={setQuery}
        extra={
          <>
            <ExportNotes title={t('匯出事件')} path="/api/events/export" />
            {!scope && <ClearButton work={api.clearEvents} done={t('已清除事件')} onDone={() => events.restart()} ask={{ title: t('要清除事件嗎？'), text: t('全部的事件都會清掉，沒辦法復原。') }} />}
          </>
        }
      >
        {children}
        <Check checked={problems !== ''} label={t('只看有問題的')} onChange={(on) => setProblems(on ? '1' : '')} />
      </LogToolbar>
      {!mine || !sorted ? <Loading /> : mine.length === 0 ? <Empty>{t('還沒有事件。啟動伺服器或改網域之後，會在這裡留下紀錄。')}</Empty> : sorted.length === 0 ? <Empty>{t('沒有符合條件的事件。')}</Empty> : <EventTable rows={sorted} />}
    </>
  )
}
