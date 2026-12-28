import { Download, Upload } from 'lucide-react'
import { type ChangeEvent, useEffect, useRef, useState } from 'react'
import { api } from '../lib/api'
import { messageOf } from '../lib/problems'
import type { Config, Site } from '../lib/types'
import { useApp } from '../state'
import { Button, Segmented } from '../ui/controls'
import { Confirm, Copyable, Dialog } from '../ui/overlay'

const title = (s: Site) => s.name || s.domains[0] || '還沒取名的網域'

function Import({ file, config, onClose }: { file: Config; config: Config; onClose: () => void }) {
  const { run, notify } = useApp()
  const taken = new Set(config.sites.flatMap((s) => s.domains))
  const has = (s: Site) => s.domains.some((d) => taken.has(d))
  const [fresh, old] = [file.sites.filter((s) => !has(s)), file.sites.filter(has)]
  const [mode, setMode] = useState<'add' | 'all'>(fresh.length > 0 ? 'add' : 'all')
  const load = async () => {
    const { waiting } = await api.importConfig(file, mode === 'add')
    if (waiting.length > 0) notify(`${waiting.join('、')} 先暫停了。匯出的檔案不含密碼、標頭裡的 token 和資料夾的位置，到這些網域的「設定」填好，再按「恢復」。`, 'bad')
  }
  return (
    <Confirm title="匯入設定" confirm="匯入" safe={mode === 'add'} busyKey="import" onClose={onClose} onConfirm={() => run('import', load, { done: mode === 'add' ? `已加進 ${fresh.length} 個網域` : '已匯入設定' })}>
      {fresh.length > 0 && (
        <Segmented
          label="怎麼匯入"
          value={mode}
          options={[
            ['add', '加進來'],
            ['all', '全部取代'],
          ]}
          onChange={setMode}
        />
      )}
      {mode === 'add' ? (
        <dl className="changes">
          <dt data-kind="add">會新增</dt>
          <dd>{fresh.map(title).join('、')}</dd>
          {old.length > 0 && (
            <>
              <dt>已經有，不會動</dt>
              <dd>{old.map(title).join('、')}</dd>
            </>
          )}
        </dl>
      ) : (
        <p>
          裡面有 {file.sites.length} 個網域，會取代目前的 {config.sites.length} 個網域和所有設定。之後可以從變更紀錄還原。
        </p>
      )}
    </Confirm>
  )
}

function Caddyfile({ onClose }: { onClose: () => void }) {
  const [text, setText] = useState('……')
  useEffect(() => {
    api.caddyfile().then(setText, (e) => setText(messageOf(e)))
  }, [])
  return (
    <Dialog title="目前的 Caddyfile" wide onClose={onClose}>
      <Copyable label="Caddyfile" text={text} />
    </Dialog>
  )
}

/** 匯出、匯入和重設。 */
export function Backup({ config }: { config: Config }) {
  const { run, notify } = useApp()
  const [asking, setAsking] = useState<'settings' | 'all' | null>(null)
  const [incoming, setIncoming] = useState<Config | null>(null)
  const [viewing, setViewing] = useState(false)
  const file = useRef<HTMLInputElement>(null)
  const count = config.sites.length

  const pick = async (e: ChangeEvent<HTMLInputElement>) => {
    const chosen = e.target.files?.[0]
    e.target.value = ''
    if (!chosen) return
    try {
      const got = JSON.parse(await chosen.text()) as Config
      if (!Array.isArray(got?.sites) || !got.sites.every((s) => Array.isArray(s?.domains))) throw new Error()
      setIncoming(got)
    } catch {
      notify('這不是 DevDomain 匯出的設定檔', 'bad')
    }
  }
  const reset = (all: boolean, done: string) => run('reset', () => api.reset(all), { done })

  return (
    <>
      <section>
        <h2>匯出和匯入</h2>
        <p className="fine">匯出的檔案不含密碼、標頭裡的 token、資料夾的位置和憑證的私鑰，可以給別人。</p>
        <div className="row">
          <a className="btn btn-plain" href="/api/export" download>
            <Download />
            匯出設定
          </a>
          <Button onClick={() => file.current?.click()}>
            <Upload />
            匯入設定
          </Button>
          <Button tone="quiet" onClick={() => setViewing(true)}>
            看 Caddyfile
          </Button>
          <input ref={file} type="file" accept="application/json,.json" hidden onChange={pick} />
        </div>
      </section>
      <section>
        <h2>重設</h2>
        <div className="row">
          <Button onClick={() => setAsking('settings')}>重設設定</Button>
          <Button tone="danger" onClick={() => setAsking('all')}>
            全部重設
          </Button>
        </div>
      </section>
      {asking === 'settings' && (
        <Confirm title="要重設設定嗎？" confirm="重設設定" busyKey="reset" onClose={() => setAsking(null)} onConfirm={() => reset(false, '已重設設定')}>
          <p>Caddy 和進階的設定會換回預設值。{count} 個網域會留著。</p>
        </Confirm>
      )}
      {asking === 'all' && (
        <Confirm title="要全部重設嗎？" confirm="全部重設" busyKey="reset" onClose={() => setAsking(null)} onConfirm={() => reset(true, '已全部重設')}>
          <p>會清掉存過的 {count} 個網域和所有設定。專案和憑證會留著，之後也可以從變更紀錄還原。</p>
        </Confirm>
      )}
      {incoming && <Import file={incoming} config={config} onClose={() => setIncoming(null)} />}
      {viewing && <Caddyfile onClose={() => setViewing(false)} />}
    </>
  )
}
