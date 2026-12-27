import { useEffect, useState } from 'react'
import { api } from '../lib/api'
import type { FieldErrors } from '../lib/problems'
import type { Action, ActionType } from '../lib/types'
import { Check, CodeInput, Field, NumberInput, Select, Text } from '../ui/controls'
import { TextList } from '../ui/lists'

export const typeNames: readonly (readonly [ActionType, string])[] = [
  ['proxy', '開發 server'],
  ['files', '資料夾網站'],
  ['redirect', '轉址'],
  ['respond', '固定回應'],
]

const schemes = [
  ['http', 'http'],
  ['https', 'https'],
  ['h2c', 'h2c（gRPC）'],
] as const

const codes = [
  ['302', '暫時（302）'],
  ['301', '永久（301）'],
  ['307', '暫時，保留方法（307）'],
  ['308', '永久，保留方法（308）'],
] as const

function useFolders(needed: boolean): string[] | null {
  const [folders, setFolders] = useState<string[] | null>(null)
  useEffect(() => {
    if (!needed) return
    api.folders().then(setFolders, () => setFolders([]))
  }, [needed])
  return folders
}

interface Props {
  value: Action
  prefix?: string
  errors: FieldErrors
  onChange: (part: Partial<Action>) => void
}

/** 收到請求之後要做什麼。整個網域和路徑規則用同一組欄位。 */
export function ActionFields({ value, prefix = '', errors, onChange }: Props) {
  const folders = useFolders(value.type === 'files')
  const err = (name: string) => errors[prefix + name]

  if (value.type === 'files') {
    const known = folders ?? []
    const choices = [['', 'sites 最上層'] as const, ...known.map((f) => [f, f] as const)]
    if (value.folder && !known.includes(value.folder)) choices.push([value.folder, folders ? `${value.folder}（找不到）` : value.folder])
    return (
      <>
        <Field label="資料夾" tip="把資料夾放進 DevDomain 的 sites 裡，這裡就選得到。" error={err('folder')}>
          {(p) => <Select {...p} value={value.folder} options={choices} onChange={(folder) => onChange({ folder })} />}
        </Field>
        <div className="field field-wide">
          <Check checked={value.spa} label="找不到檔案時改給 index.html" tip="React、Vue 這類單頁應用要打開。" onChange={(spa) => onChange({ spa })} />
          <Check checked={value.browse} label="沒有 index.html 時列出檔案" onChange={(browse) => onChange({ browse })} />
        </div>
      </>
    )
  }

  if (value.type === 'redirect') {
    return (
      <>
        <Field label="轉去哪裡" error={err('redirectTo')}>
          {(p) => <Text {...p} value={value.redirectTo} placeholder="https://shop.localhost" autoCapitalize="none" onChange={(redirectTo) => onChange({ redirectTo })} />}
        </Field>
        <Field label="轉址方式" error={err('redirectCode')}>
          {(p) => <Select {...p} value={String(value.redirectCode)} options={codes} onChange={(v) => onChange({ redirectCode: Number(v) })} />}
        </Field>
        <div className="field field-wide">
          <Check checked={value.keepPath} label="保留後面的路徑" onChange={(keepPath) => onChange({ keepPath })} />
        </div>
      </>
    )
  }

  if (value.type === 'respond') {
    return (
      <>
        <Field label="狀態碼" error={err('status')}>
          {(p) => <NumberInput {...p} min={200} max={599} value={value.status} onChange={(status) => onChange({ status })} />}
        </Field>
        <Field label="內容類型" error={err('contentType')}>
          {(p) => (
            <>
              <Text {...p} list="content-types" value={value.contentType} onChange={(contentType) => onChange({ contentType })} />
              <datalist id="content-types">
                <option value="text/plain; charset=utf-8" />
                <option value="text/html; charset=utf-8" />
                <option value="application/json" />
              </datalist>
            </>
          )}
        </Field>
        <Field label="內容" wide error={err('body')}>
          {(p) => <CodeInput {...p} value={value.body} onChange={(body) => onChange({ body })} />}
        </Field>
      </>
    )
  }

  return (
    <>
      <Field label="目標" error={err('targets')}>
        {(p) => <TextList {...p} label="目標" placeholder="localhost:5173" add="再加一個目標" values={value.targets} onChange={(targets) => onChange({ targets })} />}
      </Field>
      <Field label="目標的協定" error={err('scheme')}>
        {(p) => <Select {...p} value={value.scheme} options={schemes} onChange={(scheme) => onChange({ scheme })} />}
      </Field>
    </>
  )
}
