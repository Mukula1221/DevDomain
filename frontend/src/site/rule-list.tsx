import { Pencil, Plus, Trash2 } from 'lucide-react'
import { type ReactNode, useId, useState } from 'react'
import { createPortal } from 'react-dom'
import { t } from '../lib/lang'
import type { FieldErrors } from '../lib/problems'
import { Button, IconButton } from '../ui/controls'
import { Dialog } from '../ui/overlay'

interface RuleListProps<T> {
  title: string
  tip: string
  values: T[]
  /** 每一欄的名稱，和一條規則在那一欄寫什麼。 */
  columns: readonly (readonly [title: string, cell: (rule: T) => ReactNode])[]
  /** 怎麼稱呼一條規則，給看不到畫面的人聽。 */
  nameOf: (rule: T) => string
  /** 新增時一開始的內容。 */
  fresh: () => T
  /** 必填的填好了沒有。 */
  isReady: (rule: T) => boolean
  /** 對話框的標題，新增和編輯。 */
  titles: readonly [add: string, edit: string]
  wide?: boolean
  /** 欄位的名稱，錯誤會寫成 options.mocks[0].path 這樣。 */
  field: string
  errors: FieldErrors
  /** 對話框裡的欄位。error 是某一格有什麼要改的。 */
  edit: (rule: T, change: (part: Partial<T>) => void, error: (name: string) => string | undefined) => ReactNode
  onChange: (rules: T[]) => void
}

/** 好幾條規則的清單：假回應、取代文字和自訂錯誤頁。這裡只看摘要，要改的時候才打開。改完跟其他設定一起儲存。 */
export function RuleList<T extends { off: boolean }>({ title, tip, values, columns, nameOf, fresh, isReady, titles, wide, field, errors, edit, onChange }: RuleListProps<T>) {
  const [editing, setEditing] = useState<{ at: number; rule: T }>()
  const id = useId()
  const errorsOf = (i: number) => Object.entries(errors).filter(([name]) => name.startsWith(`options.${field}[${i}].`))
  const done = () => {
    const { at, rule } = editing!
    onChange(at < values.length ? values.map((old, i) => (i === at ? rule : old)) : [...values, rule])
    setEditing(undefined)
  }
  return (
    <section className="rules" aria-labelledby={id}>
      <header>
        <div>
          <h3 id={id}>{title}</h3>
          <small>{tip}</small>
        </div>
        <Button className="btn-small" aria-label={titles[0]} onClick={() => setEditing({ at: values.length, rule: fresh() })}>
          <Plus />
          {t('新增')}
        </Button>
      </header>
      {values.length > 0 && (
        <div className="scroll">
          <table>
            <thead>
              <tr>
                <th>{t('啟用')}</th>
                {columns.map(([name]) => (
                  <th key={name}>{name}</th>
                ))}
                <th>
                  <span className="sr-only">{t('動作')}</span>
                </th>
              </tr>
            </thead>
            <tbody>
              {values.map((rule, i) => {
                const name = nameOf(rule)
                const wrong = errorsOf(i)[0]?.[1]
                return (
                  <tr key={i} data-off={rule.off || undefined}>
                    <td>
                      <input type="checkbox" checked={!rule.off} aria-label={t('啟用{name}', name)} aria-invalid={wrong ? true : undefined} onChange={(e) => onChange(values.map((old, j) => (j === i ? { ...old, off: !e.target.checked } : old)))} />
                    </td>
                    {columns.map(([title, cell], n) => (
                      <td key={title}>
                        {cell(rule)}
                        {n === 0 && wrong && <p className="error">{wrong}</p>}
                      </td>
                    ))}
                    <td>
                      <IconButton label={t('編輯{name}', name)} onClick={() => setEditing({ at: i, rule })}>
                        <Pencil />
                      </IconButton>
                      <IconButton label={t('刪除{name}', name)} onClick={() => onChange(values.filter((_, j) => j !== i))}>
                        <Trash2 />
                      </IconButton>
                    </td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        </div>
      )}
      {/* 在表單裡面按 Enter 會把整個網域存起來，所以放到外面 */}
      {editing &&
        createPortal(
          <Dialog
            title={titles[editing.at < values.length ? 1 : 0]}
            wide={wide}
            onClose={() => setEditing(undefined)}
            footer={
              <>
                <Button onClick={() => setEditing(undefined)}>{t('取消')}</Button>
                <Button tone="fill" disabled={!isReady(editing.rule)} onClick={done}>
                  {t('完成')}
                </Button>
              </>
            }
          >
            {edit(
              editing.rule,
              (part) => setEditing((old) => old && { ...old, rule: { ...old.rule, ...part } }),
              (name) => (editing.at < values.length ? errors[`options.${field}[${editing.at}].${name}`] : undefined),
            )}
          </Dialog>,
          document.body,
        )}
    </section>
  )
}
