import { ArrowDown, ArrowRight, ArrowUp, GripVertical, Play, Repeat } from 'lucide-react'
import { type DragEvent, useEffect, useRef, useState } from 'react'
import { useDraft, useSubmit } from '../hooks'
import { api } from '../lib/api'
import { bundlesOf } from '../lib/bundles'
import { crateKey } from '../lib/crates'
import { t } from '../lib/lang'
import { chosenTo, keyOf, move, needsIn, rowsOf, savedOf, type StepRow, stepsOf, suppliesTo } from '../lib/project-groups'
import type { ProjectGroup, SavedGroup } from '../lib/types'
import { navigate } from '../router'
import { useApp } from '../state'
import { IconButton, NoteField, TextField } from '../ui/controls'
import { Form } from '../ui/page'
import { CratePicks } from './crate-picks'
import { useCrates } from './crates'
import { ProjectPicks } from './project-picks'

/** 一步一格，拖拉或按「上移」「下移」改順序。最後面的虛線框一直都在，開始拖拉時版面才不會變。 */
export function Steps({ rows, onChange }: { rows: StepRow[]; onChange: (rows: StepRow[]) => void }) {
  const [dragged, setDragged] = useState(-1)
  const [over, setOver] = useState(0)
  const steps = stepsOf(rows)
  const drop = (step: number) => ({
    'data-over': (dragged >= 0 && over === step) || undefined,
    onDragOver: (e: DragEvent) => {
      if (dragged < 0) return
      e.preventDefault()
      setOver(step)
    },
    onDrop: (e: DragEvent) => {
      e.preventDefault()
      onChange(move(rows, dragged, step))
      setDragged(-1)
    },
  })
  return (
    <ol className="order">
      {steps.map((step, i) => (
        <li key={i} {...drop(i + 1)}>
          <h3>{t('第{n}步', i + 1)}</h3>
          <ul>
            {step.map((row) => {
              const at = rows.indexOf(row)
              const alone = step.length === 1
              return (
                <li key={keyOf(row)} draggable onDragStart={(e) => ((e.dataTransfer.effectAllowed = 'move'), setDragged(at), setOver(i + 1))} onDragEnd={() => setDragged(-1)}>
                  <GripVertical aria-hidden="true" />
                  <span>{row.title}</span>
                  <IconButton label={t('上移{name}', row.title)} disabled={i === 0 && alone} onClick={() => onChange(move(rows, at, i))}>
                    <ArrowUp />
                  </IconButton>
                  <IconButton label={t('下移{name}', row.title)} disabled={i === steps.length - 1 && alone} onClick={() => onChange(move(rows, at, i + 2))}>
                    <ArrowDown />
                  </IconButton>
                </li>
              )
            })}
          </ul>
        </li>
      ))}
      <li className="next" {...drop(steps.length + 1)}>
        {steps.length > 0 ? t('拖曳到這裡，新增第{step}步', steps.length + 1) : t('請先勾選要啟動的項目')}
      </li>
    </ol>
  )
}

interface FormProps {
  /** 沒有就是新增。 */
  group?: ProjectGroup
  /** 新增時先勾選的專案。 */
  first?: string[]
  /** 從哪個專案的設定過來的。新增之後，啟動那個專案就會一起啟動整個群組。 */
  from?: string
  /** 新增時先勾選的 container，跟「Containers」頁網址的 find 一樣。 */
  container?: string
}

type Draft = Pick<SavedGroup, 'name' | 'note' | 'members' | 'containers'>

/** 名稱、有哪些專案和 container、誰先誰後。新增和修改用同一份。 */
export function GroupForm({ group, first = [], from, container }: FormProps) {
  const { state, refresh, notify } = useApp()
  const projects = state?.host.state?.projects ?? []
  const [blank] = useState((): Draft => ({ name: '', note: '', ...savedOf(chosenTo([], first, projects)) }))
  const { draft, dirty, set, stored, discard } = useDraft(group ? { name: group.name, note: group.note, ...savedOf(rowsOf(group, projects)) } : blank)
  const { found, wrong, look } = useCrates()
  const rows = rowsOf(draft, projects)
  const filled = { id: group?.id ?? '', name: draft.name, note: draft.note, ...savedOf(rows) }
  const { form, busy, errors, submit, clear } = useSubmit([filled.id], { value: draft, ask: () => [api.host.check('group', filled)] })
  const change = (next: StepRow[]) => set(savedOf(next))
  const placed = useRef(false)
  useEffect(() => { // 要等清單讀好，才知道是哪一個
    if (!container || !found || placed.current) return
    placed.current = true
    const need = bundlesOf(found.containers, found.stacks).flatMap((b) => [...(b.whole ? [b.whole] : []), ...b.crates]).find((n) => crateKey(n) === container)
    if (need) change(suppliesTo(rows, [need]))
  }, [container, found])
  const save = () =>
    submit(async () => {
      const { id } = await api.host.saveGroup(filled)
      const joining = projects.find((p) => p.id === from)
      if (joining) await api.host.save({ ...joining, group: id })
      await stored(refresh)
      notify(t('已儲存{name}', draft.name.trim()))
      if (!group) navigate(`/group/${id}`, { replace: true, discard: true })
    })
  return (
    <Form form={form} dirty={dirty} adding={!group} busy={busy} errors={errors} onSubmit={() => void save()} onDiscard={() => (clear(), group ? discard() : navigate('/', { discard: true }))}>
      <ul className="points">
        <li>
          <Play />
          {t('按一次，全部啟動。')}
        </li>
        <li>
          <ArrowRight />
          {t('前一步就緒，才啟動下一步。')}
        </li>
        <li>
          <Repeat />
          {t('停止時，其他群組使用中的會保留。')}
        </li>
      </ul>
      <section>
        <div className="fields">
          <TextField wide label={t('名稱')} error={errors.name} value={draft.name} onChange={(name) => set({ name })} />
          <NoteField value={draft.note} error={errors.note} onChange={(note) => set({ note })} />
        </div>
      </section>
      <div className="group-form">
        <section>
          <h2>{t('專案｜標題，好幾個')}</h2>
          <ProjectPicks projects={projects} chosen={[...new Set(rows.flatMap((r) => r.need ? [] : r.project))]} onChange={(chosen) => change(chosenTo(rows, chosen, projects))} />
          {errors.members && (
            <p className="error" role="alert">
              {errors.members}
            </p>
          )}
          <h2>{t('container｜標題，好幾個')}</h2>
          <CratePicks found={found} wrong={wrong} chosen={needsIn(rows)} onChange={(chosen) => change(suppliesTo(rows, chosen))} onWake={look} />
          {errors.containers && (
            <p className="error" role="alert">
              {errors.containers}
            </p>
          )}
        </section>
        <section>
          <h2>{t('啟動順序')}</h2>
          <Steps rows={rows} onChange={change} />
        </section>
      </div>
    </Form>
  )
}
