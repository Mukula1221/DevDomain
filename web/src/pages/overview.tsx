import { ExternalLink, Pause, Play, Square } from 'lucide-react'
import { useMemo } from 'react'
import { useTrips } from '../hooks'
import { type Item, itemOfHost, launchPort, shortName } from '../lib/items'
import { tabPath } from '../lib/places'
import { after, before, currentCopy, mainServer, portsText, runningServer } from '../lib/projects'
import { describeAction } from '../lib/sites'
import type { Project } from '../lib/types'
import { canStart, launches, needsCommand, type Trouble, zonesOf } from '../lib/zones'
import { useRemembered } from '../preferences'
import { Link } from '../router'
import { ItemMenu } from '../site/item-menu'
import { PauseButton, Power, StopCopy, switchKey, usePauseAll, useStart, useStopAll, useSwitch } from '../site/power'
import { Alarm, FailureNote, FreePort } from '../site/status'
import { useApp } from '../state'
import { Button, IconButton, OpenButton } from '../ui/controls'
import { Dot, Head } from '../ui/page'

function TroubleNote({ item, failure, conflict }: Trouble) {
  const { project, site } = item
  if (failure) return <FailureNote item={item} project={project!} failure={failure} brief />
  const name = <Link to={item.path}>{shortName(item.domain)}</Link>
  if (conflict)
    return (
      <Alarm title={<>{name}{` 的 ${conflict.port} 被${before(after(conflict.by))}佔住，還接不過來`}</>}>
        <span className="grow" />
        <FreePort project={project!} conflict={conflict} className="btn btn-plain btn-small" />
      </Alarm>
    )
  return (
    <Alarm title={<>{name} {item.text}</>}>
      <small>{describeAction(site!)}</small>
      <span className="grow" />
      <Link className="btn btn-plain btn-small" to={`${item.path}/settings`}>
        改設定
      </Link>
    </Alarm>
  )
}

/** 在跑的一列：網域接到哪裡、用的是哪個分支。啟動途中改寫 log 的最新一行。 */
function RunningRow({ item, trips }: { item: Item; trips: number }) {
  const { project, site } = item
  const name = shortName(item.domain)
  const servers = project?.servers.flatMap((s) => runningServer(project, s.path) ?? []) ?? []
  const copy = project && (currentCopy(project) ?? project.copies.find((c) => c.key === 'main'))
  const line = servers.find((s) => s.line)?.line
  const ports = project ? portsText(project, { servers }) : ''
  const more = copy ? copy.branch || copy.title : site?.name
  return (
    <li className="run" data-tone={item.tone}>
      <Link to={item.path} className="run-name">
        {name}
      </Link>
      <span className="end" />
      <span className="wire" aria-hidden="true">
        {trips > 0 && <i key={trips} />}
      </span>
      <span className="end" />
      <div className="run-to">
        <b>{project ? (/^\d/.test(ports) ? `localhost:${ports}` : ports || item.text) : describeAction(site!)}</b>
        {line ? <code title={line}>{line}</code> : more && <small title={more}>{more}</small>}
      </div>
      <div className="run-actions">
        {project && <Power project={project} className="btn-small" name={name} startOnly />}
        <OpenButton className="btn-small" url={item.url} tone={item.tone === 'on' ? 'fill' : 'plain'} label={`打開${after(name)}`}>
          <ExternalLink />
          打開
        </OpenButton>
        {copy ? <StopCopy project={project} copy={copy} name={name} /> : <PauseButton item={item} name={name} />}
        <Link className="btn btn-plain btn-small" to={tabPath(item, 'settings')} aria-label={`設定${after(name)}`}>
          設定
        </Link>
        <ItemMenu item={item} name={name} />
      </div>
    </li>
  )
}

/** 讓這幾個都跑起來：暫停中的先恢復網域，再啟動還沒開的 server。 */
function useLaunch() {
  const { state } = useApp()
  const start = useStart()
  const flip = useSwitch()
  return async (items: Item[]) => {
    const awake: Item[] = []
    for (const item of items) if (item.tone !== 'paused' || (await flip(item, true))) awake.push(item)
    // 一個一個送，前一個順便開起來的，後面才不會重複
    for (const { project, copy, servers } of launches(awake, state!.host.state?.projects ?? [])) await start(project, copy, { servers })
  }
}

