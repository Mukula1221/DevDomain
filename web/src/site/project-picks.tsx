import { useState } from 'react'
import { t } from '../lib/lang'
import type { Project } from '../lib/types'
import { useApp } from '../state'
import { Check, SearchBox } from '../ui/controls'

interface PicksProps {
  projects: Project[]
  chosen: string[]
  onChange: (chosen: string[]) => void
}

/** 勾選專案。專案多的時候上面有搜尋。 */
export function ProjectPicks({ projects, chosen, onChange }: PicksProps) {
  const from = useApp().state?.host.state?.settings.searchFrom ?? 0
  const [query, setQuery] = useState('')
  const words = query.trim().toLowerCase()
  const shown = projects.filter((p) => `${p.name} ${p.folder}`.toLowerCase().includes(words))
  return (
    <>
      {projects.length > from && <SearchBox label={t('搜尋專案')} value={query} onChange={setQuery} />}
      <div className="checks files">
        {shown.map((p) => (
          <Check key={p.id} checked={chosen.includes(p.id)} label={p.name} hint={p.folder} onChange={(on) => onChange(on ? [...chosen, p.id] : chosen.filter((id) => id !== p.id))} />
        ))}
      </div>
      {shown.length === 0 && <p className="fine">{t('沒有符合「{what}」的結果。', query.trim())}</p>}
    </>
  )
}
