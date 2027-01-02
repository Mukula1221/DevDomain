import { needOf, overlaps, sameNeed } from './bundles'
import { crateStatus, dotted, nameOf, whereIs } from './crates'
import { paused, stateOf, type Status } from './items'
import { isRightToLeft, current, list, t } from './lang'
import { currentCopy, serverTitle } from './projects'
import type { Failure, Need, Project, ProjectGroup, ProjectServer, RunningServer, SavedGroup, Supply } from './types'

/** 等待中的伺服器在等誰。 */
export const waitText = (s: RunningServer): string => (s.stuck ? t('{names}啟動失敗，等待重試', s.for) : t('等待{names}就緒', s.for))

/** 群組裡的一個伺服器，或一項 container。 */
export interface StepRow {
  /** container 沒有專案和伺服器，看 need。 */
  project: string
  server: string
  title: string
  step: number
  need?: Need
}

/** 專案常常跟 compose 專案同名，要寫是 container。 */
const needRow = (n: Need, step: number): StepRow => ({ project: '', server: '', title: t('Container（{name}）', dotted(nameOf(n), whereIs(n.engine))), step, need: needOf(n) })

export const keyOf = ({ project, server, need }: StepRow): string => (need ? Object.values(need) : [project, server]).join('\n')

/** 專案常常跟 compose 專案同名，要寫是專案。只有一個伺服器時就是專案的名稱。 */
const titleOf = (project: Project, server: ProjectServer) => t('專案（{name}）', project.servers.length > 1 ? t('{name}的{what}', project.name, serverTitle(project, server)) : project.name)

/** 步驟從 1 開始，中間空的拿掉。 */
function packed(rows: StepRow[]): StepRow[] {
  const used = [...new Set(rows.map((r) => r.step))].sort((a, b) => a - b)
  return rows.map((r) => ({ ...r, step: used.indexOf(r.step) + 1 }))
}

/** 專案的每個伺服器各一列。沒有寫在第幾步的，跟著同一個專案最後的那一步，跟背景程式一樣。 */
export function rowsFor(project: Project, steps: Record<string, number> = {}): StepRow[] {
  const last = Math.max(1, ...Object.values(steps))
  return project.servers.map((server) => ({ project: project.id, server: server.path, title: titleOf(project, server), step: steps[server.path] ?? last }))
}

export const rowsOf = ({ members, containers }: Pick<SavedGroup, 'members' | 'containers'>, projects: Project[]): StepRow[] =>
  packed([
    ...containers.map((c) => needRow(c, c.step)),
    ...members.flatMap(({ project: id, steps }) => {
      const project = projects.find((p) => p.id === id)
      return project ? rowsFor(project, steps) : []
    }),
  ])

export const stepsOf = (rows: StepRow[]): StepRow[][] => {
  const steps: StepRow[][] = []
  for (const row of rows) (steps[row.step - 1] ??= []).push(row)
  return steps
}

/** 移到第 to 步。超過最後一步就多一步，0 是排到最前面。 */
export const move = (rows: StepRow[], at: number, to: number): StepRow[] => packed(rows.map((r, i) => (i === at ? { ...r, step: to } : r)))

/** 這一步有東西，而且都是 container。 */
const onlyNeeds = (rows: StepRow[], step: number) => rows.some((r) => r.step === step) && rows.every((r) => r.step !== step || r.need)

/** 勾選的換成這些專案。新加入的排在最後一步，拿掉的整個移除。最後一步都是 container 時，排在它後面。 */
export function chosenTo(rows: StepRow[], chosen: string[], projects: Project[]): StepRow[] {
  const end = Math.max(1, ...rows.map((r) => r.step))
  const last = onlyNeeds(rows, end) ? end + 1 : end
  const added = projects.filter((p) => chosen.includes(p.id) && !rows.some((r) => r.project === p.id))
  return packed([...rows.filter((r) => r.need || chosen.includes(r.project)), ...added.flatMap((p) => rowsFor(p).map((r) => ({ ...r, step: last })))])
}

export const needsIn = (rows: StepRow[]): Need[] => rows.flatMap((r) => r.need ?? [])

/** 勾選的換成這些 container。新加入的在最前面自己一步，通常是別人要等它。 */
export function suppliesTo(rows: StepRow[], chosen: Need[]): StepRow[] {
  const kept = rows.filter((r) => !r.need || chosen.some((n) => sameNeed(n, r.need!)))
  const before = needsIn(rows)
  const step = kept.length === 0 || onlyNeeds(kept, 1) ? 1 : 0
  const added = chosen.filter((n) => !before.some((x) => sameNeed(x, n))).map((n) => needRow(n, step))
  return packed([...kept.filter((r) => r.need), ...added, ...kept.filter((r) => !r.need)])
}

