import { Plus, Trash2 } from 'lucide-react'
import { type FormEvent, type ReactNode, useEffect, useMemo, useRef, useState } from 'react'
import { api } from '../lib/api'
import { currentOS } from '../lib/browser'
import { errorsFrom, type FieldErrors, messageOf } from '../lib/problems'
import { domainsNeedingHosts } from '../lib/sites'
import type { Options, Rule, Site } from '../lib/types'
import { useApp } from '../state'
import { Button, Check, CodeInput, Field, IconButton, Segmented, Select, Text } from '../ui/controls'
import { HeaderList, TextList } from '../ui/lists'
import { Confirm, Copyable, Dialog } from '../ui/overlay'
import { ActionFields, typeNames } from './action-fields'

const httpsModes = [
  ['redirect', '自動轉到 HTTPS'],
  ['both', 'HTTP 和 HTTPS 都開'],
  ['off', '只開 HTTP'],
] as const
const hostModes = [
  ['auto', '自動'],
  ['keep', '保留網域'],
  ['target', '改成目標位址'],
  ['custom', '自訂'],
] as const
const verifyModes = [
  ['auto', '自動'],
  ['on', '要檢查'],
  ['off', '不檢查'],
] as const
const balances = [
  ['random', '隨機'],
  ['round_robin', '輪流'],
  ['first', '第一個連得到的'],
  ['least_conn', '連線最少的'],
  ['ip_hash', '同一個來源固定同一個'],
  ['cookie', '用 cookie 固定'],
] as const
const tlsVersions = [
  ['', '1.2'],
  ['tls1.3', '1.3'],
] as const

const sections = {
  connection: ['https', 'minTLS', 'hostHeader', 'hostHeaderValue', 'verifyTarget', 'balance', 'dialTimeout', 'responseTimeout', 'streamCloseDelay', 'maxBody'],
  headers: ['cors', 'corsOrigins', 'requestHeaders', 'responseHeaders'],
  access: ['username', 'passwordHash'],
  other: ['compress', 'accessLog'],
  custom: ['custom'],
} satisfies Record<string, (keyof Options)[]>

const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b)

function Section({ title, keys, options, defaults, errors, children }: { title: string; keys: (keyof Options)[]; options: Options; defaults: Options; errors: FieldErrors; children: ReactNode }) {
  const changed = keys.filter((k) => !same(options[k], defaults[k])).length
  const broken = Object.keys(errors).some((e) => keys.some((k) => e.startsWith(`options.${k}`)) || (e === 'options.password' && keys.includes('username')))
  const [open, setOpen] = useState(false)
  useEffect(() => {
    if (broken) setOpen(true)
  }, [broken])
  return (
    <details className="section" open={open} onToggle={(e) => setOpen(e.currentTarget.open)}>
      <summary>
        {title}
        {changed > 0 && <small>改了 {changed} 項</small>}
      </summary>
      <div className="fields">{children}</div>
    </details>
  )
}

/** 不是 .localhost 結尾的網域，要使用者自己加進 hosts 檔。 */
function HostsHelp({ domains }: { domains: string[] }) {
  const needed = domainsNeedingHosts(domains)
  if (needed.length === 0) return null
  const line = `127.0.0.1 ${needed.join(' ')}`
  const windows = currentOS() === 'windows'
  const command = windows ? `Add-Content $env:SystemRoot\\System32\\drivers\\etc\\hosts "\`n${line}"` : `echo "${line}" | sudo tee -a /etc/hosts`
  return (
    <div className="field field-wide">
      <p>
        {needed.join('、')} 要先加進 hosts 檔才打得開。{windows ? '用系統管理員身分打開 PowerShell，執行：' : '在終端機執行：'}
      </p>
      <Copyable label="加進 hosts 檔的指令" text={command} />
    </div>
  )
}

function Rules({ site, errors, onChange, make }: { site: Site; errors: FieldErrors; onChange: (rules: Rule[]) => void; make: () => Rule }) {
  const set = (i: number, part: Partial<Rule>) => onChange(site.rules.map((r, j) => (j === i ? { ...r, ...part } : r)))
  return (
    <section className="rules">
      <h3>路徑規則</h3>
      {site.rules.map((r, i) => {
        const prefix = `rules[${i}].`
        return (
          <div className="rule" key={i}>
            <div className="fields">
              <Field label="路徑" error={errors[`${prefix}path`]}>
                {(p) => <Text {...p} value={r.path} placeholder="/api" autoCapitalize="none" onChange={(path) => set(i, { path })} />}
              </Field>
              <Field label="轉到" error={errors[`${prefix}type`]}>
                {(p) => <Select {...p} value={r.type} options={typeNames} onChange={(type) => set(i, { type })} />}
              </Field>
              <ActionFields value={r} prefix={prefix} errors={errors} onChange={(part) => set(i, part)} />
              {(r.type === 'proxy' || r.type === 'files') && (
                <div className="field field-wide">
                  <Check checked={r.stripPrefix} label="去掉這段路徑再送出" tip={`${r.path || '/api'}/users 會變成 /users。`} onChange={(stripPrefix) => set(i, { stripPrefix })} />
                </div>
              )}
            </div>
            <IconButton label={`移除路徑規則 ${r.path || i + 1}`} onClick={() => onChange(site.rules.filter((_, j) => j !== i))}>
              <Trash2 />
            </IconButton>
          </div>
        )
      })}
      <Button tone="quiet" className="add" onClick={() => onChange([...site.rules, make()])}>
        <Plus />
        加路徑規則
      </Button>
    </section>
  )
}

