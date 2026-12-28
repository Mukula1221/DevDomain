import { ChevronDown, ExternalLink, Pause, Play, Square } from 'lucide-react'
import { useState } from 'react'
import { useRest } from '../hooks'
import { api } from '../lib/api'
import { type Item, powerOf } from '../lib/items'
import { after, before, currentCopy, isIdle, missing, serverTitle, startable } from '../lib/projects'
import type { Project, ProjectCopy, ProjectServer, Site } from '../lib/types'
import { Link } from '../router'
import { linkOf, useApp } from '../state'
import { Button, IconButton, OpenButton } from '../ui/controls'
import { Confirm, Menu } from '../ui/overlay'

interface StartOptions {
  /** 只啟動這幾個，沒寫就是還沒開的全部。 */
  servers?: string[]
  /** 開好之後，專案的網址改接到這一份。 */
  use?: boolean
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
    start: (copy = project.now, servers?: string[]) => act(() => launch(project.id, copy, { servers, use: copy !== project.now && isIdle(project) })),
    /** ours 是只停從 DevDomain 啟動的。 */
    stop: (copies: ProjectCopy[], { servers, ours, done }: { servers?: string[]; ours?: boolean; done?: string } = {}) =>
      act(() => run(key, () => Promise.all(copies.map((c) => api.host.stop({ project: project.id, copy: c.key, servers, ours }))), { done })),
    restart: () => act(() => run(key, () => api.host.restart({ project: project.id, copy: project.now }))),
    use: (copy: string, title: string) => act(() => run(key, () => api.host.use(project.id, copy), { done: `現在用${after(title)}，打開的頁面要重新整理` })),
  }
}

/** 停掉每一個從 DevDomain 啟動的 server。none 是現在沒有可以停的。 */
export function useStopAll() {
  const { state, run, isBusy } = useApp()
  return {
    label: '停掉全部伺服器',
    none: !state?.host.state?.projects.some((p) => p.copies.some((c) => c.servers.some((s) => s.ours))),
    busy: isBusy('stop-all'),
    stop: () => void run('stop-all', () => api.host.stop({ all: true }), { done: '已停掉從這裡啟動的伺服器' }),
  }
}

/** 暫停或恢復全部網域。server 照跑，只是網域打不開。 */
export function usePauseAll() {
  const { state, offline, run, isBusy } = useApp()
  const paused = state?.config?.paused ?? false
  return {
    paused,
    label: paused ? '恢復全部網域' : '暫停全部網域',
    busy: isBusy('service'),
    disabled: offline || !state?.config || state.service.state !== 'running',
    flip: () => void run('service', () => api.service(paused ? 'start' : 'pause'), { done: paused ? '已恢復全部網域' : '已暫停全部網域' }),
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
  const label = `停止${after(name)}`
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
          停止
        </Button>
      )}
      {asking && (
        <Confirm title={`要停掉${before(after(name))}的伺服器嗎？`} confirm="停掉" busyKey={`project:${project.id}`} onClose={() => setAsking(false)} onConfirm={() => power.stop(copies, { servers, done: `已停掉${after(name)}` })}>
          <p>{others < running.length ? '裡面有不是' : '不是'}從 DevDomain 啟動的。從 Visual Studio 開的話，偵錯也會結束。</p>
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
    <IconButton className={className} label={`啟動${after(project.name)}`} disabled={power.blocked} onClick={() => power.start()}>
      {power.busy ? <span className="spin" aria-hidden="true" /> : <Play />}
    </IconButton>
  )
}

/** 啟動專案還沒開的。已經有在跑的話，寫清楚會開哪一個。 */
export function StartMissing({ project, power, name }: { project: Project; power: Power; /** 同一頁有好幾個時，唸給看不到畫面的人聽的。 */ name?: string }) {
  const need = missing(project)
  const some = (currentCopy(project)?.servers.length ?? 0) > 0
  const what = some ? need.map((s) => serverTitle(project, s)).join('、') : ''
  if (need.length === 0) return null
  return (
    <Button className="btn-small" tone={some ? 'plain' : 'fill'} aria-label={name && `啟動${after(name)}${what && ` 的${after(what)}`}`} busy={power.busy} disabled={power.blocked} onClick={() => power.start()}>
      {!power.busy && <Play />}
      啟動{after(what)}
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

/** 某個分支的「啟動」。有好幾個伺服器時，旁邊可以選只開其中一個。猜不出怎麼啟動的，帶去填。 */
export function StartCopy({ project, copy, name, power, fill, open }: StartCopyProps) {
  const alone = project.servers.length === 1 // 只剩一個時一定可以啟動，就算設成不要跟專案一起啟動
  const left = startable(project, copy).filter((s) => alone || open !== true || s.together)
  const together = left.filter((s) => s.together)
  const known = left.some((s) => project.guesses[s.path] || project.servers.find((x) => x.path === s.path)!.command)
  if (left.length === 0 || (alone && project.servers[0]!.away)) return null // 改用別台主機的，要先改回來
  if (!known)
    return copy === project.now ? (
      <Link className="btn btn-quiet btn-small" to={`/project/${project.id}/settings?edit=command`}>
        填啟動指令
      </Link>
    ) : null
  return (
    <span className="split">
      {(alone || together.length > 0) && (
        <Button className="btn-small" tone={fill ? 'fill' : 'plain'} aria-label={`啟動${after(name)}`} busy={power.busy} disabled={power.blocked} onClick={() => power.start(copy, together.length > 0 ? undefined : left.map((s) => s.path))}>
          {!power.busy && <Play />}
          啟動
        </Button>
      )}
      {!alone && !open && (
        <Menu label="其他啟動方式" className="btn btn-plain btn-small btn-more" items={[left.map((s) => ({ label: `只啟動${after(s.title)}`, icon: <Play />, run: () => void power.start(copy, [s.path]) }))]} disabled={power.blocked}>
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
    return run(switchKey(item), flip, { done: `${on ? '已恢復' : '已暫停'}${sites && project ? `${before(after(project.name))}的網域` : ` ${domain}`}` })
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
      <Button tone="fill" aria-label={`恢復${after(name)}`} busy={busy} onClick={() => flip(item, true, sites)}>
        {!busy && <Play />}
        恢復
      </Button>
    )
  return (
    <OpenButton url={item.url} tone={up ? 'fill' : 'plain'}>
      <ExternalLink />
      打開
    </OpenButton>
  )
}

/** 沒有 server 可以停的，只能暫停網域。 */
export function PauseButton({ item, name }: { item: Item; name: string }) {
  const { isBusy } = useApp()
  const flip = useSwitch()
  const busy = isBusy(switchKey(item))
  return (
    <Button className="btn-small" aria-label={`暫停${after(name)}`} busy={busy} onClick={() => flip(item, false)}>
      {!busy && <Pause />}
      暫停
    </Button>
  )
}
