import { useEffect, useState } from 'react'
import { createPortal } from 'react-dom'
import { api } from '../lib/api'
import { actionLabels, contentTypes, redirectCodes, schemes } from '../lib/labels'
import { t } from '../lib/lang'
import type { FieldErrors } from '../lib/problems'
import { decodeServer, encodeServer, serverOptions } from '../lib/projects'
import { hasFolder, isOnComputer } from '../lib/sites'
import { targetStatus } from '../lib/targets'
import type { Action, Site } from '../lib/types'
import { useApp } from '../state'
import { CheckField, CodeInput, Field, NumberInput, Select, Text } from '../ui/controls'
import { exampleFolder, FolderField } from './folder-field'
import { NewProjectDialog } from './new-project'
import { TargetList } from './target-list'

function useFolders(needed: boolean): string[] | null {
  const [folders, setFolders] = useState<string[] | null>(null)
  useEffect(() => {
    if (!needed) return
    api.folders().then(setFolders, () => setFolders([]))
  }, [needed])
  return folders
}

interface ContentTypeProps {
  value: string
  onChange: (value: string) => void
  id?: string
  'aria-invalid'?: true
  'aria-describedby'?: string
}

/** 常用的用選的，其他的自己填。 */
function ContentType({ value, onChange, ...rest }: ContentTypeProps) {
  // 記下自己填的，打到一半剛好跟常用的一樣時，格子才不會不見
  const [typed, setTyped] = useState<string>()
  const own = value === typed || !contentTypes().some(([type]) => type === value)
  const type = (text: string) => {
    setTyped(text)
    onChange(text)
  }
  const pick = (choice: string) => {
    if (choice === 'other') return type('')
    setTyped(undefined)
    onChange(choice)
  }
  return (
    <>
      <Select {...rest} value={own ? 'other' : value} options={contentTypes()} more={['other', t('其他')]} onChange={pick} />
      {own && <Text aria-label={t('其他內容類型')} placeholder="text/css" autoCapitalize="none" value={value} onChange={type} />}
    </>
  )
}

interface Props {
  value: Action
  /** 是哪一筆網域的。 */
  site: Pick<Site, 'id' | 'options'>
  prefix?: string
  errors: FieldErrors
  onChange: (part: Partial<Action>) => void
}

