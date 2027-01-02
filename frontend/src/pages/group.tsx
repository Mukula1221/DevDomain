import { Play, Square, X } from 'lucide-react'
import { api } from '../lib/api'
import { crateLink } from '../lib/crates'
import { rich, t } from '../lib/lang'
import { branchesOf } from '../lib/branches'
import { groupTabs, type GroupTab } from '../lib/places'
import { groupStatus, keyOf, type MemberState, statesOf } from '../lib/project-groups'
import { hostOf } from '../lib/projects'
import type { ProjectGroup } from '../lib/types'
import { Link } from '../router'
import { ServerLine } from '../site/branches'
import { GroupForm } from '../site/group-form'
import { GroupActions } from '../site/group-power'
import { Kind } from '../site/kind'
import { CrateActions } from '../site/crates'
import { Alarm, FailureNote } from '../site/status'
import { useApp } from '../state'
import { Button, IconButton } from '../ui/controls'
import { Dot, Head, Tabs } from '../ui/page'

/** container 啟動失敗。 */
function SupplyNote({ member: { title, supply } }: { member: MemberState }) {
  const { run, isBusy } = useApp()
  const { wrong, job } = supply!
  const key = `supply:${job}`
  return (
    <Alarm title={rich('{what}啟動失敗', { what: <Link className="name-link" to={crateLink(supply!)}>{title}</Link> })} detail={wrong}>
      <span className="grow" />
      <Button className="btn-small" busy={isBusy(key)} onClick={() => run(key, () => api.host.container('start', supply!))}>
        {t('重試')}
      </Button>
      <IconButton label={t('關閉')} onClick={() => run(`failure:${job}`, () => api.host.clearFailure(job))}>
        <X />
      </IconButton>
    </Alarm>
  )
}

/** 群組裡的一項 container。 */
function SupplyLine({ member: { title, tone, text, supply } }: { member: MemberState }) {
  const { run, isBusy, refresh } = useApp()
  const { waiting, stuck, for: names, ports, count, name } = supply!
  const key = `supply:${title}`
  const spelled = tone === 'moving' || tone === 'bad'
  return (
    <li data-tone={tone}>
      <Dot tone={tone} label={spelled ? undefined : text} />
      <b>
        <Link className="name-link" to={crateLink(supply!)} title={supply!.note || undefined}>
          {title}
        </Link>
      </b>
      <div className="branch-text">
        {spelled && !names && (
          <span className="state" data-tone={tone}>
            {text}
          </span>
        )}
        {names ? (
          <small>{stuck ? t('{names}啟動失敗，等待重試', names) : t('等待{names}就緒', names)}</small>
        ) : name === '' ? (
          count > 0 && <small>{t('{n}個 container', count)}</small>
        ) : (
          <ul className="addresses">
            {ports.map((p) => (
              <li key={p}>
                <span className="port">localhost:{p}</span>
              </li>
            ))}
          </ul>
        )}
      </div>
      <div className="row-actions">
        {names ? (
          <Button className="btn-small" aria-label={t('啟動{name}', title)} busy={isBusy(key)} onClick={() => run(key, () => api.host.container('start', supply!))}>
            {!isBusy(key) && <Play />}
            {t('啟動')}
          </Button>
        ) : waiting ? (
          <Button className="btn-small" disabled>
            <Square />
            {t('停止')}
          </Button>
        ) : (
          <CrateActions small need={supply!} state={supply!.state} onDone={() => void refresh()} />
        )}
      </div>
    </li>
  )
}

/** 一步一塊，看得出誰開好了、誰失敗、誰在等，也可以只操作其中一個。 */
function Now({ group }: { group: ProjectGroup }) {
  const { state, groups } = useApp()
  const steps = statesOf(group, state!.host.state!.projects)
  const itemOf = (id: string) => groups.find((g) => g.item.project!.id === id)
  return (
    <>
      {steps.flat().map((m) => {
        if (m.supply?.wrong) return <SupplyNote key={m.supply.job} member={m} />
        const found = m.failure && itemOf(m.project)
        return found && <FailureNote key={m.failure!.job} item={found.item} project={m.of!} failure={m.failure!} brief />
      })}
      {steps.map((step, i) => (
        <section key={i}>
          <h2>{t('第{n}步', i + 1)}</h2>
          <ul className="branches">
            {step.map((m) => {
              if (m.supply)
                return (
                  <li key={keyOf(m)}>
                    <ul className="branch-servers flat">
                      <SupplyLine member={m} />
                    </ul>
                  </li>
                )
              const { server, title, tone, text } = m
              const of = m.of!
              const found = itemOf(of.id)
              const branches = found ? branchesOf(found, state!).branches : []
              const branch = branches.find((b) => b.key === of.now) ?? branches[0]
              const at = branch?.servers.find((s) => s.server.path === server)
              const name = (
                <Link className="name-link" to={`/project/${of.id}`} title={of.note || undefined}>
                  {title}
                </Link>
              )
              const away = of.servers.find((s) => s.path === server)
              return (
                <li key={of.id + server}>
                  <ul className="branch-servers flat">
                    {branch && at ? (
                      <ServerLine project={of} branch={branch} at={{ ...at, title, tone, text }} several={false} name={name} />
                    ) : (
                      <li>
                        <Dot tone="off" />
                        <b>{name}</b>
                        <div className="branch-text">{away?.away && <small>{t('使用{host}', hostOf(away.remote))}</small>}</div>
                      </li>
                    )}
                  </ul>
                </li>
              )
            })}
          </ul>
        </section>
      ))}
    </>
  )
}

export function GroupPage({ group, tab: open }: { group: ProjectGroup; tab: GroupTab }) {
  const { state } = useApp()
  const { tone, text } = groupStatus(group, state!.host.state!.projects)
  const titles: Record<GroupTab, string> = { status: t('狀態'), settings: t('設定') }
  return (
    <>
      <title>{`${group.name} - DevDomain`}</title>
      <Head
        title={
          <>
            <Kind of="group" />
            <span className="domain">{group.name}</span>
          </>
        }
        note={group.note}
        below={
          <p className="status">
            <Dot tone={tone} />
            <span>{text}</span>
          </p>
        }
      >
        <GroupActions group={group} />
      </Head>
      <Tabs label={group.name} items={groupTabs.map((tab) => ({ to: `/group/${group.id}${tab === 'status' ? '' : `/${tab}`}`, title: titles[tab], current: tab === open }))} />
      <div className="body" key={`${group.id}/${open}`}>
        {open === 'status' ? <Now group={group} /> : <GroupForm group={group} />}
      </div>
    </>
  )
}
