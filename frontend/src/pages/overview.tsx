import { ExternalLink, Play, Square, TriangleAlert } from 'lucide-react'
import { type ReactNode, useMemo } from 'react'
import { useFoundRow } from '../hooks'
import { certTroubles } from '../lib/certs'
import { looseTitle } from '../lib/groups'
import { type Item, nameOf, noteOf } from '../lib/items'
import { rich, t } from '../lib/lang'
import { whereText } from '../lib/projects'
import { waitText } from '../lib/project-groups'
import { shareKey, sharesOf } from '../lib/share'
import { describeAction } from '../lib/sites'
import type { Project, Site } from '../lib/types'
import { launches, type Line, needsCommand, type Trouble, zonesOf } from '../lib/zones'
import { useRemembered } from '../preferences'
import { Link } from '../router'
import { CrateActions, useStopped } from '../site/crates'
import { AddGroup, GroupZone } from '../site/groups'
import { PauseButton, StartMissing, StopButton, switchKey, usePauseAll, usePower, useStart, useStopAll, useSwitch } from '../site/power'
import { Alarm, FailureNote, FreePort } from '../site/status'
import { StackNote } from '../site/stack-note'
import { useApp } from '../state'
import { Button, OpenButton, PauseIcon } from '../ui/controls'
import { About, Dot, Head } from '../ui/page'

function TroubleNote({ item, failure, conflict }: Trouble) {
  const project = item.project!
  if (failure) return <FailureNote item={item} project={project} failure={failure} brief />
  const { port, by } = conflict!
  return (
    <Alarm title={rich('{name}的{port}被{by}佔用，無法接管', { name: <Link className="name-link" to={item.path}>{nameOf(item)}</Link>, port, by })}>
      <span className="grow" />
      <FreePort project={project} conflict={conflict!} className="btn btn-plain btn-small" />
    </Alarm>
  )
}

const sitesOf = (line: Line): Site[] => line.domains.flatMap((d) => d.site ?? [])

/** 電腦上的位置。放不下時會縮短，滑過去看得到完整的。 */
const Folder = ({ path }: { path?: string }) => (path ? <code title={path}>{path}</code> : null)

/** 專案的「停止」。都改用別台主機時沒有伺服器可以停，換成暫停網域。 */
function ProjectActions({ line, project }: { line: Line; project: Project }) {
  const power = usePower(project)
  return (
    <>
      <StartMissing project={project} power={power} name={project.name} />
      {project.copies.length > 0 ? <StopButton project={project} power={power} name={project.name} /> : <PauseButton item={line.item} name={project.name} sites={sitesOf(line)} />}
    </>
  )
}

/** 已經開著的一列。整列都點得到，點了到專案或網域裡面。 */
function UpRow({ line }: { line: Line }) {
  const { state } = useApp()
  const { item } = line
  const shared = sharesOf(state, [item, ...line.domains].map(shareKey)).length > 0
  const { project, site, tone } = item
  const name = nameOf(item)
  const shown = tone === 'moving' || tone === 'bad' // 在跑的看圓點就知道
  const servers = project?.copies.flatMap((c) => c.servers) ?? []
  const waits = servers.find((s) => s.for)
  const log = waits ? '' : servers.find((s) => s.line)?.line
  const folder = project?.folder ?? (site!.type === 'files' && !item.wrong ? describeAction(site!) : '')
  const { crate, look } = useStopped(item)
  const where = project ? whereText(project) : crate ? t('container {name}未執行', crate.name) : item.wrong ? item.text : folder ? '' : describeAction(site!)
  return (
    <li>
      <Dot tone={tone} label={shown ? undefined : item.text} />
      <Link to={item.path} className="row-name">
        {name}
      </Link>
      <div className="row-text">
        {shared && <span className="chip">{t('分享中')}</span>}
        <About text={noteOf(item)} line />
        {tone !== 'moving' && !log && !waits && <Folder path={folder} />}
        {shown && (
          <span className="state" data-tone={tone}>
            {item.text}
          </span>
        )}
        {waits && <span className="waits" data-stuck={waits.stuck || undefined}>{waitText(waits)}</span>}
        {log ? <code title={log}>{log}</code> : !shown && where && <small title={where}>{where}</small>}
      </div>
      <div className="row-actions">
        <OpenButton className="btn-small" url={item.url} tone={tone === 'on' ? 'fill' : 'plain'} label={t('開啟{name}', name)}>
          <ExternalLink />
          {t('開啟')}
        </OpenButton>
        {project ? <ProjectActions line={line} project={project} /> : <PauseButton item={item} name={name} />}
        {crate && <CrateActions small need={crate} state={crate.state} onDone={look} />}
      </div>
    </li>
  )
}