/** 收到請求之後要做什麼。整個網域和路徑規則用同一組欄位。 */
export function ActionFields({ value, site, prefix = '', errors, onChange }: Props) {
  const { state } = useApp()
  const folders = useFolders(hasFolder(value) && !state?.host.online)
  const [adding, setAdding] = useState(false)
  const err = (name: string) => errors[prefix + name]

  const folderField = (example: string) => {
    if (state?.host.online || isOnComputer(value.folder)) return <FolderField value={value.folder} placeholder={exampleFolder(example)} error={err('folder')} onChange={(folder) => onChange({ folder })} />
    const known = folders ?? []
    const options = [['', t('sites 最上層')] as const, ...known.map((f) => [f, f] as const)]
    if (value.folder && !known.includes(value.folder)) options.push([value.folder, folders ? t('{folder}（找不到）', value.folder) : value.folder])
    // 沒有背景程式可以讀電腦上的檔案，只能選 container 看得到的
    return (
      <Field label={actionLabels().folder} tip={t('將資料夾放入 DevDomain 的 sites 資料夾後，即可在此選擇。')} error={err('folder')}>
        {(p) => <Select {...p} value={value.folder} options={options} onChange={(folder) => onChange({ folder })} />}
      </Field>
    )
  }

  const targets = (tip: string, placeholder: string) => (
    <Field label={actionLabels().targets} tip={tip} error={err('targets')}>
      {(p) => <TargetList {...p} value={value} placeholder={placeholder} balance={site.options.balance} statusOf={(target) => (state!.reach[target] ? targetStatus(state!, site.id, value, target) : undefined)} onChange={onChange} />}
    </Field>
  )

  switch (value.type) {
    case 'project': {
      const projects = state?.host.state?.projects ?? []
      const chosen = value.project && encodeServer(value.project, value.server)
      const options = [['', t('選擇專案')] as const, ...serverOptions(projects)]
      if (chosen && !options.some(([v]) => v === chosen)) options.push([chosen, state?.host.state ? t('不在清單上的專案') : t('無法讀取的專案')])
      return (
        <>
          <Field label={actionLabels().project} tip={t('切換分支時自動更新，不需修改 port。')} error={err('project')}>
            {(p) => (
              <Select
                {...p}
                value={chosen}
                options={options}
                more={state?.host.online ? ['new', t('＋ 新增專案')] : undefined}
                onChange={(v) => {
                  if (v === 'new') return setAdding(true)
                  const [project, server] = v ? decodeServer(v) : ['', '']
                  onChange({ project, server })
                }}
              />
            )}
          </Field>
          {/* 表單裡面不能再放一個表單，所以放到外面 */}
          {adding && createPortal(<NewProjectDialog onClose={() => setAdding(false)} onAdded={({ project, server }) => onChange({ project, server })} />, document.body)}
        </>
      )
    }
    case 'files':
      return (
        <>
          {folderField('docs')}
          <CheckField checked={value.browse} label={actionLabels().browse} onChange={(browse) => onChange({ browse })} />
          <CheckField checked={value.spa} label={actionLabels().spa} tip={t('適用於 React、Vue 等單頁應用。')} onChange={(spa) => onChange({ spa })} />
        </>
      )
    case 'php':
      return (
        <>
          {targets(t('PHP-FPM 的 port，通常是 9000。'), '9000')}
          {folderField('shop/public')}
          <Field label={actionLabels().phpRoot} tip={t('PHP 在 container 中執行時，請填寫 container 內的路徑。')} error={err('phpRoot')}>
            {(p) => <Text {...p} value={value.phpRoot} placeholder={t('與資料夾相同，或 {folder}', '/var/www/html')} autoCapitalize="none" onChange={(phpRoot) => onChange({ phpRoot })} />}
          </Field>
        </>
      )
    case 'redirect':
      return (
        <>
          <Field label={actionLabels().redirectTo} error={err('redirectTo')}>
            {(p) => <Text {...p} value={value.redirectTo} placeholder="https://shop.localhost" autoCapitalize="none" onChange={(redirectTo) => onChange({ redirectTo })} />}
          </Field>
          <Field label={actionLabels().redirectCode} error={err('redirectCode')}>
            {(p) => <Select {...p} value={`${value.redirectCode}`} options={redirectCodes()} onChange={(v) => onChange({ redirectCode: Number(v) })} />}
          </Field>
          <CheckField checked={value.keepPath} label={actionLabels().keepPath} onChange={(keepPath) => onChange({ keepPath })} />
        </>
      )
    case 'respond':
      return (
        <>
          <Field label={actionLabels().status} error={err('status')}>
            {(p) => <NumberInput {...p} min={200} max={599} value={value.status} onChange={(status) => onChange({ status })} />}
          </Field>
          <Field label={actionLabels().contentType} error={err('contentType')}>
            {(p) => <ContentType {...p} value={value.contentType} onChange={(contentType) => onChange({ contentType })} />}
          </Field>
          <Field label={actionLabels().body} error={err('body')}>
            {(p) => <CodeInput {...p} value={value.body} onChange={(body) => onChange({ body })} />}
          </Field>
        </>
      )
  }
  return (
    <>
      {targets(t('本機 port，或其他主機的位址。'), '5173')}
      <Field label={actionLabels().scheme} tip={t('伺服器本身使用 https 時才需變更。')} error={err('scheme')}>
        {(p) => <Select {...p} value={value.scheme} options={schemes()} onChange={(scheme) => onChange({ scheme })} />}
      </Field>
    </>
  )
}
