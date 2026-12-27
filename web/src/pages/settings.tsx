import { Download, Upload } from 'lucide-react'
import { type ChangeEvent, type FormEvent, useEffect, useRef, useState } from 'react'
import { api } from '../lib/api'
import { errorsFrom, type FieldErrors, messageOf } from '../lib/problems'
import type { AppState, Config, HostSettings, Settings } from '../lib/types'
import { useUnsaved } from '../router'
import { useApp } from '../state'
import { Appearance } from '../ui/appearance'
import { Button, Check, CodeInput, Field, NumberInput, Select, Text } from '../ui/controls'
import { Confirm, Copyable, Dialog } from '../ui/overlay'

const protocols = [
  ['h1', 'HTTP/1.1'],
  ['h2', 'HTTP/2'],
  ['h3', 'HTTP/3'],
] as const
const levels = [
  ['ERROR', '只記錯誤'],
  ['WARN', '錯誤和注意'],
  ['INFO', '一般'],
  ['DEBUG', '全部細節'],
] as const

function CaddyfileDialog({ onClose }: { onClose: () => void }) {
  const [text, setText] = useState('……')
  useEffect(() => {
    api.caddyfile().then(setText, (e) => setText(messageOf(e)))
  }, [])
  return (
    <Dialog kind="drawer" title="目前的 Caddyfile" onClose={onClose}>
      <Copyable label="Caddyfile" text={text} />
    </Dialog>
  )
}

/** 表單的草稿。別的地方改了設定：這裡沒在編輯就跟著更新，正在編輯就先不動。 */
function useDraft<T extends object>(saved: T) {
  const [draft, setDraft] = useState(saved)
  const base = useRef(saved)
  const dirty = JSON.stringify(draft) !== JSON.stringify(base.current)
  useEffect(() => {
    if (JSON.stringify(saved) === JSON.stringify(base.current)) return
    if (JSON.stringify(draft) === JSON.stringify(base.current)) setDraft(saved)
    base.current = saved
  }, [saved, draft])
  useUnsaved(dirty)
  return {
    draft,
    dirty,
    set: (part: Partial<T>) => setDraft((old) => ({ ...old, ...part })),
    stored: () => void (base.current = draft),
    discard: () => setDraft(base.current),
  }
}