/** 讓這幾個都跑起來：暫停中的先恢復網域，再啟動還沒開的 server。 */
function useLaunch() {
  const { state } = useApp()
  const start = useStart()
  const flip = useSwitch()
  return async (lines: Line[]) => {
    const awake: Line[] = []
    for (const line of lines) if (line.item.tone !== 'paused' || (await flip(line.item, true, sitesOf(line)))) awake.push(line)
    // 一個一個送，前一個順便開起來的，後面才不會重複
    for (const { project, copy } of launches(awake.map((l) => l.item), state!.host.state?.groups ?? [])) await start(project, copy)
  }
}

interface DownRowProps {
  line: Line
  picked: boolean
  /** 全部暫停中。只恢復一個沒有用，要先恢復全部。 */
  locked: boolean
  onPick: (on: boolean) => void
}

/** 還沒開的一列：沒在跑的專案，或暫停中的網域。按鈕一定在，開不起來的按了會說明原因。 */
function DownRow({ line, picked, locked, onPick }: DownRowProps) {
  const { isBusy } = useApp()
  const launch = useLaunch()
  const { item } = line
  const { project, tone, text } = item
  const name = nameOf(item)
  const busy = isBusy(switchKey(item)) || isBusy(`project:${project?.id}`)
  const act = project ? t('啟動') : t('恢復')
  return (
    <li>
      <label className="tick">
        <input type="checkbox" checked={picked} disabled={locked} aria-label={t('勾選{name}', name)} onChange={(e) => onPick(e.target.checked)} />
      </label>
      <Link to={item.path} className="row-name">
        {name}
      </Link>
      <div className="row-text">
        <About text={noteOf(item)} line />
        <Folder path={project?.folder} />
        {tone === 'bad' ? (
          <span className="state" data-tone={tone}>
            {text}
          </span>
        ) : (
          (tone === 'paused' || project?.gone) && <small>{text}</small>
        )}
        {needsCommand(item) && (
          <>
            <span className="lacks">
              <TriangleAlert aria-hidden="true" />
              {t('尚未填寫啟動指令')}
            </span>
            <Link className="btn btn-plain btn-small" to={`${item.path}/settings?edit=command`} aria-label={t('填寫{name}的啟動指令', name)}>
              {t('填寫')}
            </Link>
          </>
        )}
      </div>
      <div className="row-actions">
        <Button className="btn-small" aria-label={project ? t('啟動{name}', name) : t('恢復{name}', name)} busy={busy} disabled={locked} onClick={() => launch([line])}>
          {!busy && <Play />}
          {act}
        </Button>
      </div>
    </li>
  )
}

/** 一個 container。 */
function BoxRow({ item }: { item: Item }) {
  const { state } = useApp()
  const { tone, text, url, path, container } = item
  const name = nameOf(item)
  return (
    <li>
      <Dot tone={tone} label={tone === 'on' ? text : undefined} />
      <Link to={path} className="row-name">
        {name}
      </Link>
      <div className="row-text">
        {sharesOf(state, [shareKey(item)]).length > 0 && <span className="chip">{t('分享中')}</span>}
        {tone === 'on' ? <code title={container!.image}>{container!.image}</code> : <small title={text}>{text}</small>}
      </div>
      <div className="row-actions">
        {container!.domain && !item.wrong && tone !== 'paused' && (
          <OpenButton className="btn-small" url={url} tone={tone === 'on' ? 'fill' : 'plain'} label={t('開啟{name}', name)}>
            <ExternalLink />
            {t('開啟')}
          </OpenButton>
        )}
        <CrateActions small need={{ engine: container!.engine, name: container!.name, file: '', project: '', service: '' }} state={container!.running ? 'running' : 'stopped'} />
      </div>
    </li>
  )
}

