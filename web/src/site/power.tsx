import { ChevronDown, Play, Square } from 'lucide-react'
import { useRest } from '../hooks'
import { api } from '../lib/api'
import { type Item, powerOf } from '../lib/items'
import { after, currentCopy, missing, ours, serverTitle, startable } from '../lib/projects'
import type { Project } from '../lib/types'
import { linkOf, useApp } from '../state'
import { Button, Switch } from '../ui/controls'
import { Menu, type MenuItem } from '../ui/overlay'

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

/** 停掉每一個從 DevDomain 啟動的 server。沒有在跑的是 null。 */
export function useStopAll(): { label: string; busy: boolean; stop: () => void } | null {
  const { state, run, isBusy } = useApp()
  if (!state?.host.state?.projects.some((p) => p.copies.some((c) => c.servers.some((s) => s.ours)))) return null
  return { label: '停掉全部 server', busy: isBusy('stop-all'), stop: () => void run('stop-all', () => api.host.stop({ all: true }), { done: '已停掉從這裡啟動的 server' }) }
}

/** 標題和總覽裡的「啟動」「停止」。只缺其中一個 server 時，寫清楚會開哪一個。name 是同一頁有好幾個時，唸給看不到畫面的人聽的。 */
export function Power({ project, className, name }: { project: Project; className?: string; name?: string }) {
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
      {ours(project).length > 0 && (
        <Button className={className} aria-label={name && `停止${after(name)}`} disabled={blocked || stopping} onClick={() => stop()}>
          <Square />
          停止
        </Button>
      )}
    </>
  )
}

/** 暫停或恢復一個網域。 */
export function OnOff({ item }: { item: Item }) {
  const { state, run, isBusy } = useApp()
  const { site, project } = item
  const key = site ? `site:${site.id}` : `project:${project!.id}`
  const all = state?.config?.paused ?? false // 這時候每個網域都不通，要從最上面的「全部啟動」恢復
  const on = !all && !site?.paused && !project?.off
  const flip = async (next: boolean) => {
    if (site) await api.siteAction(site.id, next ? 'start' : 'pause')
    if (project && project.off === next && (next || !project.only)) await api.host.save({ ...project, off: !next })
  }
  return <Switch checked={on} label={`${item.domain} 的開關`} title={all ? '全部網域都暫停中' : on ? '暫停這個網域' : '啟動這個網域'} busy={isBusy(key)} disabled={all} onChange={(next) => run(key, () => flip(next), { done: `${next ? '已啟動' : '已暫停'} ${item.domain}` })} />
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
