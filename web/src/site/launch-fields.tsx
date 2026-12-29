import { type ReactNode, useEffect, useState } from 'react'
import { api } from '../lib/api'
import { currentOS } from '../lib/browser'
import { t } from '../lib/lang'
import type { Launch } from '../lib/launch'
import { messageOf } from '../lib/problems'
import type { Proposal } from '../lib/types'
import { Button, CodeInput, Field, NumberInput, Text } from '../ui/controls'
import { exampleFolder, FolderField } from './folder-field'

interface Look {
  folder: string
  found: Proposal | null
  error: string
}

const windows = currentOS() === 'windows'
const nothing: Look = { folder: '', found: null, error: '' }

/** 資料夾是哪個專案、猜得出怎麼啟動嗎。打字停下來才問。 */
export function useLook(text: string): Look {
  const folder = text.trim()
  const [got, setGot] = useState(nothing)
  useEffect(() => {
    if (!folder) return
    let stale = false
    const answer = (look: Partial<Look>) => stale || setGot({ ...nothing, folder, ...look })
    const timer = window.setTimeout(() => {
      api.host.inspect(folder).then(
        (found) => answer({ found }),
        (e) => answer({ error: messageOf(e) }),
      )
    }, 500)
    return () => {
      stale = true
      window.clearTimeout(timer)
    }
  }, [folder])
  return folder && got.folder === folder ? got : nothing
}

interface Props {
  value: Launch
  look: Look
  errors: { [name in keyof Launch]?: string | undefined }
  /** 不一定要填的，選好資料夾才問啟動指令。 */
  optional?: boolean
  onChange: (part: Partial<Launch>) => void
}

/** 要從 DevDomain 啟動的是哪個資料夾、用什麼指令。新增專案和只填了 port 的網域用同一組。環境變數這些在專案的設定。 */
export function LaunchFields({ value, look, errors, optional, onChange }: Props) {
  const inside = look.found?.inside ?? []
  const chosen = value.folder.trim() !== ''
  return (
    <>
      <FolderField label={optional ? t('伺服器的資料夾') : undefined} value={value.folder} placeholder={exampleFolder('shop/web')} tip={optional ? t('選好就能從 DevDomain 啟動。') : undefined} error={(chosen ? look.error : errors.folder) || undefined} edit="folder" onChange={(folder) => onChange({ folder })}>
        {inside.length > 0 && (
          <div className="suggest">
            <p>{t('裡面可以啟動的：')}</p>
            {inside.map((folder) => (
              <Button key={folder} className="btn-small" title={folder} onClick={() => onChange({ folder })}>
                {folder.split(/[\\/]/).at(-1)}
              </Button>
            ))}
          </div>
        )}
      </FolderField>
      {(chosen || !optional) && <CommandField value={value.command} guess={look.found?.command} error={errors.command} onChange={(command) => onChange({ command })} />}
    </>
  )
}

interface OneProps<T> {
  value: T
  error: string | undefined
  onChange: (value: T) => void
  /** 跟這一格有關的勾選框，放在下面。 */
  children?: ReactNode
}

export const PortField = ({ value, error, onChange, children }: OneProps<number>) => (
  <Field label={t('平常的 port')} tip={t('別的專案連過來用的，換分支也不會變。')} error={error}>
    {(p) => (
      <>
        <NumberInput {...p} min={1} max={65535} value={value} onChange={onChange} />
        {children}
      </>
    )}
  </Field>
)

export const CommandField = ({ value, guess, error, onChange, children }: OneProps<string> & { guess: string | undefined }) => (
  <Field label={t('啟動指令')} tip={t('port 會自動帶進去，要自己放就寫{port}。', '{port}')} error={error}>
    {(p) => (
      <>
        <Text {...p} className="mono" data-edit={value || guess ? undefined : 'command'} value={value} placeholder={guess || 'python app.py --port {port}'} onChange={onChange} />
        {children}
      </>
    )}
  </Field>
)

export const EnvField = ({ value, error, onChange }: OneProps<string>) => (
  <Field label={t('環境變數')} tip={t('一行一個。會存成文字檔，不要放密碼。')} error={error}>
    {(p) => <CodeInput {...p} least={2} value={value} placeholder={windows ? 'JAVA_HOME=C:\\jdk-21\nPATH=C:\\jdk-21\\bin;%PATH%' : 'JAVA_HOME=/opt/jdk-21\nPATH=/opt/jdk-21/bin:$PATH'} onChange={onChange} />}
  </Field>
)
