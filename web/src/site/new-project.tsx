import { useState } from 'react'
import { useSubmit } from '../hooks'
import { api } from '../lib/api'
import { t } from '../lib/lang'
import { noLaunch } from '../lib/launch'
import type { Added } from '../lib/types'
import { useApp } from '../state'
import { FormDialog } from '../ui/overlay'
import { LaunchFields, useLook } from './launch-fields'

/** 網域填到一半時新增專案，加好就用它。網址由正在填的那一頁決定，這裡不問。 */
export function NewProjectDialog({ onClose, onAdded }: { onClose: () => void; onAdded: (added: Added) => void }) {
  const { refresh } = useApp()
  const { form, busy, errors, submit } = useSubmit()
  const [draft, setDraft] = useState(noLaunch)
  const look = useLook(draft.folder)
  const { found } = look
  const add = () =>
    submit(async () => {
      const added = await api.host.add({ ...draft, port: 0 })
      await refresh() // 清單上要先有，才選得到
      onAdded(added)
      onClose()
    })
  return (
    <FormDialog title={t('新增專案')} submit={found?.known ? t('套用') : t('新增並套用')} form={form} busy={busy} errors={errors} onSubmit={() => void add()} onClose={onClose}>
      <div className="fields">
        <LaunchFields value={draft} look={look} errors={errors} onChange={(part) => setDraft((old) => ({ ...old, ...part }))} />
      </div>
      {found?.project && <p>{found.known ? t('已經在清單上，可以直接套用。') : t('會加進{name}這個專案。', found.name)}</p>}
    </FormDialog>
  )
}
