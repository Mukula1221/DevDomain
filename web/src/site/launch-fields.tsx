import { FolderOpen } from 'lucide-react'
import { useEffect, useState } from 'react'
import { api } from '../lib/api'
import { currentOS } from '../lib/browser'
import type { Launch } from '../lib/launch'
import { messageOf } from '../lib/problems'
import type { Proposal } from '../lib/types'
import { useApp } from '../state'
import { Button, CodeInput, Field, NumberInput, Text } from '../ui/controls'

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
  const { run, isBusy } = useApp()
  const inside = look.found?.inside ?? []
  const chosen = value.folder.trim() !== ''
  const pick = () =>
    run('pick', async () => {
      const folder = await api.host.pick()
      if (folder) onChange({ folder })
    })
  return (
    <div className="fields">
      <Field label="資料夾" tip={optional ? '選好就能從 DevDomain 啟動。' : undefined} wide error={(chosen ? look.error : errors.folder) || undefined}>
        {(p) => (
          <div className="row row-tight">
            <Text {...p} className="mono" data-edit="folder" value={value.folder} placeholder={windows ? 'C:\\work\\shop\\web' : '/home/me/shop/web'} onChange={(folder) => onChange({ folder })} />
            {windows && (
              <Button busy={isBusy('pick')} onClick={pick}>
                <FolderOpen />
                選資料夾
              </Button>
            )}
          </div>
        )}
      </Field>
      {inside.length > 0 && (
        <div className="field field-wide suggest">
          <p>裡面可以啟動的：</p>
          {inside.map((folder) => (
            <Button key={folder} className="btn-small" title={folder} onClick={() => onChange({ folder })}>
              {folder.split(/[\\/]/).at(-1)}
            </Button>
          ))}
        </div>
      )}
      {(chosen || !optional) && <CommandField value={value.command} guess={look.found?.command} error={errors.command} onChange={(command) => onChange({ command })} />}
    </div>
  )
}

interface OneProps<T> {
  value: T
  error: string | undefined
  onChange: (value: T) => void
}

export const PortField = ({ value, error, onChange }: OneProps<number>) => (
  <Field label="平常的 port" tip="其他專案的設定檔裡寫的 port。切換分支時，這個 port 會跟著接過去。" error={error}>
    {(p) => <NumberInput {...p} min={1} max={65535} value={value} onChange={onChange} />}
  </Field>
)

export const CommandField = ({ value, guess, error, onChange }: OneProps<string> & { guess: string | undefined }) => (
  <Field label="啟動指令" tip="port 會自動帶進去。要自己決定放在哪裡的話，寫 {port}。" wide error={error}>
    {(p) => <Text {...p} className="mono" data-edit={value || guess ? undefined : 'command'} value={value} placeholder={guess || 'python app.py --port {port}'} onChange={onChange} />}
  </Field>
)

export const EnvField = ({ value, error, onChange }: OneProps<string>) => (
  <Field label="環境變數" tip={`一行一個，可以引用原本的，例如 ${windows ? '%PATH%' : '$PATH'}。會用文字檔存在這台電腦，不要放密碼。`} wide error={error}>
    {(p) => <CodeInput {...p} value={value} placeholder={windows ? 'JAVA_HOME=C:\\jdk-21' : 'JAVA_HOME=/opt/jdk-21'} onChange={onChange} />}
  </Field>
)
