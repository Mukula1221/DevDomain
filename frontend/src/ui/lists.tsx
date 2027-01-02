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
  return (
    <Field label={label}>
      <HeaderPairs ops values={values} errors={errors} make={() => ({ op: 'set', name: '', value: '' })} onChange={onChange} />
    </Field>
  )
}

/** 一行一個標頭。ops 為真時多一個動作選單，選「移除」就不填內容。 */
export function HeaderPairs<T extends HeaderPair & { op?: HeaderRule['op'] }>({ values, errors, make, onChange, ops }: { values: T[]; errors: (i: number, part: string) => string | undefined; make: () => T; onChange: (values: T[]) => void; ops?: boolean }) {
  const set = (i: number, part: Partial<T>) => onChange(values.map((old, j) => (j === i ? { ...old, ...part } : old)))
  return (
    <div className="stack">
      {values.map((h, i) => {
        const error = errors(i, 'name') ?? errors(i, 'value')
        return (
          <div key={i}>
            <div className="row row-tight header-row">
              {ops && <Select aria-label={t('動作')} value={h.op ?? 'set'} options={headerOps()} onChange={(op) => set(i, { op } as Partial<T>)} />}
              <Text aria-label={t('標頭名稱')} placeholder="X-Debug" value={h.name} aria-invalid={errors(i, 'name') ? true : undefined} onChange={(name) => set(i, { name } as Partial<T>)} />
              {h.op !== 'remove' && <Text aria-label={t('標頭內容')} value={h.value} aria-invalid={errors(i, 'value') ? true : undefined} onChange={(value) => set(i, { value } as Partial<T>)} />}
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
