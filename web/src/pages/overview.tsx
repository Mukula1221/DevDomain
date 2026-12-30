import { ExternalLink, Play, Square } from 'lucide-react'
import { useMemo } from 'react'
import { certTroubles } from '../lib/certs'
import { looseTitle } from '../lib/groups'
import { type Item, nameOf } from '../lib/items'
import { rich, t } from '../lib/lang'
import { whereText } from '../lib/projects'
import { shareKey, sharesOf } from '../lib/share'
import { describeAction } from '../lib/sites'
import type { Project, Site } from '../lib/types'
import { launches, type Line, needsCommand, type Trouble, zonesOf } from '../lib/zones'
import { useRemembered } from '../preferences'
import { Link } from '../router'
import { PauseButton, StartMissing, StopButton, switchKey, usePauseAll, usePower, useStart, useStopAll, useSwitch } from '../site/power'
import { Alarm, FailureNote, FreePort } from '../site/status'
import { useApp } from '../state'
import { Button, OpenButton, PauseIcon } from '../ui/controls'
import { Dot, Head } from '../ui/page'

function TroubleNote({ item, failure, conflict }: Trouble) {
  const project = item.project!
  if (failure) return <FailureNote item={item} project={project} failure={failure} brief />
  const { port, by } = conflict!
  return (
    <Alarm title={rich('{name}的{port}被{by}佔用，無法接管', { name: <Link to={item.path}>{nameOf(item)}</Link>, port, by })}>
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
  const log = project?.copies.flatMap((c) => c.servers).find((s) => s.line)?.line
  const folder = project?.folder ?? (site!.type === 'files' && !item.wrong ? describeAction(site!) : '')
  const where = project ? whereText(project) : item.wrong ? item.text : folder ? '' : describeAction(site!)
  return (
    <li>
      <Dot tone={tone} label={shown ? undefined : item.text} />
      <Link to={item.path} className="row-name">
        {name}
      </Link>
      <div className="row-text">
        {shared && <span className="chip">{t('分享中')}</span>}
        {tone !== 'moving' && !log && <Folder path={folder} />}
        {shown && (
          <span className="state" data-tone={tone}>
            {item.text}
          </span>
        )}
        {log ? <code title={log}>{log}</code> : !shown && where && <small title={where}>{where}</small>}
      </div>
      <div className="row-actions">
        <OpenButton className="btn-small" url={item.url} tone={tone === 'on' ? 'fill' : 'plain'} label={t('開啟{name}', name)}>
          <ExternalLink />
          {t('開啟')}
        </OpenButton>
        {project ? <ProjectActions line={line} project={project} /> : <PauseButton item={item} name={name} />}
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
    for (const { project, copy } of launches(awake.map((l) => l.item), state!.host.state?.projects ?? [])) await start(project, copy)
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
        <Folder path={project?.folder} />
        {tone === 'bad' ? (
          <span className="state" data-tone={tone}>
            {text}
          </span>
        ) : (
          (tone === 'paused' || project?.gone) && <small>{text}</small>
        )}
        {needsCommand(item) && <Link to={`${item.path}/settings?edit=command`}>{t('尚未填寫啟動指令')}</Link>}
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

/** 一個 container。開和關都在使用者自己的終端機。 */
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
      </div>
    </li>
  )
}

/** 打開 DevDomain 看到的第一頁。專案和沒有專案的網域分成兩區，沒有東西的那一區不顯示。勾過的會記住，每天要開的通常是同一組。 */
export function OverviewPage() {
  const { state, groups, loose, boxes, run, isBusy } = useApp()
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
  const zone = (title: string, lines: Line[]) =>
    lines.length > 0 && (
      <section>
        <h2>{title}</h2>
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
        {troubles.length + certs.length > 0 && (
          <section>
            <h2>{t('需要處理')}</h2>
            <div className="alarms">
              {troubles.map((t) => (
                <TroubleNote {...t} key={t.key} />
              ))}
              {certs.map(({ site, text }) => (
                <Alarm key={site.id} title={rich('{name}：{what}', { name: <Link to={`/site/${site.id}`}>{site.name || site.domains[0]}</Link>, what: text })}>
                  {null}
                </Alarm>
              ))}
            </div>
          </section>
        )}
        {zone(t('專案｜標題，好幾個'), projects)}
        {zone(looseTitle({ groups }), sites)}
        {boxes.length > 0 && (
          <section>
            <h2>container</h2>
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
