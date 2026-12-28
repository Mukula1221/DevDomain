import { FolderOpen } from 'lucide-react'
import { useEffect, useState } from 'react'
import { api } from '../lib/api'
import { currentOS } from '../lib/browser'
import { type FieldErrors, messageOf } from '../lib/problems'
import type { Proposal } from '../lib/types'
import { useApp } from '../state'
import { Button, Field, Text } from '../ui/controls'

export interface LaunchDraft {
  folder: string
  command: string
}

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
  value: LaunchDraft
  look: Look
  errors: FieldErrors
  onChange: (part: Partial<LaunchDraft>) => void
}

/** 要從 DevDomain 啟動的是哪個資料夾、用什麼指令。新增專案和網域的設定用同一組。 */
export function LaunchFields({ value, look, errors, onChange }: Props) {
  const { run, isBusy } = useApp()
  const inside = look.found?.inside ?? []
  const pick = () =>
    run('pick', async () => {
      const folder = await api.host.pick()
      if (folder) onChange({ folder })
    })
  return (
    <div className="fields">
      <Field label="資料夾" wide error={(value.folder.trim() ? look.error : errors.folder) || undefined}>
        {(p) => (
          <div className="row row-tight">
            <Text {...p} className="mono" value={value.folder} placeholder={windows ? 'C:\\work\\shop\\web' : '/home/me/shop/web'} onChange={(folder) => onChange({ folder })} />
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
      <Field label="啟動指令" tip="port 會自動帶進去。要自己決定放在哪裡的話，寫 {port}。" wide error={errors.command}>
        {(p) => <Text {...p} className="mono" value={value.command} placeholder={look.found?.command || 'python app.py --port {port}'} onChange={(command) => onChange({ command })} />}
      </Field>
    </div>
  )
}
