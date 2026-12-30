import { Plus } from 'lucide-react'
import { useState } from 'react'
import { useSubmit } from '../hooks'
import { api } from '../lib/api'
import { groupsWith } from '../lib/bundles'
import { crateKey } from '../lib/crates'
import { t } from '../lib/lang'
import { needsIn, rowsOf, savedOf, summary, suppliesTo, withNeed } from '../lib/project-groups'
import type { Need, Project, ProjectGroup } from '../lib/types'
import { navigate } from '../router'
import { useApp } from '../state'
import { Button, Check } from '../ui/controls'
import { FormDialog, type MenuItem } from '../ui/overlay'

/** 新增一個群組，先放進這一項。 */
const newGroup = (need: Need) => navigate(`/new?${new URLSearchParams({ kind: 'group', container: crateKey(need) })}`)

/** chosen 是要有這一項的群組。沒有變的不用存。 */
export async function saveGroupsWith(need: Need, groups: ProjectGroup[], chosen: string[], projects: Project[]) {
  const before = groupsWith(need, groups).map((g) => g.id)
  for (const g of groups) {
    const on = chosen.includes(g.id)
    if (on === before.includes(g.id)) continue
    const rows = rowsOf(g, projects)
    await api.host.saveGroup({ id: g.id, name: g.name, note: g.note, ...savedOf(suppliesTo(rows, withNeed(needsIn(rows), need, on))) })
  }
}

/** 選要放進哪些群組。 */
function AddDialog({ need, title, onClose }: { need: Need; title: string; onClose: () => void }) {
  const { state, refresh, notify } = useApp()
  const { groups = [], projects = [] } = state?.host.state ?? {}
  const [chosen, setChosen] = useState(() => groupsWith(need, groups).map((g) => g.id))
  const { form, busy, errors, submit } = useSubmit(groups.map((g) => g.id))
  const save = () =>
    submit(async () => {
      await saveGroupsWith(need, groups, chosen, projects)
      await refresh()
      notify(t('已儲存{name}', title))
      onClose()
    })
  return (
    <FormDialog title={t('將{name}加到群組', title)} submit={t('儲存')} form={form} busy={busy} errors={{ ...errors, other: errors.other ?? errors.containers ?? errors.members ?? '' }} onSubmit={() => void save()} onClose={onClose}>
      <div className="checks files">
        {groups.map((g) => (
          <Check key={g.id} checked={chosen.includes(g.id)} label={g.name} hint={summary(g, projects)} onChange={(on) => setChosen(on ? [...chosen, g.id] : chosen.filter((id) => id !== g.id))} />
        ))}
      </div>
      <Button tone="quiet" className="add" onClick={() => newGroup(need)}>
        <Plus />
        {t('新增群組')}
      </Button>
    </FormDialog>
  )
}

/** 「更多操作」裡的項目，和按了之後打開的視窗。還沒有群組時直接新增一個。 */
export function useAdd(need: Need | undefined, title: string) {
  const { state } = useApp()
  const [open, setOpen] = useState(false)
  const ask = () => ((state?.host.state?.groups ?? []).length > 0 ? setOpen(true) : newGroup(need!))
  const items: MenuItem[] = need ? [{ label: t('加到群組'), icon: <Plus />, run: ask }] : []
  return { items, ask, dialog: open && need && <AddDialog need={need} title={title} onClose={() => setOpen(false)} /> }
}
