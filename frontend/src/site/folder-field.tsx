import { FolderOpen } from 'lucide-react'
import type { ReactNode } from 'react'
import { api } from '../lib/api'
import { currentOS } from '../lib/browser'
import { t } from '../lib/lang'
import { useApp } from '../state'
import { Button, Field, Text } from '../ui/controls'

const windows = currentOS() === 'windows'

/** 照這台電腦的寫法舉例，path 是 shop/web 這種。 */
export const exampleFolder = (path: string) => (windows ? `C:\\work\\${path.replaceAll('/', '\\')}` : `/home/me/${path}`)

interface Props {
  label?: string
  value: string
  placeholder: string
  tip?: string
  error: string | undefined
  /** 從別的地方的按鈕過來填時，用這個名稱認。 */
  edit?: string
  onChange: (folder: string) => void
  /** 放在輸入框下面的。 */
  children?: ReactNode
}

/** 電腦上的一個資料夾。在 Windows 上可以跳出視窗選。 */
export function FolderField({ label = t('資料夾'), value, placeholder, tip, error, edit, onChange, children }: Props) {
  const { run, isBusy } = useApp()
  const pick = () =>
    run('pick', async () => {
      const folder = await api.host.pick()
      if (folder) onChange(folder)
    })
  return (
    <Field label={label} tip={tip} error={error}>
      {(p) => (
        <>
          <div className="row row-tight">
            <Text {...p} className="mono" data-edit={edit} value={value} placeholder={placeholder} autoCapitalize="none" onChange={onChange} />
            {windows && (
              <Button busy={isBusy('pick')} onClick={pick}>
                {!isBusy('pick') && <FolderOpen />}
                {t('選擇資料夾')}
              </Button>
            )}
          </div>
          {children}
        </>
      )}
    </Field>
  )
}
