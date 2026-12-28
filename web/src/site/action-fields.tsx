import { useEffect, useState } from 'react'
import { api } from '../lib/api'
import { actionLabels, redirectCodes, schemes } from '../lib/labels'
import type { FieldErrors } from '../lib/problems'
import { decodeServer, encodeServer, serverOptions } from '../lib/projects'
import type { Action } from '../lib/types'
import { useApp } from '../state'
import { Check, CodeInput, Field, NumberInput, Select, Text } from '../ui/controls'
import { TextList } from '../ui/lists'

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
  const { state } = useApp()
  const folders = useFolders(value.type === 'files')
  const err = (name: string) => errors[prefix + name]

  switch (value.type) {
    case 'project': {
      const projects = state?.host.state?.projects ?? []
      const chosen = value.project && encodeServer(value.project, value.server)
      const options = [['', '選一個專案'] as const, ...serverOptions(projects)]
      if (chosen && !options.some(([v]) => v === chosen)) options.push([chosen, state?.host.state ? '不在清單上的專案' : '現在看不到的專案'])
      return (
        <Field label={actionLabels.project} tip="切換分支時會跟著換，不用改 port。" error={err('project')}>
          {(p) => (
            <Select
              {...p}
              value={chosen}
              options={options}
              onChange={(v) => {
                const [project, server] = v ? decodeServer(v) : ['', '']
                onChange({ project, server })
              }}
            />
          )}
        </Field>
      )
    }
    case 'files': {
      const known = folders ?? []
      const options = [['', 'sites 最上層'] as const, ...known.map((f) => [f, f] as const)]
      if (value.folder && !known.includes(value.folder)) options.push([value.folder, folders ? `${value.folder}（找不到）` : value.folder])
      return (
        <>
          <Field label={actionLabels.folder} tip="把資料夾放進 DevDomain 的 sites 裡，這裡就選得到。" error={err('folder')}>
            {(p) => <Select {...p} value={value.folder} options={options} onChange={(folder) => onChange({ folder })} />}
          </Field>
          <div className="field field-wide">
            <Check checked={value.spa} label={actionLabels.spa} tip="React、Vue 這類單頁應用要打開。" onChange={(spa) => onChange({ spa })} />
            <Check checked={value.browse} label={actionLabels.browse} onChange={(browse) => onChange({ browse })} />
          </div>
        </>
      )
    }
    case 'redirect':
      return (
        <>
          <Field label={actionLabels.redirectTo} error={err('redirectTo')}>
            {(p) => <Text {...p} value={value.redirectTo} placeholder="https://shop.localhost" autoCapitalize="none" onChange={(redirectTo) => onChange({ redirectTo })} />}
          </Field>
          <Field label={actionLabels.redirectCode} error={err('redirectCode')}>
            {(p) => <Select {...p} value={`${value.redirectCode}`} options={redirectCodes} onChange={(v) => onChange({ redirectCode: Number(v) })} />}
          </Field>
          <div className="field field-wide">
            <Check checked={value.keepPath} label={actionLabels.keepPath} onChange={(keepPath) => onChange({ keepPath })} />
          </div>
        </>
      )
    case 'respond':
      return (
        <>
          <Field label={actionLabels.status} error={err('status')}>
            {(p) => <NumberInput {...p} min={200} max={599} value={value.status} onChange={(status) => onChange({ status })} />}
          </Field>
          <Field label={actionLabels.contentType} error={err('contentType')}>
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
          <Field label={actionLabels.body} wide error={err('body')}>
            {(p) => <CodeInput {...p} value={value.body} onChange={(body) => onChange({ body })} />}
          </Field>
        </>
      )
  }
  return (
    <>
      <Field label={actionLabels.targets} error={err('targets')}>
        {(p) => <TextList {...p} label={actionLabels.targets} placeholder="5173" add="再加一個目標" values={value.targets} onChange={(targets) => onChange({ targets })} />}
      </Field>
      <Field label={actionLabels.scheme} error={err('scheme')}>
        {(p) => <Select {...p} value={value.scheme} options={schemes} onChange={(scheme) => onChange({ scheme })} />}
      </Field>
    </>
  )
}