function SettingsForm({ saved, app }: { saved: Settings; app: AppState['app'] }) {
  const { refresh, notify, run, isBusy } = useApp()
  const { draft, dirty, set, stored, discard } = useDraft(saved)
  const [errors, setErrors] = useState<FieldErrors>({})
  const [busy, setBusy] = useState(false)
  const form = useRef<HTMLFormElement>(null)
  const err = (name: string) => errors[`settings.${name}`]

  useEffect(() => {
    if (Object.keys(errors).length > 0) form.current?.querySelector<HTMLElement>('[aria-invalid]')?.focus()
  }, [errors])

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setErrors({})
    try {
      await api.saveSettings(draft)
      await refresh()
      stored()
      notify('已儲存設定')
    } catch (error) {
      const found = errorsFrom(error)
      setErrors(found ?? {})
      if (!found) notify(messageOf(error), 'bad')
    } finally {
      setBusy(false)
    }
  }

  const text = (name: keyof Settings, label: string, placeholder: string, tip?: string) => (
    <Field label={label} tip={tip} error={err(name)}>
      {(p) => <Text {...p} value={String(draft[name])} placeholder={placeholder} onChange={(v) => set({ [name]: v })} />}
    </Field>
  )
  const number = (name: 'logKeep' | 'historyKeep' | 'updateCheckHours', label: string, tip?: string) => (
    <Field label={label} tip={tip} error={err(name)}>
      {(p) => <NumberInput {...p} min={0} value={draft[name]} onChange={(v) => set({ [name]: v })} />}
    </Field>
  )

  return (
    <form ref={form} onSubmit={submit} noValidate className="settings">
      <section>
        <h2>一般</h2>
        <div className="fields">
          {number('updateCheckHours', '幾小時檢查一次 Caddy 新版', '填 0 就不檢查。')}
          {number('historyKeep', '變更紀錄保留幾筆')}
          <Field label="連回這台電腦的位址" tip="container 用這個位址連到你的開發 server。通常不用改。" error={err('hostAddress')}>
            {(p) => <Text {...p} value={draft.hostAddress} placeholder={`自動（${app.hostAddress}）`} onChange={(hostAddress) => set({ hostAddress })} />}
          </Field>
          <div className="field field-end">
            <Button busy={isBusy('detect')} onClick={() => run('detect', api.detectHost, { done: '已重新偵測' })}>
              重新偵測
            </Button>
          </div>
        </div>
      </section>
      <section>
        <h2>連線</h2>
        <div className="fields">
          <fieldset className="field field-wide" data-invalid={err('protocols') ? '' : undefined}>
            <legend>通訊協定</legend>
            <div className="row">
              {protocols.map(([v, name]) => (
                <Check key={v} label={name} checked={draft.protocols.includes(v)} onChange={(on) => set({ protocols: on ? [...draft.protocols, v] : draft.protocols.filter((x) => x !== v) })} />
              ))}
            </div>
            {err('protocols') && <p className="error">{err('protocols')}</p>}
          </fieldset>
          {text('idleTimeout', '閒置連線多久關掉', '不限')}
          {text('readHeaderTimeout', '讀標頭逾時', '不限')}
          {text('readBodyTimeout', '讀內容逾時', '不限')}
          {text('writeTimeout', '寫回應逾時', '不限')}
          {text('maxHeaderSize', '標頭大小上限', '1MB')}
          {text('gracePeriod', '改設定時最多等舊連線多久', '一直等', '時間到還沒結束的連線會被中斷。')}
        </div>
      </section>
      <section>
        <h2>憑證</h2>
        <div className="fields">
          {text('caName', '憑證名稱', 'DevDomain Local CA', '只有下次重新產生根憑證時才會用到。')}
          {text('certLifetime', '網站憑證多久換一次', '12h')}
          {text('intermediateLifetime', '中繼憑證多久換一次', '7d', '要比網站憑證長。')}
        </div>
      </section>
      <section>
        <h2>記錄檔</h2>
        <div className="fields">
          <Field label="記多細" error={err('logLevel')}>
            {(p) => <Select {...p} value={draft.logLevel as (typeof levels)[number][0]} options={levels} onChange={(logLevel) => set({ logLevel })} />}
          </Field>
          {text('logMaxSize', '一個檔案最大', '5MB')}
          {number('logKeep', '舊檔案保留幾份')}
        </div>
      </section>
      <section>
        <h2>自訂 Caddyfile</h2>
        <div className="fields">
          <Field label="全域選項" tip="寫在 Caddyfile 最上面大括號裡的內容。" wide error={err('globalOptions')}>
            {(p) => <CodeInput {...p} value={draft.globalOptions} placeholder="default_sni shop.localhost" onChange={(globalOptions) => set({ globalOptions })} />}
          </Field>
          <Field label="其他網域" tip="現成的 Caddyfile 可以直接貼在這裡。" wide error={err('extraCaddyfile')}>
            {(p) => <CodeInput {...p} value={draft.extraCaddyfile} placeholder={'old.localhost {\n\trespond "hi"\n}'} onChange={(extraCaddyfile) => set({ extraCaddyfile })} />}
          </Field>
        </div>
      </section>
      <div className="save-bar" data-show={dirty || undefined}>
        <span>{dirty ? '有修改還沒儲存' : ''}</span>
        <Button disabled={!dirty} onClick={() => (discard(), setErrors({}))}>
          放棄修改
        </Button>
        <Button tone="fill" type="submit" disabled={!dirty} busy={busy}>
          儲存設定
        </Button>
      </div>
    </form>
  )
}

