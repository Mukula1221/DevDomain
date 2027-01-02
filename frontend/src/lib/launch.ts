import type { Action, Project, ProjectServer } from './types'

/** 要從 DevDomain 啟動的是哪個資料夾、用什麼指令。 */
export interface Launch {
  folder: string
  command: string
}

export const noLaunch: Launch = { folder: '', command: '' }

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
