import { ChevronDown, Play, Square } from 'lucide-react'
import { useRest } from '../hooks'
import { api } from '../lib/api'
import { powerOf } from '../lib/items'
import { after, currentCopy, missing, ours, serverTitle, startable } from '../lib/projects'
import type { Project } from '../lib/types'
import { linkOf, useApp } from '../state'
import { Button } from '../ui/controls'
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

/** 標題旁邊的「啟動」「停止」。只缺其中一個 server 時，寫清楚會開哪一個。 */
export function Power({ project }: { project: Project }) {
  const { start, stop, blocked, busy } = usePower(project)
  const need = missing(project)
  const some = (currentCopy(project)?.servers.length ?? 0) > 0
  const what = some ? need.map((s) => serverTitle(project, s)).join('、') : ''
  const stopping = ours(project).every((s) => s.state === 'stopping')
  return (
    <>
      {powerOf(project) === 'start' && (
        <Button tone={some ? 'plain' : 'fill'} busy={busy} disabled={blocked} onClick={() => start()}>
          {!busy && <Play />}
          啟動{after(what)}
        </Button>
      )}
      {ours(project).length > 0 && (
        <Button disabled={blocked || stopping} onClick={() => stop()}>
          <Square />
          停止
        </Button>
      )}
    </>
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