/** 還沒開的專案旁邊寫平常的 port，用分支時寫是哪個分支。 */
const usualOf = (project: Project) => (project.now === 'main' ? `${mainServer(project)?.port || ''}` : (project.folders.find((f) => f.key === project.now)?.title ?? project.now))

interface IdleRowProps {
  item: Item
  /** 按播放鍵會跑起來。 */
  able: boolean
  picked: boolean
  onPick: (on: boolean) => void
}

function IdleRow({ item, able, picked, onPick }: IdleRowProps) {
  const { state, isBusy } = useApp()
  const launch = useLaunch()
  const { project, site } = item
  const name = shortName(item.domain)
  const paused = item.tone === 'paused'
  const busy = isBusy(switchKey(item)) || isBusy(`project:${project?.id}`)
  const port = site && !project && !paused ? launchPort(site, state!.host) : 0
  // 還不能從這裡啟動的，要先到「設定」填好
  const setup = port > 0 ? ([tabPath(item, 'settings'), '設定啟動方式'] as const) : needsCommand(item) ? ([`/project/${project!.id}/settings?edit=command`, '填啟動指令'] as const) : null
  return (
    <li>
      {able ? (
        <label className="tick">
          <input type="checkbox" checked={picked} aria-label={`勾選${after(name)}`} onChange={(e) => onPick(e.target.checked)} />
        </label>
      ) : (
        <Dot tone={item.tone} />
      )}
      <Link to={item.path} className="idle-name">
        {name}
      </Link>
      <small>{able && !paused ? usualOf(project!) : port || item.text}</small>
      {setup && (
        <Link className="btn btn-quiet btn-small" to={setup[0]}>
          {setup[1]}
        </Link>
      )}
      <div className="idle-actions">
        {able && (
          <IconButton label={`啟動${after(name)}`} disabled={busy} onClick={() => launch([item])}>
            {busy ? <span className="spin" aria-hidden="true" /> : <Play />}
          </IconButton>
        )}
        <ItemMenu item={item} name={name} settings />
      </div>
    </li>
  )
}

/** 沒開的。勾過的會記住，每天要開的通常是同一組。 */
function Idle({ items }: { items: Item[] }) {
  const { state, own, auto, run, isBusy } = useApp()
  const launch = useLaunch()
  const [saved, save] = useRemembered('start', '')
  const picked = saved.split(',')
  const allPaused = state!.config?.paused ?? false
  const able = items.filter((i) => canStart(i, allPaused))
  const chosen = able.filter((i) => picked.includes(i.key))
  const busy = isBusy('start-picked')
  // 已經不在清單上的順便拿掉，記的東西才不會越來越多
  const pick = (key: string, on: boolean) => save([...own, ...auto].map((i) => i.key).filter((k) => (k === key ? on : picked.includes(k))).join())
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
      <ul className="idle">
        {items.map((item) => (
          <IdleRow key={item.key} item={item} able={able.includes(item)} picked={picked.includes(item.key)} onPick={(on) => pick(item.key, on)} />
        ))}
      </ul>
    </section>
  )
}

/** 打開 DevDomain 看到的第一頁，把全部網域照現在的狀態分成三區。沒有東西的那一區不顯示。 */
export function OverviewPage() {
  const { own, auto } = useApp()
  const stopAll = useStopAll()
  const pauseAll = usePauseAll()
  const items = useMemo(() => [...own, ...auto], [own, auto])
  const { troubles, running, idle } = useMemo(() => zonesOf(items), [items])
  const trips = useTrips((r) => itemOfHost(items, r.host)?.key)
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
            <ul className="runs">
              {running.map((item) => (
                <RunningRow key={item.key} item={item} trips={trips[item.key] ?? 0} />
              ))}
            </ul>
          </section>
        )}
        {idle.length > 0 && <Idle items={idle} />}
      </div>
    </>
  )
}
