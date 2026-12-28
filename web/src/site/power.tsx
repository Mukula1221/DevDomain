import { ChevronDown, Pause, Play, Square } from 'lucide-react'
import { useState } from 'react'
import { useRest } from '../hooks'
import { api } from '../lib/api'
import { type Item, powerOf, shortName } from '../lib/items'
import { after, before, currentCopy, missing, ours, serverTitle, startable } from '../lib/projects'
import type { Project, ProjectCopy, Site } from '../lib/types'
import { linkOf, useApp } from '../state'
import { Button, IconButton, Switch } from '../ui/controls'
import { Confirm, Menu, type MenuItem } from '../ui/overlay'

interface StartOptions {
  /** 只啟動這幾個，沒寫就是還沒開的全部。 */
  servers?: string[]
  /** 開好之後網址切換過去。 */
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

/** 啟動、停止專案的某一份。沒寫哪一份就是目前使用的。 */
export function usePower(project: Project) {
  const { run, isBusy } = useApp()
  const launch = useStart()
  const [resting, rest] = useRest()
  const key = `project:${project.id}`
  const busy = isBusy(key)
  const servers = project.only
  const act = async (work: () => Promise<unknown>, done?: string) => {
    await run(key, work, { done })
    rest()
  }
  return {
    busy,
    blocked: busy || resting,
    start: async (copy = project.now, options: StartOptions = {}) => {
      await launch(project.id, copy, { servers, ...options })
      rest()
    },
    /** 只停從 DevDomain 啟動的。別的程式開的不在這裡停，免得不小心關掉 Visual Studio 的偵錯。 */
    stop: (copy = project.now) => act(() => api.host.stop({ project: project.id, copy, servers, ours: true })),
    restart: () => act(() => api.host.restart({ project: project.id, copy: project.now, servers })),
    use: (copy: string, title: string) => act(() => api.host.use(project.id, copy), `現在用${after(title)}，打開的頁面要重新整理`),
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

/** 清單和卡片上的小按鈕：還有沒開的就啟動，都開了就停掉。 */
export function QuickPower({ item, name = shortName(item.domain), className = '' }: { item: Item; name?: string; className?: string }) {
  const { start, stop, blocked, busy } = usePower(item.project!)
  const what = item.tone === 'paused' ? null : powerOf(item.project!)
  if (!what) return null
  return (
    <IconButton className={className} label={`${what === 'start' ? '啟動' : '停止'}${after(name)}`} disabled={blocked} onClick={() => (what === 'start' ? start() : stop())}>
      {busy ? <span className="spin" aria-hidden="true" /> : what === 'start' ? <Play /> : <Square />}
    </IconButton>
  )
}

interface PowerProps {
  project: Project
  className?: string
  /** 同一頁有好幾個時，唸給看不到畫面的人聽的。 */
  name?: string
  /** 只要「啟動」，旁邊另外有停止的。 */
  startOnly?: boolean
}

/** 標題和總覽裡的「啟動」「停止」。只缺其中一個 server 時，寫清楚會開哪一個。 */
export function Power({ project, className, name, startOnly }: PowerProps) {
  const { start, stop, blocked, busy } = usePower(project)
  const need = missing(project)
  const some = (currentCopy(project)?.servers.length ?? 0) > 0
  const what = some ? need.map((s) => serverTitle(project, s)).join('、') : ''
  const stopping = ours(project).every((s) => s.state === 'stopping')
  return (
    <>
      {powerOf(project) === 'start' && (
        <Button className={className} tone={some ? 'plain' : 'fill'} aria-label={name && `啟動${after(name)}${what && ` 的${after(what)}`}`} busy={busy} disabled={blocked} onClick={() => start()}>
          {!busy && <Play />}
          啟動{after(what)}
        </Button>
      )}
      {!startOnly && ours(project).length > 0 && (
        <Button className={className} disabled={blocked || stopping} onClick={() => stop()}>
          <Square />
          停止
        </Button>
      )}
    </>
  )
}

interface StopCopyProps {
  project: Project
  copy: ProjectCopy
  /** 要停的是誰，沒寫就是這一份的名稱。 */
  name?: string
}

/** 停掉某一份。不是從這裡開的要先問，從 Visual Studio 開的話，偵錯也會結束。 */
export function StopCopy({ project, copy, name = copy.title }: StopCopyProps) {
  const { run } = useApp()
  const { stop, blocked } = usePower(project)
  const [asking, setAsking] = useState(false)
  const others = copy.servers.filter((s) => !s.ours)
  const key = `project:${project.id}`
  return (
    <>
      <Button className="btn-small" aria-label={`停止${after(name)}`} disabled={blocked || copy.servers.every((s) => s.state === 'stopping')} onClick={() => (others.length > 0 ? setAsking(true) : stop(copy.key))}>
        <Square />
        停止
      </Button>
      {asking && (
        <Confirm title={`要停掉${before(after(name))}的伺服器嗎？`} confirm="停掉" busyKey={key} onClose={() => setAsking(false)} onConfirm={() => run(key, () => api.host.stop({ project: project.id, copy: copy.key, servers: project.only }), { done: `已停掉${after(name)}` })}>
          <p>{others.length < copy.servers.length ? '裡面有不是' : '不是'}從 DevDomain 啟動的。從 Visual Studio 開的話，偵錯也會結束。</p>
        </Confirm>
      )}
    </>
  )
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
    return run(switchKey(item), flip, { done: `${on ? '已恢復' : '已暫停'}${sites ? `${before(after(project!.name))}的網域` : ` ${domain}`}` })
  }
}

export function OnOff({ item, sites }: { item: Item; sites?: Site[] }) {
  const { state, isBusy } = useApp()
  const flip = useSwitch()
  const all = state?.config?.paused ?? false // 這時候每個網域都不通，要從最上面的「恢復全部網域」恢復
  const on = item.tone !== 'paused'
  const what = sites ? '這個專案的網域' : '這個網域'
  return <Switch checked={on} label={`${sites ? item.project!.name : item.domain} 的開關`} title={all ? '全部網域都暫停中' : `${on ? '暫停' : '恢復'}${what}`} busy={isBusy(switchKey(item))} disabled={all} onChange={(next) => flip(item, next, sites)} />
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

/** 某一份的「啟動」，旁邊可以選只開其中一個，或開好之後不要切換。 */
export function StartCopy({ project, copy }: { project: Project; copy: string }) {
  const { start, blocked, busy } = usePower(project)
  const left = startable(project, copy)
  const elsewhere = copy !== project.now
  const items: MenuItem[] = [
    ...(elsewhere ? [{ label: '啟動，但是不切換', icon: <Play />, run: () => void start(copy) }] : []),
    ...(left.length > 1 || left.some((s) => !s.together) ? left.map((s) => ({ label: `只啟動${after(s.title)}`, icon: <Play />, run: () => void start(copy, { servers: [s.path], use: elsewhere }) })) : []),
  ]
  if (left.length === 0) return null
  return (
    <span className="split">
      {left.some((s) => s.together) && (
        <Button className="btn-small" busy={busy} disabled={blocked} title={elsewhere ? '開好之後網址會切換過去' : undefined} onClick={() => start(copy, { use: elsewhere })}>
          {!busy && <Play />}
          啟動
        </Button>
      )}
      <Menu label="其他啟動方式" className="btn btn-plain btn-small btn-more" items={[items]} disabled={blocked}>
        <ChevronDown />
      </Menu>
    </span>
  )
}
