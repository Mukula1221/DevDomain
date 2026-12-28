import { ExternalLink, Pause, Play, Square } from 'lucide-react'
import { useMemo } from 'react'
import { type Group, rowsOf } from '../lib/groups'
import { launchPort, nameOf } from '../lib/items'
import { after, before, whereText } from '../lib/projects'
import { describeAction } from '../lib/sites'
import type { Project } from '../lib/types'
import { canStart, launches, needsCommand, type Trouble, zonesOf } from '../lib/zones'
import { useRemembered } from '../preferences'
import { Link } from '../router'
import { PauseButton, StartMissing, StopButton, switchKey, usePauseAll, usePower, useStart, useStopAll, useSwitch } from '../site/power'
import { Alarm, FailureNote, FreePort } from '../site/status'
import { useApp } from '../state'
import { Button, IconButton, OpenButton } from '../ui/controls'
import { Dot, Head } from '../ui/page'

function TroubleNote({ item, failure, conflict }: Trouble) {
  const { project, site } = item
  if (failure) return <FailureNote item={item} project={project!} failure={failure} brief />
  const name = <Link to={item.path}>{nameOf(item)}</Link>
  if (conflict)
    return (
      <Alarm title={<>{name}{` 的 ${conflict.port} 被${before(after(conflict.by))}佔住，還接不過來`}</>}>
        <span className="grow" />
        <FreePort project={project!} conflict={conflict} className="btn btn-plain btn-small" />
      </Alarm>
    )
  return (
    <Alarm title={<>{name} {item.text}</>}>
      {site && <small>{describeAction(site)}</small>}
      <span className="grow" />
      <Link className="btn btn-plain btn-small" to={item.path}>
        改設定
      </Link>
    </Alarm>
  )
}

function ProjectActions({ project }: { project: Project }) {
  const power = usePower(project)
  return (
    <>
      <StartMissing project={project} power={power} name={project.name} />
      {project.copies.length > 0 && <StopButton project={project} power={power} name={project.name} />}
    </>
  )
}

/** 在跑的一列。整列都點得到，點了到專案或網域裡面。 */
function RunningRow({ row: { item } }: { row: Group }) {
  const { project, site, tone } = item
  const name = nameOf(item)
  const shown = tone === 'moving' || tone === 'bad' // 在跑的看圓點就知道
  const line = project?.copies.flatMap((c) => c.servers).find((s) => s.line)?.line
  return (
    <li>
      <Dot tone={tone} label={shown ? undefined : item.text} />
      <Link to={item.path} className="row-name">
        {name}
      </Link>
      <div className="row-text">
        {shown && (
          <span className="state" data-tone={tone}>
            {item.text}
          </span>
        )}
        {line ? <code title={line}>{line}</code> : !shown && <small>{project ? whereText(project) : describeAction(site!)}</small>}
      </div>
      <div className="row-actions">
        <OpenButton className="btn-small" url={item.url} tone={tone === 'on' ? 'fill' : 'plain'} label={`打開${after(name)}`}>
          <ExternalLink />
          打開
        </OpenButton>
        {project ? <ProjectActions project={project} /> : <PauseButton item={item} name={name} />}
      </div>
    </li>
  )
}

/** 讓這幾個都跑起來：暫停中的先恢復網域，再啟動還沒開的 server。 */
function useLaunch() {
  const { state } = useApp()
  const start = useStart()
  const flip = useSwitch()
  return async (rows: Group[]) => {
    const awake: Group[] = []
    for (const row of rows) if (row.item.tone !== 'paused' || (await flip(row.item, true, row.domains.flatMap((d) => d.site ?? [])))) awake.push(row)
    // 一個一個送，前一個順便開起來的，後面才不會重複
    for (const { project, copy } of launches(awake.map((r) => r.item), state!.host.state?.projects ?? [])) await start(project, copy)
  }
}

interface IdleRowProps {
  row: Group
  /** 按播放鍵會跑起來。 */
  able: boolean
  picked: boolean
  onPick: (on: boolean) => void
}

