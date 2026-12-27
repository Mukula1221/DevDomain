import { useEffect, useRef, useState } from 'react'
import { api } from '../lib/api'
import { projectOfHost, projectSite } from '../lib/projects'
import { siteOfHost } from '../lib/sites'
import type { LogEntry, Project, Site } from '../lib/types'

/** 每條線的編號：整個網域用網域 ID，路徑規則再加上路徑。 */
export const lineKey = (siteId: string, path = '') => siteId + path

export function lineOf(sites: Site[], projects: Project[], entry: Pick<LogEntry, 'host' | 'uri'>): string | null {
  const site = siteOfHost(sites, entry.host)
  if (!site) {
    const found = projectOfHost(projects, entry.host)
    return found?.current ? lineKey(projectSite(found.project.id)) : null
  }
  const path = entry.uri.replace(/[?#].*$/, '')
  const rule = site.rules.filter((r) => path === r.path || path.startsWith(`${r.path}/`)).sort((a, b) => b.path.length - a.path.length)[0]
  return lineKey(site.id, rule?.path)
}

/** 數每條線經過幾次連線，畫面用來讓光點跑過去。 */
export function useTraffic(sites: Site[], projects: Project[]): Record<string, number> {
  const [trips, setTrips] = useState<Record<string, number>>({})
  const known = useRef({ sites, projects })
  known.current = { sites, projects }

  useEffect(() => {
    let cursor = ''
    let timer = 0
    let stopped = false
    const since = Date.now()
    const tick = async () => {
      window.clearTimeout(timer)
      if (document.hidden) return
      try {
        const page = await api.logs(cursor, 200)
        cursor = page.next
        const lines = page.entries
          .filter((e) => Date.parse(e.time) > since)
          .map((e) => lineOf(known.current.sites, known.current.projects, e))
          .filter((k) => k !== null)
        if (lines.length > 0 && !stopped) {
          setTrips((old) => {
            const next = { ...old }
            for (const k of lines) next[k] = (next[k] ?? 0) + 1
            return next
          })
        }
      } catch {
        // 光點只是裝飾，讀不到就算了
      }
      if (!stopped) timer = window.setTimeout(tick, 1500)
    }
    void tick()
    document.addEventListener('visibilitychange', tick)
    return () => {
      stopped = true
      window.clearTimeout(timer)
      document.removeEventListener('visibilitychange', tick)
    }
  }, [])
  return trips
}