/** 自動接上的設定存在使用者的電腦上，跟其他設定分開儲存。 */
function HostForm({ saved }: { saved: HostSettings }) {
  const { refresh, notify } = useApp()
  const { draft, dirty, set, stored } = useDraft(saved)
  const [errors, setErrors] = useState<FieldErrors>({})
  const [busy, setBusy] = useState(false)
  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setErrors({})
    try {
      await api.host.saveSettings({ ...draft, logRuns: Number.isNaN(draft.logRuns) ? 0 : draft.logRuns }) // 清空就換回預設值
      await refresh()
      stored()
      notify('已儲存')
    } catch (error) {
      const found = errorsFrom(error)
      setErrors(found ?? {})
      if (!found) notify(messageOf(error), 'bad')
    } finally {
      setBusy(false)
    }
  }
  return (
    <section>
      <h2>自動接上</h2>
      <form className="fields" onSubmit={submit} noValidate>
        <Field label="多久檢查一次 server" error={errors['host.checkEvery']}>
          {(p) => <Text {...p} value={draft.checkEvery} placeholder="1s" onChange={(checkEvery) => set({ checkEvery })} />}
        </Field>
        <Field label="分支停掉多久後換回主資料夾" error={errors['host.keepChoice']}>
          {(p) => <Text {...p} value={draft.keepChoice} placeholder="30s" onChange={(keepChoice) => set({ keepChoice })} />}
        </Field>
        <Field label="停止 server 時最多等多久" tip="時間到還沒結束就強制關掉。" error={errors['host.stopWait']}>
          {(p) => <Text {...p} value={draft.stopWait} placeholder="10s" onChange={(stopWait) => set({ stopWait })} />}
        </Field>
        <Field label="server log 保留幾次" error={errors['host.logRuns']}>
          {(p) => <NumberInput {...p} min={1} max={100} value={draft.logRuns} onChange={(logRuns) => set({ logRuns })} />}
        </Field>
        <Field label="server log 每次最大" error={errors['host.logSize']}>
          {(p) => <Text {...p} value={draft.logSize} placeholder="5MB" onChange={(logSize) => set({ logSize })} />}
        </Field>
        <div className="field field-end">
          <Button type="submit" busy={busy} disabled={!dirty}>
            儲存
          </Button>
        </div>
      </form>
    </section>
  )
}

export function SettingsPage() {
  const { state, run, notify } = useApp()
  const [asking, setAsking] = useState<'settings' | 'all' | null>(null)
  const [incoming, setIncoming] = useState<Config | null>(null)
  const [viewing, setViewing] = useState(false)
  const file = useRef<HTMLInputElement>(null)
  if (!state) return <div className="skeleton" role="status" aria-label="讀取中" />
  if (!state.config) return null
  const count = state.config.sites.length

  const pick = async (e: ChangeEvent<HTMLInputElement>) => {
    const chosen = e.target.files?.[0]
    e.target.value = ''
    if (!chosen) return
    try {
      const config = JSON.parse(await chosen.text()) as Config
      if (!config || !Array.isArray(config.sites)) throw new Error()
      setIncoming(config)
    } catch {
      notify('這不是 DevDomain 匯出的設定檔', 'bad')
    }
  }
  const load = async (config: Config) => {
    const { waiting } = await api.importConfig(config)
    if (waiting.length > 0) notify(`${waiting.join('、')} 先暫停了。密碼和標頭裡的 token 不會匯出，按「編輯」重新填好再啟動。`, 'bad')
  }

  return (
    <>
      <div className="page-head">
        <h1>設定</h1>
        <Button onClick={() => setViewing(true)}>看 Caddyfile</Button>
      </div>
      <section>
        <h2>外觀</h2>
        <Appearance />
      </section>
      <SettingsForm saved={state.config.settings} app={state.app} />
      {state.host.state && <HostForm saved={state.host.state.settings} />}
      <section>
        <h2>備份</h2>
        <div className="row">
          <a className="btn btn-plain" href="/api/export" download>
            <Download />
            匯出設定
          </a>
          <Button onClick={() => file.current?.click()}>
            <Upload />
            匯入設定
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
        <Confirm title="要重設設定嗎？" text={`這一頁的設定會換回預設值。${count} 個網域會留著。`} confirm="重設設定" busyKey="reset" onClose={() => setAsking(null)} onConfirm={() => run('reset', () => api.reset(false), { done: '已重設設定' })} />
      )}
      {asking === 'all' && (
        <Confirm title="要全部重設嗎？" text={`會清掉 ${count} 個網域和所有設定。憑證會留著，之後也可以從變更紀錄還原。`} confirm="全部重設" busyKey="reset" onClose={() => setAsking(null)} onConfirm={() => run('reset', () => api.reset(true), { done: '已全部重設' })} />
      )}
      {incoming && (
        <Confirm title="要匯入這份設定嗎？" text={`裡面有 ${incoming.sites.length} 個網域，會取代目前的 ${count} 個網域和所有設定。`} confirm="匯入" busyKey="import" onClose={() => setIncoming(null)} onConfirm={() => run('import', () => load(incoming), { done: '已匯入設定' })} />
      )}
      {viewing && <CaddyfileDialog onClose={() => setViewing(false)} />}
    </>
  )
}
