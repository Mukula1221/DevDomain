import { ChevronDown, ExternalLink, Play, Square } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useRest } from '../hooks'
import { api } from '../lib/api'
import { type Item, powerOf } from '../lib/items'
import { list, t } from '../lib/lang'
import { currentCopy, isIdle, missing, serverTitle, startable, stoppable } from '../lib/projects'
import type { Project, ProjectCopy, ProjectServer, Site } from '../lib/types'
import { linkOf, useApp } from '../state'
import { Button, IconButton, OpenButton, PauseIcon } from '../ui/controls'
import { Confirm, Menu } from '../ui/overlay'

interface StartOptions {
  /** 只啟動這幾個，沒寫就是還沒開的全部。 */
  servers?: string[]
  /** 開好之後，專案的網址改接到這一份。 */
  use?: boolean
  /** 先安裝套件，只有這一次。 */
  install?: boolean
}

/** 啟動專案的某一份，開好之後通知。 */
export function useStart() {
  const { run, notify, watch } = useApp()
  return (project: string, copy: string, options: StartOptions = {}) =>
    run(`project:${project}`, async () => {
      const { started, skipped } = await api.host.start({ project, copy, ...options })
      for (const why of skipped) notify(why.message, 'bad', linkOf(why))
      watch({ project, copy, servers: started })
    })
}

export type Power = ReturnType<typeof usePower>

/** 啟動、停止一個專案。「啟動」和「停止」出現在同一個位置時要用同一個，連點兩下才不會啟動後馬上停掉。 */
export function usePower(project: Project) {
  const { run, isBusy } = useApp()
  const launch = useStart()
  const [resting, rest] = useRest()
  const [acting, setActing] = useState(false)
  const key = `project:${project.id}`
  const act = async (work: () => Promise<boolean>) => {
    setActing(true)
    const ok = await work()
    setActing(false)
    rest()
    return ok
  }
  return {
    /** 從這裡按的還在處理。同一頁有好幾個分支時，只有按下去的那一個會轉。 */
    busy: acting && isBusy(key),
    blocked: isBusy(key) || resting,
    /** 別的分支還在用專案的網址時不搶，要用「改用這個分支」換。 */
    start: (copy = project.now, servers?: string[], install?: boolean) => act(() => launch(project.id, copy, { servers, use: copy !== project.now && isIdle(project), install })),
    /** ours 是只停從 DevDomain 啟動的。 */
    stop: (copies: ProjectCopy[], { servers, ours, done }: { servers?: string[]; ours?: boolean; done?: string } = {}) =>
      act(() => run(key, () => Promise.all(copies.map((c) => api.host.stop({ project: project.id, copy: c.key, servers, ours }))), { done })),
    /** 等待中的不等前面的。 */
    proceed: (copy: string, servers: string[]) => act(() => run(key, () => api.host.proceed({ project: project.id, copy, servers }))),
    restart: () => act(() => run(key, () => api.host.restart({ project: project.id, copy: project.now }))),
    use: (copy: string, title: string) => act(() => run(key, () => api.host.use(project.id, copy), { done: t('已切換到{title}，請重新整理已開啟的頁面', title) })),
  }
}

/** 列出會停掉或重新啟動的伺服器。 */
export const Going = ({ servers: all }: { servers: ReturnType<typeof stoppable> }) => (
  <ul className="going">
    {all.map(({ key, name, copy, servers }) => (
      <li key={key}>
        <b>{name}</b>
        {copy && <span>{copy}</span>}
        {servers.length > 0 && <small>{list(servers)}</small>}
      </li>
    ))}
  </ul>
)

/** 停掉全部之前，先列出會停的。 */
export function StopAllDialog({ onClose }: { onClose: () => void }) {
  const { state, run } = useApp()
  const projects = state?.host.state?.projects ?? []
  const others = projects.some((p) => p.copies.some((c) => c.servers.some((s) => !s.ours)))
  return (
    <Confirm title={t('要停止全部伺服器嗎？')} confirm={t('停止')} busyKey="stop-all" onClose={onClose} onConfirm={() => run('stop-all', () => api.host.stop({ all: true }), { done: t('已停止由 DevDomain 啟動的伺服器') })}>
      <Going servers={stoppable(projects)} />
      {others && <p className="fine">{t('不包含由其他程式啟動的伺服器，例如 Visual Studio。')}</p>}
    </Confirm>
  )
}