function IdleRow({ row, able, picked, onPick }: IdleRowProps) {
  const { state, isBusy } = useApp()
  const launch = useLaunch()
  const { item } = row
  const { project, site } = item
  const name = nameOf(item)
  const paused = item.tone === 'paused'
  const busy = isBusy(switchKey(item)) || isBusy(`project:${project?.id}`)
  // 還不能從這裡啟動的，要先填好
  const setup = needsCommand(item) ? ([`${item.path}/settings?edit=command`, '填啟動指令'] as const) : site && !paused && launchPort(site, state!.host) > 0 ? ([`${item.path}?edit=folder`, '設定啟動方式'] as const) : null
  return (
    <li>
      {able ? (
        <label className="tick">
          <input type="checkbox" checked={picked} aria-label={`勾選${after(name)}`} onChange={(e) => onPick(e.target.checked)} />
        </label>
      ) : (
        <Dot tone={item.tone} label={setup ? item.text : undefined} />
      )}
      <Link to={item.path} className="row-name">
        {name}
      </Link>
      <div className="row-text">{(paused || (!able && !setup)) && <small>{item.text}</small>}</div>
      <div className="row-actions">
        {setup && (
          <Link className="btn btn-quiet btn-small" to={setup[0]}>
            {setup[1]}
          </Link>
        )}
        {able && (
          <IconButton label={`啟動${after(name)}`} disabled={busy} onClick={() => launch([row])}>
            {busy ? <span className="spin" aria-hidden="true" /> : <Play />}
          </IconButton>
        )}
      </div>
    </li>
  )
}

/** 沒開的。勾過的會記住，每天要開的通常是同一組。 */
function Idle({ rows, all }: { rows: Group[]; all: Group[] }) {
  const { state, run, isBusy } = useApp()
  const launch = useLaunch()
  const [saved, save] = useRemembered('start', '')
  const picked = saved.split(',')
  const allPaused = state!.config?.paused ?? false
  const keyOf = ({ item }: Group) => item.project?.id ?? item.key
  const able = rows.filter((r) => canStart(r.item, allPaused))
  const chosen = able.filter((r) => picked.includes(keyOf(r)))
  const busy = isBusy('start-picked')
  // 已經不在清單上的順便拿掉，記的東西才不會越來越多
  const pick = (key: string, on: boolean) => save(all.map(keyOf).filter((k) => (k === key ? on : picked.includes(k))).join())
  return (
    <section>
      <header className="zone-head">
        <h2>沒開的</h2>
        {able.length > 0 && (
          <Button className="btn-small" tone={chosen.length > 0 ? 'fill' : 'plain'} busy={busy} disabled={chosen.length === 0} onClick={() => run('start-picked', () => launch(chosen))}>
            {!busy && <Play />}
            啟動勾選的{chosen.length > 0 && ` ${chosen.length} 個`}
          </Button>
        )}
      </header>
      <ul className="rows">
        {rows.map((row) => (
          <IdleRow key={row.item.key} row={row} able={able.includes(row)} picked={picked.includes(keyOf(row))} onPick={(on) => pick(keyOf(row), on)} />
        ))}
      </ul>
    </section>
  )
}

/** 打開 DevDomain 看到的第一頁。一個專案一列，沒有專案的網域也是一列，照現在的狀態分成三區。沒有東西的那一區不顯示。 */
export function OverviewPage() {
  const { groups, loose } = useApp()
  const stopAll = useStopAll()
  const pauseAll = usePauseAll()
  const rows = useMemo(() => rowsOf({ groups, loose }), [groups, loose])
  const { troubles, running, idle } = useMemo(() => zonesOf(rows), [rows])
  return (
    <>
      <title>總覽 - DevDomain</title>
      <Head title="總覽">
        <Button busy={pauseAll.busy} disabled={pauseAll.disabled} onClick={pauseAll.flip}>
          {!pauseAll.busy && (pauseAll.paused ? <Play /> : <Pause />)}
          {pauseAll.label}
        </Button>
        <Button busy={stopAll.busy} disabled={stopAll.none} onClick={stopAll.stop}>
          {!stopAll.busy && <Square />}
          {stopAll.label}
        </Button>
      </Head>
      <div className="body">
        {troubles.length > 0 && (
          <section>
            <h2>要處理的</h2>
            <div className="alarms">
              {troubles.map((t) => (
                <TroubleNote {...t} key={t.key} />
              ))}
            </div>
          </section>
        )}
        {running.length > 0 && (
          <section>
            <h2>在跑的</h2>
            <ul className="rows">
              {running.map((row) => (
                <RunningRow key={row.item.key} row={row} />
              ))}
            </ul>
          </section>
        )}
        {idle.length > 0 && <Idle rows={idle} all={rows} />}
      </div>
    </>
  )
}
