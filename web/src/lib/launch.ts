import { serverFolder } from './groups'
import { keepUp } from './sites'
import type { Action, Project, ProjectServer, Site } from './types'

/** 「從 DevDomain 啟動」要填的。 */
export interface Launch {
  folder: string
  command: string
  env: string
  /** 平常的 port。還沒接到專案時是 0，用的是目標的 port。 */
  port: number
}

export const noLaunch: Launch = { folder: '', command: '', env: '', port: 0 }

export interface Linked {
  project: Project
  server: ProjectServer
}

/** 接到哪個專案的哪個伺服器。沒有接到專案，或現在看不到時是 undefined。 */
export function linkOf(a: Pick<Action, 'type' | 'project' | 'server'>, projects: Project[] = []): Linked | undefined {
  const project = a.type === 'project' ? projects.find((p) => p.id === a.project) : undefined
  const server = project?.servers.find((s) => s.path === a.server)
  return project && server && { project, server }
}

export const launchOf = (link: Linked | undefined): Launch => (link ? { folder: serverFolder(link.project, link.server), command: link.server.command, env: link.server.env, port: link.server.port } : noLaunch)

/** 換了資料夾就是換成另一個伺服器，原本那一個的指令和環境變數不能帶過去。改回來就恢復。home 是現在接到的那一個。 */
export function editLaunch(old: Launch, part: Partial<Launch>, home: Launch): Launch {
  const next = { ...old, ...part }
  if (!home.folder || next.folder === old.folder) return next
  if (next.folder.trim() === home.folder) return { ...home, folder: next.folder }
  return old.folder.trim() === home.folder ? { ...noLaunch, folder: next.folder } : next
}

interface Draft {
  site: Site
  launch: Launch
}

/** 填到一半時，背景程式改了別的欄位，例如認出平常的 port，沒動過的欄位要跟著換。不然儲存時會改回舊的。 */
export function followUp<T extends Draft>(draft: T, before: T, after: T): T {
  const next = keepUp(draft, before, after)
  if (draft.site.project !== before.site.project || draft.site.server !== before.site.server) return next
  const pick = <K extends keyof Launch>(k: K) => (draft.launch[k] === before.launch[k] ? after.launch[k] : draft.launch[k])
  return { ...next, launch: { folder: pick('folder'), command: pick('command'), env: pick('env'), port: pick('port') } }
}
