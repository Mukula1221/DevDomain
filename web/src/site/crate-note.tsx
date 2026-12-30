import { Pencil } from 'lucide-react'
import { useState } from 'react'
import { useSubmit } from '../hooks'
import { api } from '../lib/api'
import { noteFor } from '../lib/bundles'
import { t } from '../lib/lang'
import type { Need } from '../lib/types'
import { useApp } from '../state'
import { NoteField } from '../ui/controls'
import { FormDialog, type MenuItem } from '../ui/overlay'

function NoteDialog({ need, title, text, onClose }: { need: Need; title: string; text: string; onClose: () => void }) {
  const { refresh, notify } = useApp()
  const { form, busy, errors, submit } = useSubmit()
  const [draft, setDraft] = useState(text)
  const save = () =>
    submit(async () => {
      await api.host.saveNote(need, draft)
      await refresh()
      notify(t('已儲存{name}', title))
      onClose()
    })
  return (
    <FormDialog title={t('{name}的說明', title)} submit={t('儲存')} form={form} busy={busy} errors={errors} onSubmit={() => void save()} onClose={onClose}>
      <div className="fields">
        <NoteField value={draft} error={errors.note} onChange={setDraft} />
      </div>
    </FormDialog>
  )
}

/** container 的說明，和「更多操作」裡的「編輯說明」。 */
export function useNote(need: Need | undefined, title: string) {
  const { state } = useApp()
  const [open, setOpen] = useState(false)
  const text = noteFor(state?.host.state?.notes, need)
  const items: MenuItem[] = need ? [{ label: t('編輯說明'), icon: <Pencil />, run: () => setOpen(true) }] : []
  return { text, items, dialog: open && need && <NoteDialog need={need} title={title} text={text} onClose={() => setOpen(false)} /> }
}
