import { Pencil, Plus, TriangleAlert } from 'lucide-react'
import { t } from '../lib/lang'
import { crateLink } from '../lib/crates'
import { groupStatus, keyOf, type MemberState, statesOf, summary } from '../lib/project-groups'
import type { Project, ProjectGroup } from '../lib/types'
import { Link } from '../router'
import { useApp } from '../state'
import { About, Dot } from '../ui/page'
import { GroupActions } from './group-power'
import { GroupTag } from './tags'

/** 新增群組。projects 是先勾選的專案，from 是從哪個專案的設定過來的。 */
export const AddGroup = ({ projects, from }: { projects: string[]; from?: string }) => (
  <Link className="btn btn-quiet btn-small" to={`/new?${new URLSearchParams({ kind: 'group', with: projects.join(), ...(from && { from }) })}`}>
    <Plus />
    {t('新增群組')}
  </Link>
)

export const logOf = ({ project, server, failure }: MemberState) => `/project/${project}/log?${new URLSearchParams({ server, copy: failure!.copy })}`

/** 點了到哪裡。失敗的直接看原因。 */
const placeOf = (m: MemberState): string => (m.supply ? crateLink(m.supply) : m.failure?.log ? logOf(m) : `/project/${m.project}`)

/** 群組裡每一項現在怎樣，一步接一步。 */
export const Members = ({ steps }: { steps: MemberState[][] }) => (
  <ol className="members">
    {steps.map((step, i) => (
      <li key={i}>
        {step.map((m) => (
          <Link key={keyOf(m)} className="member" data-tone={m.tone} to={placeOf(m)} title={(m.of?.note ?? m.supply?.note) || undefined}>
            {m.tone === 'bad' ? <TriangleAlert /> : <Dot tone={m.tone} />}
            {m.title}
            <small>{m.text}</small>
          </Link>
        ))}
      </li>
    ))}
  </ol>
)

/** 總覽的一個群組。 */
function GroupRow({ group }: { group: ProjectGroup }) {
  const { state } = useApp()
  const projects = state?.host.state?.projects ?? []
  const steps = statesOf(group, projects)
  const { tone, text } = groupStatus(group, projects)
  return (
    <li data-find={group.id} tabIndex={-1}>
      <Dot tone={tone} label={text} />
      <Link className="row-name" to={`/group/${group.id}`}>
        {group.name}
      </Link>
      <div className="row-text">
        <Members steps={steps} />
        <About text={group.note} line />
      </div>
      <div className="row-actions">
        <GroupActions group={group} small />
      </div>
    </li>
  )
}

/** 專案頁：按「啟動」會一起啟動哪些東西。只剩自己時不用寫。 */
export function Together({ project }: { project: Project }) {
  const { state } = useApp()
  const { groups = [], projects = [] } = state?.host.state ?? {}
  const group = groups.find((g) => g.id === project.group)
  if (!group || (group.containers.length === 0 && !group.members.some((m) => m.project !== project.id))) return null
  return (
    <p className="together">
      <span>{t('一起啟動的群組')}</span>
      <GroupTag id={group.id} name={group.name} />
      <small>{summary(group, projects)}</small>
      <Link className="btn btn-quiet btn-small" title={t('編輯群組')} to={`/group/${group.id}/settings`}>
        <Pencil />
        {t('編輯')}
      </Link>
    </p>
  )
}

/** 總覽的「群組」那一區。picked 是已經勾選的專案，新增時先放進去。 */
export function GroupZone({ groups, picked }: { groups: ProjectGroup[]; picked: string[] }) {
  if (groups.length === 0) return null
  return (
    <section>
      <header className="zone-head">
        <h2>{t('群組')}</h2>
        <AddGroup projects={picked} />
      </header>
      <ul className="rows bundles">
        {groups.map((g) => (
          <GroupRow key={g.id} group={g} />
        ))}
      </ul>
    </section>
  )
}