/** 停掉每一個從 DevDomain 啟動的 server。none 是現在沒有可以停的。 */
export function useStopAll() {
  const { state, isBusy } = useApp()
  const [asking, setAsking] = useState(false)
  const none = stoppable(state?.host.state?.projects ?? []).length === 0
  useEffect(() => {
    if (none) setAsking(false) // 視窗開著時自己停掉了，沒有東西可以問
  }, [none])
  return { label: t('停止全部伺服器'), none, busy: isBusy('stop-all'), ask: () => setAsking(true), dialog: asking && <StopAllDialog onClose={() => setAsking(false)} /> }
}

/** 暫停或恢復全部網域。server 照跑，只是網域打不開。 */
export function usePauseAll() {
  const { state, offline, run, isBusy } = useApp()
  const paused = state?.config?.paused ?? false
  return {
    paused,
    label: paused ? t('恢復全部網域') : t('暫停全部網域'),
    busy: isBusy('service'),
    disabled: offline || !state?.config || state.service.state !== 'running',
    flip: () => void run('service', () => api.service(paused ? 'start' : 'pause'), { done: paused ? t('已恢復全部網域') : t('已暫停全部網域') }),
  }
}

interface StopProps {
  project: Project
  power: Power
  /** 要停的是誰，唸給看不到畫面的人聽，也寫在確認的視窗。 */
  name: string
  /** 沒寫就是整個專案，每個分支都停。 */
  copy?: ProjectCopy
  /** 只停這一個伺服器。 */
  server?: ProjectServer
  /** 只有圖示，放在窄的地方。 */
  icon?: boolean
  className?: string
}

/** 停掉一個伺服器、一個分支，或整個專案。不是從這裡開的要先問，從 Visual Studio 開的話，偵錯也會結束。 */
export function StopButton({ project, power, name, copy, server, icon, className = '' }: StopProps) {
  const [asking, setAsking] = useState(false)
  const copies = copy ? [copy] : project.copies
  const running = copies.flatMap((c) => c.servers).filter((s) => !server || s.path === server.path)
  const others = running.filter((s) => !s.ours).length
  const servers = server && [server.path]
  const props = {
    disabled: power.blocked || running.every((s) => s.state === 'stopping'),
    onClick: () => (others > 0 ? setAsking(true) : power.stop(copies, { servers, ours: true })),
  }
  const label = t('停止{name}', name)
  const sign = power.busy ? <span className="spin" aria-hidden="true" /> : <Square />
  return (
    <>
      {icon ? (
        <IconButton label={label} className={className} {...props}>
          {sign}
        </IconButton>
      ) : (
        <Button className="btn-small" aria-label={label} {...props}>
          {sign}
          {t('停止')}
        </Button>
      )}
      {asking && (
        <Confirm title={t('要停止{name}的伺服器嗎？', name)} confirm={t('停止')} busyKey={`project:${project.id}`} onClose={() => setAsking(false)} onConfirm={() => power.stop(copies, { servers, done: t('已停止{name}', name) })}>
          <p>{others < running.length ? t('包含非 DevDomain 啟動的伺服器。由 Visual Studio 啟動時，偵錯也會結束。') : t('這不是由 DevDomain 啟動的伺服器。由 Visual Studio 啟動時，偵錯也會結束。')}</p>
        </Confirm>
      )}
    </>
  )
}

/** 左邊清單上的小按鈕：還有沒開的就啟動，都開了就停掉整個專案。 */
export function QuickPower({ item, className = '' }: { item: Item; className?: string }) {
  const project = item.project!
  const power = usePower(project)
  const what = item.tone === 'paused' ? null : powerOf(project)
  if (!what) return null
  if (what === 'stop') return <StopButton project={project} power={power} name={project.name} icon className={className} />
  return (
    <IconButton className={className} label={t('啟動{name}', project.name)} disabled={power.blocked} onClick={() => power.start()}>
      {power.busy ? <span className="spin" aria-hidden="true" /> : <Play />}
    </IconButton>
  )
}

/** 啟動專案還沒開的。已經有在跑的話，寫清楚會開哪一個。 */
export function StartMissing({ project, power, name }: { project: Project; power: Power; /** 同一頁有好幾個時，唸給看不到畫面的人聽的。 */ name?: string }) {
  const need = missing(project)
  const some = (currentCopy(project)?.servers.length ?? 0) > 0
  const what = some ? list(need.map((s) => serverTitle(project, s))) : ''
  if (need.length === 0) return null
  return (
    <Button className="btn-small" tone={some ? 'plain' : 'fill'} aria-label={name && (what ? t('啟動{name}的{servers}', name, what) : t('啟動{name}', name))} busy={power.busy} disabled={power.blocked} onClick={() => power.start()}>
      {!power.busy && <Play />}
      {what ? t('啟動{servers}', what) : t('啟動')}
    </Button>
  )
}

