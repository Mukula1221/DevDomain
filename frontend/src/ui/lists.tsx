import { Plus, Trash2 } from 'lucide-react'
import { headerOps } from '../lib/labels'
import { t } from '../lib/lang'
import type { HeaderPair, HeaderRule } from '../lib/types'
import { Button, Field, IconButton, Select, Text } from './controls'

interface TextListProps {
  id: string
  label: string
  values: string[]
  placeholder: string
  add: string
  onChange: (values: string[]) => void
  'aria-invalid'?: true
  'aria-describedby'?: string
}

/** 可以填一個以上的欄位，例如網域和目標。至少會留一格。 */
export function TextList({ id, label, values, placeholder, add, onChange, ...aria }: TextListProps) {
  const rows = values.length > 0 ? values : ['']
  const set = (i: number, v: string) => onChange(rows.map((old, j) => (j === i ? v : old)))
  return (
    <div className="stack">
      {rows.map((v, i) => (
        <div className="row row-tight" key={i}>
          <Text id={i === 0 ? id : undefined} aria-label={i === 0 ? undefined : `${label} ${i + 1}`} value={v} placeholder={i === 0 ? placeholder : ''} autoCapitalize="none" onChange={(next) => set(i, next)} {...aria} />
          {rows.length > 1 && (
            <IconButton label={t('移除{label} {number}', label, i + 1)} onClick={() => onChange(rows.filter((_, j) => j !== i))}>
              <Trash2 />
            </IconButton>
          )}
        </div>
      ))}
      <Button tone="quiet" className="add" onClick={() => onChange([...rows, ''])}>
        <Plus />
        {add}
      </Button>
    </div>
  )
}

export function HeaderList({ label, values, errors, onChange }: { label: string; values: HeaderRule[]; errors: (i: number, part: string) => string | undefined; onChange: (values: HeaderRule[]) => void }) {
  const set = (i: number, part: Partial<HeaderRule>) => onChange(values.map((old, j) => (j === i ? { ...old, ...part } : old)))
  return (
    <Field label={label}>
      <div className="stack">
        {values.map((h, i) => (
          <div key={i}>
            <div className="row row-tight header-row">
              <Select aria-label={t('動作')} value={h.op} options={headerOps()} onChange={(op) => set(i, { op })} />
              <Text aria-label={t('標頭名稱')} placeholder="X-Debug" value={h.name} aria-invalid={errors(i, 'name') ? true : undefined} onChange={(name) => set(i, { name })} />
              {h.op !== 'remove' && <Text aria-label={t('標頭內容')} value={h.value} aria-invalid={errors(i, 'value') ? true : undefined} onChange={(value) => set(i, { value })} />}
              <IconButton label={t('移除第{number}個標頭', i + 1)} onClick={() => onChange(values.filter((_, j) => j !== i))}>
                <Trash2 />
              </IconButton>
            </div>
            {(errors(i, 'name') || errors(i, 'value')) && <p className="error">{errors(i, 'name') ?? errors(i, 'value')}</p>}
          </div>
        ))}
        <Button tone="quiet" className="add" onClick={() => onChange([...values, { op: 'set', name: '', value: '' }])}>
          <Plus />
          {t('新增標頭')}
        </Button>
      </div>
    </Field>
  )
}

/** 一行一個標頭，只有名稱和內容。 */
export function HeaderPairs<T extends HeaderPair>({ values, errors, make, onChange }: { values: T[]; errors: (i: number, part: string) => string | undefined; make: () => T; onChange: (values: T[]) => void }) {
  const set = (i: number, part: Partial<HeaderPair>) => onChange(values.map((old, j) => (j === i ? { ...old, ...part } : old)))
  return (
    <div className="stack">
      {values.map((h, i) => {
        const error = errors(i, 'name') ?? errors(i, 'value')
        return (
          <div key={i}>
            <div className="row row-tight header-row">
              <Text aria-label={t('標頭名稱')} placeholder="X-Debug" value={h.name} aria-invalid={errors(i, 'name') ? true : undefined} onChange={(name) => set(i, { name })} />
              <Text aria-label={t('標頭內容')} value={h.value} aria-invalid={errors(i, 'value') ? true : undefined} onChange={(value) => set(i, { value })} />
              <IconButton label={t('移除第{number}個標頭', i + 1)} onClick={() => onChange(values.filter((_, j) => j !== i))}>
                <Trash2 />
              </IconButton>
            </div>
            {error && <p className="error">{error}</p>}
          </div>
        )
      })}
      <Button tone="quiet" className="add" onClick={() => onChange([...values, make()])}>
        <Plus />
        {t('新增標頭')}
      </Button>
    </div>
  )
}
