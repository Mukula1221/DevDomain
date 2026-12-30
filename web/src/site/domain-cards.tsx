import { Globe } from 'lucide-react'
import { type Item, serverPath, serverStatus, shortName, type Status } from '../lib/items'
import { t } from '../lib/lang'
import { serverDomain, serverTitle } from '../lib/projects'
import type { Project, ProjectServer } from '../lib/types'
import { Link } from '../router'
import { About, Dot } from '../ui/page'

interface Card {
  domain: string
  to: string
  server?: ProjectServer
  note?: string
  status: Status
}

/** 有存過的網域，加上每個伺服器自動有的。 */
export function cardsOf(project: Project, domains: Item[]): Card[] {
  const own = domains.map((d): Card => {
    const server = project.servers.find((s) => (d.site ? s.path === d.site.server : serverDomain(project, s) === d.domain))
    // 代表整個專案的那一列，別的伺服器在跑也算在跑。卡片只說這個網域打不打得開
    const status = d.whole && server && project.servers.length > 1 && d.tone !== 'paused' ? serverStatus(project, server) : d
    return { domain: d.domain, to: d.path, server, note: d.site?.name, status }
  })
  const known = new Set(domains.flatMap((d) => [d.domain, ...(d.site?.domains ?? [])]))
  const automatic = project.servers
    .filter((s) => !known.has(serverDomain(project, s)))
    .map((server): Card => ({ domain: serverDomain(project, server), to: serverPath(project, server), server, status: serverStatus(project, server) }))
  return [...own, ...automatic]
}

/** 專案有哪些網域，點了到網域的設定。 */
export function DomainCards({ project, domains }: { project: Project; domains: Item[] }) {
  return (
    <section>
      <h2>{t('網域｜標題，好幾個')}</h2>
      <ul className="cards">
        {cardsOf(project, domains).map(({ domain, to, server, note, status: { tone, text } }) => {
          const short = shortName(domain)
          const spelled = tone !== 'on' && tone !== 'off' // 在跑和沒在跑的看圓點就知道
          return (
            <li key={domain}>
              <Link to={to} className="card">
                <b>
                  <Globe />
                  <span>
                    {short}
                    {short !== domain && <small>.localhost</small>}
                  </span>
                  <Dot tone={tone} label={spelled ? undefined : text} />
                </b>
                {server && project.servers.length > 1 && <small>{serverTitle(project, server)}</small>}
                <About text={note} line />
                {spelled && (
                  <small className="card-state" data-tone={tone}>
                    {text}
                  </small>
                )}
              </Link>
            </li>
          )
        })}
      </ul>
    </section>
  )
}