function Preview({ site }: { site: Site }) {
  const [text, setText] = useState('')
  useEffect(() => {
    const timer = window.setTimeout(() => {
      api.preview({ site }).then(setText, (e) => setText(messageOf(e)))
    }, 250)
    return () => window.clearTimeout(timer)
  }, [site])
  return <Copyable label="Caddyfile" text={text || '……'} />
}

export function SiteEditor({ initial, onClose, onSaved }: { initial: Site; onClose: () => void; onSaved: (site: Site) => void }) {
  const { state, refresh, notify } = useApp()
  const defaults = state!.defaults.site
  const [site, setSite] = useState(initial)
  const [password, setPassword] = useState('')
  const [errors, setErrors] = useState<FieldErrors>({})
  const [busy, setBusy] = useState(false)
  const [preview, setPreview] = useState(false)
  const [leaving, setLeaving] = useState(false)
  const form = useRef<HTMLFormElement>(null)

  const adding = site.id === ''
  const dirty = useMemo(() => password !== '' || !same(site, initial), [site, initial, password])
  const change = (part: Partial<Site>) => setSite((old) => ({ ...old, ...part }))
  const o = site.options
  const option = (part: Partial<Options>) => setSite((old) => ({ ...old, options: { ...old.options, ...part } }))
  const err = (name: string) => errors[`options.${name}`]
  const secureTarget = site.scheme === 'https' || site.rules.some((r) => r.scheme === 'https')
  const manyTargets = site.targets.length > 1 || site.rules.some((r) => r.targets.length > 1)
  const section = { options: o, defaults: defaults.options, errors }

  // 錯誤可能在畫面外，或收合的區塊裡，直接帶使用者過去。
  useEffect(() => {
    if (Object.keys(errors).length === 0) return
    const timer = window.setTimeout(() => {
      const bad = form.current?.querySelector<HTMLElement>('[aria-invalid], .form-error')
      bad?.scrollIntoView({ block: 'center' })
      bad?.focus()
    }, 50)
    return () => window.clearTimeout(timer)
  }, [errors])

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setErrors({})
    try {
      const body = { site, password: password || undefined }
      const saved = adding ? await api.createSite(body) : await api.updateSite(body)
      await refresh()
      notify(adding ? `已新增 ${saved.domains[0]}` : `已儲存 ${saved.name || saved.domains[0]}`)
      onSaved(saved)
    } catch (err) {
      setErrors(errorsFrom(err, site.id) ?? { other: messageOf(err) })
      setBusy(false)
    }
  }
  const close = () => (dirty ? setLeaving(true) : onClose())

  return (
    <Dialog
      kind="drawer"
      title={adding ? '新增網域' : `編輯 ${initial.name || initial.domains[0]}`}
      onClose={close}
      footer={
        <>
          <Button tone="quiet" aria-expanded={preview} onClick={() => setPreview(!preview)}>
            {preview ? '收起 Caddyfile' : '看 Caddyfile'}
          </Button>
          <span className="grow" />
          <Button onClick={close}>取消</Button>
          <Button tone="fill" type="submit" form="site-form" busy={busy}>
            儲存
          </Button>
        </>
      }
    >
      <form id="site-form" ref={form} onSubmit={submit} noValidate>
        {errors.other && (
          <p className="form-error" role="alert" tabIndex={-1}>
            {errors.other}
          </p>
        )}
        {preview && <Preview site={site} />}
        <div className="fields">
          <Field label="網域" error={errors.domains}>
            {(p) => <TextList {...p} label="網域" placeholder="shop.localhost" add="再加一個網域" values={site.domains} onChange={(domains) => change({ domains })} />}
          </Field>
          <Field label="名稱" error={errors.name}>
            {(p) => <Text {...p} value={site.name} placeholder="可以不填" onChange={(name) => change({ name })} />}
          </Field>
          <HostsHelp domains={site.domains} />
        </div>
        <Segmented label="類型" value={site.type} options={typeNames} onChange={(type) => change({ type })} />
        <div className="fields">
          <ActionFields value={site} errors={errors} onChange={change} />
        </div>
        <Rules site={site} errors={errors} onChange={(rules) => change({ rules })} make={() => ({ ...structuredClone(defaults), path: '', stripPrefix: false })} />

        <h3>進階</h3>
        <Section title="連線" keys={sections.connection} {...section}>
          <Field label="HTTPS">{(p) => <Select {...p} value={o.https} options={httpsModes} onChange={(https) => option({ https })} />}</Field>
          <Field label="TLS 最低版本">{(p) => <Select {...p} value={o.minTLS === 'tls1.3' ? 'tls1.3' : ''} options={tlsVersions} onChange={(minTLS) => option({ minTLS })} />}</Field>
          <Field label="傳給目標的 Host" tip="開發 server 說不認得這個網域時，改成目標位址。">
            {(p) => <Select {...p} value={o.hostHeader} options={hostModes} onChange={(hostHeader) => option({ hostHeader })} />}
          </Field>
          {o.hostHeader === 'custom' && (
            <Field label="自訂的 Host" error={err('hostHeaderValue')}>
              {(p) => <Text {...p} value={o.hostHeaderValue} placeholder="localhost:5173" onChange={(hostHeaderValue) => option({ hostHeaderValue })} />}
            </Field>
          )}
          {secureTarget && (
            <Field label="檢查目標的憑證" tip="自動：這台電腦上的 server 不檢查，外部網站才檢查。">
              {(p) => <Select {...p} value={o.verifyTarget} options={verifyModes} onChange={(verifyTarget) => option({ verifyTarget })} />}
            </Field>
          )}
          {manyTargets && <Field label="多個目標怎麼分">{(p) => <Select {...p} value={o.balance as (typeof balances)[number][0]} options={balances} onChange={(balance) => option({ balance })} />}</Field>}
          <Field label="連線逾時" error={err('dialTimeout')}>
            {(p) => <Text {...p} value={o.dialTimeout} placeholder="3s" onChange={(dialTimeout) => option({ dialTimeout })} />}
          </Field>
          <Field label="回應逾時" error={err('responseTimeout')}>
            {(p) => <Text {...p} value={o.responseTimeout} placeholder="不限" onChange={(responseTimeout) => option({ responseTimeout })} />}
          </Field>
          <Field label="WebSocket 延後中斷" tip="改設定時，熱更新用的連線多久之後才斷。太短的話，正在開發的頁面會重新載入。" error={err('streamCloseDelay')}>
            {(p) => <Text {...p} value={o.streamCloseDelay} placeholder="馬上中斷" onChange={(streamCloseDelay) => option({ streamCloseDelay })} />}
          </Field>
          <Field label="上傳大小上限" error={err('maxBody')}>
            {(p) => <Text {...p} value={o.maxBody} placeholder="不限" onChange={(maxBody) => option({ maxBody })} />}
          </Field>
        </Section>
        <Section title="CORS 和標頭" keys={sections.headers} {...section}>
          <div className="field field-wide">
            <Check checked={o.cors} label="允許其他網域呼叫（CORS）" onChange={(cors) => option({ cors })} />
          </div>
          {o.cors && (
            <Field label="允許的來源" wide error={err('corsOrigins')}>
              {(p) => <TextList {...p} label="來源" placeholder="全部都允許" add="再加一個來源" values={o.corsOrigins} onChange={(corsOrigins) => option({ corsOrigins })} />}
            </Field>
          )}
          <HeaderList label="送給目標的標頭" values={o.requestHeaders} errors={(i, part) => err(`requestHeaders[${i}].${part}`)} onChange={(requestHeaders) => option({ requestHeaders })} />
          <HeaderList label="送回瀏覽器的標頭" values={o.responseHeaders} errors={(i, part) => err(`responseHeaders[${i}].${part}`)} onChange={(responseHeaders) => option({ responseHeaders })} />
        </Section>
        <Section title="帳號密碼" keys={sections.access} {...section}>
          <Field label="帳號" error={err('username')}>
            {(p) => <Text {...p} value={o.username} placeholder="不用登入" onChange={(username) => option({ username })} />}
          </Field>
          {o.username && (
            <Field label="密碼" error={err('password')}>
              {(p) => <Text {...p} type="password" autoComplete="new-password" value={password} placeholder={o.passwordHash ? '已設定，要換再填' : ''} onChange={setPassword} />}
            </Field>
          )}
        </Section>
        <Section title="其他" keys={sections.other} {...section}>
          <div className="field field-wide">
            <Check checked={o.compress} label="壓縮回應" onChange={(compress) => option({ compress })} />
            <Check checked={o.accessLog} label="留下連線記錄" onChange={(accessLog) => option({ accessLog })} />
          </div>
        </Section>
        <Section title="自訂指令" keys={sections.custom} {...section}>
          <Field label="Caddyfile 指令" tip="這裡的指令會比目標先處理。" wide error={err('custom')}>
            {(p) => <CodeInput {...p} value={o.custom} placeholder={'respond /health "ok"'} onChange={(custom) => option({ custom })} />}
          </Field>
        </Section>
        {!same(o, defaults.options) && (
          <Button tone="quiet" onClick={() => change({ options: structuredClone(defaults.options) })}>
            進階設定換回預設值
          </Button>
        )}
      </form>
      {leaving && (
        <Confirm
          title="要放棄修改嗎？"
          text="改的內容還沒有儲存。"
          confirm="放棄修改"
          busyKey=""
          onClose={() => setLeaving(false)}
          onConfirm={async () => {
            onClose()
            return false
          }}
        />
      )}
    </Dialog>
  )
}