interface StartCopyProps {
  project: Project
  copy: string
  /** 分支的名稱。 */
  name: string
  power: Power
  /** 專案都沒有在跑時，這是最該按的。 */
  fill?: boolean
  /** 下面已經一個一個列出來，不用再放選單。 */
  open?: boolean
}

/** 某個分支的「啟動」。有好幾個伺服器時，旁邊可以選只開其中一個。不知道怎麼啟動的，按了會說明原因。 */
export function StartCopy({ project, copy, name, power, fill, open }: StartCopyProps) {
  const alone = project.servers.length === 1 // 只剩一個時一定可以啟動，就算設成不要跟專案一起啟動
  const left = startable(project, copy).filter((s) => alone || open !== true || s.together)
  const together = left.filter((s) => s.together)
  if (left.length === 0 || (alone && project.servers[0]!.away)) return null // 改用別台主機的，要先改回來
  return (
    <span className="split">
      {(alone || together.length > 0) && (
        <Button className="btn-small" tone={fill ? 'fill' : 'plain'} aria-label={t('啟動{name}', name)} busy={power.busy} disabled={power.blocked} onClick={() => power.start(copy, together.length > 0 ? undefined : left.map((s) => s.path))}>
          {!power.busy && <Play />}
          {t('啟動')}
        </Button>
      )}
      {!alone && !open && (
        <Menu label={t('其他啟動方式')} className="btn btn-plain btn-small btn-more" items={[left.map((s) => ({ label: t('只啟動{title}', s.title), icon: <Play />, run: () => void power.start(copy, [s.path]) }))]} disabled={power.blocked}>
          <ChevronDown />
        </Menu>
      )}
    </span>
  )
}

/** 某個伺服器改用別台主機，或改回這台電腦。 */
export function useAway(project: Project | undefined) {
  const { run } = useApp()
  return (server: ProjectServer) =>
    void run(`project:${project!.id}`, () => api.host.save({ ...project!, servers: project!.servers.map((s) => (s.path === server.path ? { ...s, away: !s.away } : s)) }))
}

/** 正在暫停或恢復這個網域時，用這個名稱認。 */
export const switchKey = ({ site, project }: Item) => (site ? `site:${site.id}` : `project:${project!.id}`)

/** 暫停或恢復網域。sites 是專案底下的全部網域。 */
export function useSwitch() {
  const { run } = useApp()
  return (item: Item, on: boolean, sites?: Site[]) => {
    const { site, project, domain } = item
    const flip = async () => {
      for (const s of sites ?? (site ? [site] : [])) if (s.paused === on) await api.siteAction(s.id, on ? 'start' : 'pause')
      if (project && project.off === on && (on || !project.only)) await api.host.save({ ...project, off: !on })
    }
    const what = sites && project ? t('{name}的網域', project.name) : domain
    return run(switchKey(item), flip, { done: on ? t('已恢復{what}', what) : t('已暫停{what}', what) })
  }
}

interface OpenItemProps {
  item: Item
  name: string
  /** 專案底下的全部網域。 */
  sites?: Site[]
  /** 現在打得開，用最顯眼的樣子。 */
  up?: boolean
}

/** 標題旁邊的「打開」。暫停中打不開，換成「恢復」。全部暫停時要從最上面的「恢復全部網域」恢復。 */
export function OpenItem({ item, name, sites, up = item.tone === 'on' }: OpenItemProps) {
  const { state, isBusy } = useApp()
  const flip = useSwitch()
  const busy = isBusy(switchKey(item))
  if (item.tone === 'paused' && !state?.config?.paused)
    return (
      <Button tone="fill" aria-label={t('恢復{name}', name)} busy={busy} onClick={() => flip(item, true, sites)}>
        {!busy && <Play />}
        {t('恢復')}
      </Button>
    )
  return (
    <OpenButton url={item.url} tone={up ? 'fill' : 'plain'}>
      <ExternalLink />
      {t('開啟')}
    </OpenButton>
  )
}

interface PauseProps {
  item: Item
  name: string
  /** 專案底下的全部網域。 */
  sites?: Site[]
}

/** 沒有 server 可以停的，只能暫停網域。 */
export function PauseButton({ item, name, sites }: PauseProps) {
  const { isBusy } = useApp()
  const flip = useSwitch()
  const busy = isBusy(switchKey(item))
  return (
    <Button className="btn-small" aria-label={t('暫停{name}', name)} busy={busy} onClick={() => flip(item, false, sites)}>
      {!busy && <PauseIcon />}
      {t('暫停')}
    </Button>
  )
}