/** 打開 DevDomain 看到的第一頁。專案和沒有專案的網域分成兩區，沒有東西的那一區不顯示。勾過的會記住，每天要開的通常是同一組。 */
export function OverviewPage() {
  const { state, groups, loose, boxes, run, isBusy } = useApp()
  useFoundRow()
  const launch = useLaunch()
  const stopAll = useStopAll()
  const pauseAll = usePauseAll()
  const [saved, save] = useRemembered('start', '')
  const { troubles, projects, sites } = useMemo(() => zonesOf({ groups, loose }), [groups, loose])
  const picked = saved.split(',')
  const locked = state!.config?.paused ?? false
  const all = [...projects, ...sites]
  const keyOf = ({ item }: Line) => item.project?.id ?? item.key
  const down = all.filter((l) => !l.up)
  const chosen = down.filter((l) => picked.includes(keyOf(l)))
  const busy = isBusy('start-picked')
  const certs = certTroubles(state!, Date.now())
  // 已經不在清單上的順便拿掉，記的東西才不會越來越多
  const pick = (key: string, on: boolean) => save(all.map(keyOf).filter((k) => (k === key ? on : picked.includes(k))).join())
  const bundles = state!.host.state?.groups ?? []
  const stuck = (state!.host.state?.stacks ?? []).filter((s) => s.wrong)
  // 勾選的也可能是網域，群組只能放專案
  const members = projects.filter((l) => picked.includes(keyOf(l))).map(keyOf)
  const zone = (title: string, lines: Line[], more?: ReactNode) =>
    lines.length > 0 && (
      <section>
        <header className="zone-head">
          <h2>{title}</h2>
          {more}
        </header>
        <ul className="rows">
          {lines.map((line) =>
            line.up ? (
              <UpRow key={line.item.key} line={line} />
            ) : (
              <DownRow key={line.item.key} line={line} picked={picked.includes(keyOf(line))} locked={locked} onPick={(on) => pick(keyOf(line), on)} />
            ),
          )}
        </ul>
      </section>
    )
  return (
    <>
      <title>{t('總覽 - DevDomain')}</title>
      <Head title={t('總覽')}>
        {down.length > 0 && (
          <Button tone={chosen.length > 0 && !locked ? 'fill' : 'plain'} busy={busy} disabled={chosen.length === 0 || locked} onClick={() => run('start-picked', () => launch(chosen))}>
            {!busy && <Play />}
            {chosen.length > 0 ? t('啟動已勾選的{n}個', chosen.length) : t('啟動已勾選的')}
          </Button>
        )}
        <Button busy={pauseAll.busy} disabled={pauseAll.disabled} onClick={pauseAll.flip}>
          {!pauseAll.busy && (pauseAll.paused ? <Play /> : <PauseIcon />)}
          {pauseAll.label}
        </Button>
        <Button busy={stopAll.busy} disabled={stopAll.none} onClick={stopAll.ask}>
          {!stopAll.busy && <Square />}
          {stopAll.label}
        </Button>
        {stopAll.dialog}
      </Head>
      <div className="body">
        {troubles.length + certs.length + stuck.length > 0 && (
          <section>
            <h2>{t('需要處理')}</h2>
            <div className="alarms">
              {troubles.map((t) => (
                <TroubleNote {...t} key={t.key} />
              ))}
              {stuck.map((s) => (
                <StackNote key={s.id} stack={s} />
              ))}
              {certs.map(({ site, text }) => (
                <Alarm key={site.id} title={rich('{name}：{what}', { name: <Link className="name-link" to={`/site/${site.id}`}>{site.domains[0]}</Link>, what: text })}>
                  {null}
                </Alarm>
              ))}
            </div>
          </section>
        )}
        <GroupZone groups={bundles} picked={members} />
        {zone(t('專案｜標題，好幾個'), projects, bundles.length === 0 && <AddGroup projects={members} />)}
        {zone(looseTitle({ groups }), sites)}
        {boxes.length > 0 && (
          <section>
            <header className="zone-head">
              <h2>{t('container｜標題，好幾個')}</h2>
              <Link to="/containers" className="btn btn-quiet btn-small">
                {t('檢視全部')}
              </Link>
            </header>
            <ul className="rows">
              {boxes.map((item) => (
                <BoxRow key={item.key} item={item} />
              ))}
            </ul>
          </section>
        )}
      </div>
    </>
  )
}
