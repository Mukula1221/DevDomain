import type { Project, ProjectCopy, ProjectServer, RunningServer } from './types'

/** server 的稱呼。只有一個後端時叫後端，有好幾個時用網域前面那一段分辨。 */
export function serverTitle(project: Pick<Project, 'servers'>, server: ProjectServer): string {
  if (server.front && !server.label) return '前端'
  if (!server.front && project.servers.filter((s) => !s.front).length === 1) return '後端'
  return server.label || (server.path.split('/').at(-1) ?? '')
}

export const hostOf = (url: string) => (URL.canParse(url) ? new URL(url).host : url)

/** 說明每個 server 開在哪裡。還在啟動、停止中、改用別台主機的也寫出來。 */
export function portsText(project: Project, copy: ProjectCopy | undefined): string {
  return project.servers
    .flatMap((server) => {
      const name = project.servers.length > 1 ? serverTitle(project, server) : ''
      if (server.away) return [`${name}用 ${hostOf(server.remote)}`]
      return (copy?.servers ?? [])
        .filter((s) => s.path === server.path)
        .map((s) => [name, { running: s.ports.join('、'), starting: '啟動中', stopping: '停止中' }[s.state]].filter(Boolean).join(' '))
    })
    .join('、')
}

export const currentCopy = (project: Project): ProjectCopy | undefined => project.copies.find((c) => c.key === project.now)

/** 按「啟動」會開起來的 server。 */
export const missing = (project: Project): ProjectServer[] => project.servers.filter((s) => project.missing.includes(s.path))

/** 目前使用的那一份，有哪些是從 DevDomain 啟動的。 */
export const ours = (project: Project): RunningServer[] => (currentCopy(project)?.servers ?? []).filter((s) => s.ours)

export const isMoving = (project: Project) => project.copies.some((c) => c.servers.some((s) => s.state !== 'running'))

/** 某一份可以啟動哪些 server。together 是平常會不會一起啟動。 */
export function startable(project: Project, key: string) {
  const up = project.copies.find((c) => c.key === key)?.servers.map((s) => s.path) ?? []
  return project.servers
    .filter((s) => !up.includes(s.path))
    .map((s) => ({ path: s.path, title: serverTitle(project, s), command: s.command || (project.guesses[s.path] ?? ''), together: !s.skip && !s.away }))
}

/** 目前使用的那一份，有哪些 server 不是開在平常的 port。選過之後會自動接過去，不用再提。 */
export function offUsual(project: Project): number[] {
  if (project.picked) return []
  return (currentCopy(project)?.servers ?? []).flatMap((running) => {
    const usual = project.servers.find((s) => s.path === running.path)?.port
    return usual && running.state === 'running' && !running.ports.includes(usual) ? [usual] : []
  })
}

/** 網址屬於哪個專案。current 是 false 時，網址固定接到某一份，不會跟著切換。 */
export function projectOfHost(projects: Project[], host: string): { project: Project; current: boolean } | undefined {
  if (!host.endsWith('.localhost')) return undefined
  const name = host.slice(0, -'.localhost'.length).split('.').at(-1) ?? ''
  const exact = projects.find((p) => p.name === name)
  if (exact) return { project: exact, current: true }
  const [closest] = projects.filter((p) => name.startsWith(`${p.name}-`)).sort((a, b) => b.name.length - a.name.length)
  return closest && { project: closest, current: false }
}

/** 接在中文後面的名稱。英文和數字開頭的，前面要空一格。 */
export const after = (name: string) => (/^[\x21-\x7e]/.test(name) ? ` ${name}` : name)

export const projectSite = (id: string) => `p:${id}`