/** 選了整個 compose，就不用再選裡面的其中一個，反過來也一樣。 */
export const withNeed = (chosen: Need[], need: Need, on: boolean): Need[] =>
  on ? [...chosen.filter((n) => !overlaps(n, need)), need] : chosen.filter((n) => !sameNeed(n, need))

/** 勾選或取消 compose 裡的其中一個。整個都選的時候拿掉一個，就變成只選其他的；一個一個勾到全滿，就是選整個。 */
export function withInside(chosen: Need[], whole: Need, inside: Need[], one: Need, on: boolean): Need[] {
  const all = chosen.some((n) => sameNeed(n, whole))
  const others = inside.filter((n) => !sameNeed(n, one))
  if (!on) return all ? [...withNeed(chosen, whole, false), ...others.map(needOf)] : withNeed(chosen, one, false)
  return others.every((n) => chosen.some((x) => sameNeed(x, n))) ? withNeed(chosen, whole, true) : withNeed(chosen, one, true)
}

/** 要存的內容。 */
export const savedOf = (rows: StepRow[]): Pick<SavedGroup, 'members' | 'containers'> => ({ members: membersOf(rows), containers: rows.flatMap(({ need, step }) => (need ? { ...need, step } : [])) })

/** 把專案加到群組的最後一步，要存的內容。 */
export const joined = (group: ProjectGroup, project: Project, projects: Project[]): SavedGroup => {
  const rows = rowsOf(group, projects)
  return { id: group.id, name: group.name, note: group.note, ...savedOf(chosenTo(rows, [...rows.map((r) => r.project), project.id], projects)) }
}

export function membersOf(rows: StepRow[]): ProjectGroup['members'] {
  const members = new Map<string, Record<string, number>>()
  for (const { project, server, step, need } of rows) if (!need) members.set(project, { ...members.get(project), [server]: step })
  return [...members].map(([project, steps]) => ({ project, steps }))
}

/** 用一行寫出順序，例如 auth、blog → shop 的 web。 */
export const summary = (group: ProjectGroup, projects: Project[]): string =>
  stepsOf(rowsOf(group, projects)).map((step) => list(step.map((r) => r.title))).join(isRightToLeft(current()) ? ' ← ' : ' → ')

/** 群組裡的一項現在怎樣。伺服器看的是專案目前使用的分支。 */
export interface MemberState extends StepRow, Status {
  of?: Project
  running?: RunningServer
  failure?: Failure
  supply?: Supply
}

const supplyStatus = ({ state, waiting, for: names, wrong }: Supply): Status =>
  wrong ? { tone: 'bad', text: t('啟動失敗') } : waiting ? { tone: 'moving', text: names ? t('等待中') : t('啟動中') } : crateStatus(state)
/** 一步一組。 */
export const statesOf = (group: ProjectGroup, projects: Project[]): MemberState[][] =>
  stepsOf(rowsOf(group, projects)).map((step) =>
    step.map((row) => {
      if (row.need) {
        const supply = group.containers.find((c) => sameNeed(c, row.need!))!
        return { ...row, supply, ...supplyStatus(supply) }
      }
      const of = projects.find((p) => p.id === row.project)!
      const running = currentCopy(of)?.servers.find((s) => s.path === row.server)
      const failure = of.failures.find((f) => f.copy === of.now && f.path === row.server)
      return { ...row, of, running, failure, ...(of.off ? paused() : running?.waiting && running.for ? { tone: 'moving' as const, text: t('等待中') } : stateOf(running, failure)) }
    }),
  )

/** 群組現在怎樣。missing 是還有可以啟動的。 */
export function groupState(group: ProjectGroup, projects: Project[]) {
  const all = statesOf(group, projects).flat()
  const count = (wanted: (m: MemberState) => unknown) => all.filter(wanted).length
  return {
    running: count(({ running, supply }) => running?.state === 'running' || supply?.state === 'running'),
    waiting: count(({ running, supply }) => running?.waiting || (supply?.waiting && supply.for)),
    failed: count(({ failure, supply }) => failure || supply?.wrong),
    moving: all.some(({ running, supply }) => (running && running.state !== 'running' && !running.waiting) || (supply && (supply.waiting ? !supply.for : supply.state === 'starting'))),
    missing: all.some(({ of, supply }) => (supply ? !supply.waiting && ['stopped', 'missing'].includes(supply.state) : of!.missing.length > 0)),
  }
}

/** 有一個失敗就是失敗，不然看得出其他的在跑，看不出少了誰。 */
export function groupStatus(group: ProjectGroup, projects: Project[]): Status {
  const now = groupState(group, projects)
  if (now.failed > 0) return { tone: 'bad', text: t('{n}個啟動失敗', now.failed) }
  if (now.moving || now.waiting > 0) return { tone: 'moving', text: t('啟動中') }
  return group.open ? { tone: 'on', text: t('執行中') } : { tone: 'off', text: t('未執行') }
}
