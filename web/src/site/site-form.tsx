import { Plus, Trash2 } from 'lucide-react'
import { type ReactNode, useEffect, useState } from 'react'
import { useDraft, useSubmit } from '../hooks'
import { api } from '../lib/api'
import { currentOS } from '../lib/browser'
import { type Item, launchPort } from '../lib/items'
import { actionLabels, balances, hostModes, httpsModes, optionLabels, tlsVersions, typeNames, verifyModes } from '../lib/labels'
import { editLaunch, followUp, type Launch, launchOf, linkOf } from '../lib/launch'
import { type FieldErrors, messageOf } from '../lib/problems'
import { mainServer } from '../lib/projects'
import { domainsNeedingHosts } from '../lib/sites'
import type { Options, Rule, Site } from '../lib/types'
import { Link, navigate } from '../router'
import { useApp } from '../state'
import { Button, Check, CodeInput, Field, IconButton, Segmented, Select, Text } from '../ui/controls'
import { HeaderList, TextList } from '../ui/lists'
import { Copyable, Dialog } from '../ui/overlay'
import { Form } from '../ui/page'
import { ActionFields } from './action-fields'
import { LaunchFields, useLook } from './launch-fields'

const sections = {
  connection: ['https', 'minTLS', 'hostHeader', 'hostHeaderValue', 'verifyTarget', 'balance', 'dialTimeout', 'responseTimeout', 'streamCloseDelay', 'maxBody'],
  headers: ['cors', 'corsOrigins', 'requestHeaders', 'responseHeaders'],
  access: ['username', 'passwordHash'],
  other: ['compress', 'accessLog'],
  custom: ['custom'],
} satisfies Record<string, (keyof Options)[]>

const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b)

interface SectionProps {
  title: string
  keys: (keyof Options)[]
  options: Options
  defaults: Options
  errors: FieldErrors
  children: ReactNode
}

function Section({ title, keys, options, defaults, errors, children }: SectionProps) {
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
export function HostsHelp({ domains }: { domains: string[] }) {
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

/** 可以選的類型。沒有專案時，不用列「專案」。 */
function useTypes(current: Site['type']) {
  const { state } = useApp()
  return typeNames.filter(([type]) => type !== 'project' || current === 'project' || (state?.host.state?.projects.length ?? 0) > 0)
}

interface RulesProps {
  site: Site
  errors: FieldErrors
  onChange: (rules: Rule[]) => void
  make: () => Rule
}

function Rules({ site, errors, onChange, make }: RulesProps) {
  const types = useTypes(site.rules.find((r) => r.type === 'project')?.type ?? site.type)
  const set = (i: number, part: Partial<Rule>) => onChange(site.rules.map((r, j) => (j === i ? { ...r, ...part } : r)))
  return (
    <section className="rules">
      <h2>路徑規則</h2>
      {site.rules.map((r, i) => {
        const prefix = `rules[${i}].`
        return (
          <div className="rule" key={i}>
            <div className="fields">
              <Field label="路徑" error={errors[`${prefix}path`]}>
                {(p) => <Text {...p} value={r.path} placeholder="/api" autoCapitalize="none" onChange={(path) => set(i, { path })} />}
              </Field>
              <Field label="轉到" error={errors[`${prefix}type`]}>
                {(p) => <Select {...p} value={r.type} options={types} onChange={(type) => set(i, { type })} />}
              </Field>
              <ActionFields value={r} prefix={prefix} errors={errors} onChange={(part) => set(i, part)} />
              {['proxy', 'project', 'files'].includes(r.type) && (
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

function Preview({ site, onClose }: { site: Site; onClose: () => void }) {
  const [text, setText] = useState('……')
  useEffect(() => {
    api.preview({ site }).then(setText, (e) => setText(messageOf(e)))
  }, [site])
  return (
    <Dialog title="產生的 Caddyfile" wide onClose={onClose}>
      <Copyable label="Caddyfile" text={text} />
    </Dialog>
  )
}

interface AdvancedProps {
  site: Site
  password: string
  errors: FieldErrors
  onOptions: (part: Partial<Options>) => void
  onPassword: (text: string) => void
  onPreview: () => void
}

/** 進階設定。平常收起來，改過的會寫改了幾項。 */
function Advanced({ site, password, errors, onOptions, onPassword, onPreview }: AdvancedProps) {
  const { state } = useApp()
  const defaults = state!.defaults.site.options
  const o = site.options
  const err = (name: string) => errors[`options.${name}`]
  const all = [site, ...site.rules].filter((a) => a.type === 'proxy')
  const section = { options: o, defaults, errors }
  const text = (name: 'dialTimeout' | 'responseTimeout' | 'streamCloseDelay' | 'maxBody', placeholder: string, tip?: string) => (
    <Field label={optionLabels[name]} tip={tip} error={err(name)}>
      {(p) => <Text {...p} value={o[name]} placeholder={placeholder} onChange={(v) => onOptions({ [name]: v })} />}
    </Field>
  )
  return (
    <section>
      <h2>進階</h2>
      <Section title="連線" keys={sections.connection} {...section}>
        <Field label={optionLabels.https}>{(p) => <Select {...p} value={o.https} options={httpsModes} onChange={(https) => onOptions({ https })} />}</Field>
        <Field label={optionLabels.minTLS}>{(p) => <Select {...p} value={o.minTLS === 'tls1.3' ? 'tls1.3' : ''} options={tlsVersions} onChange={(minTLS) => onOptions({ minTLS })} />}</Field>
        <Field label={optionLabels.hostHeader} tip="開發伺服器說不認得這個網域時，改成目標位址。">
          {(p) => <Select {...p} value={o.hostHeader} options={hostModes} onChange={(hostHeader) => onOptions({ hostHeader })} />}
        </Field>
        {o.hostHeader === 'custom' && (
          <Field label={optionLabels.hostHeaderValue} error={err('hostHeaderValue')}>
            {(p) => <Text {...p} value={o.hostHeaderValue} placeholder="localhost:5173" onChange={(hostHeaderValue) => onOptions({ hostHeaderValue })} />}
          </Field>
        )}
        {all.some((a) => a.scheme === 'https') && (
          <Field label={optionLabels.verifyTarget} tip="自動：這台電腦上的伺服器不檢查，外部網站才檢查。">
            {(p) => <Select {...p} value={o.verifyTarget} options={verifyModes} onChange={(verifyTarget) => onOptions({ verifyTarget })} />}
          </Field>
        )}
        {all.some((a) => a.targets.length > 1) && <Field label={optionLabels.balance}>{(p) => <Select {...p} value={o.balance as (typeof balances)[number][0]} options={balances} onChange={(balance) => onOptions({ balance })} />}</Field>}
        {text('dialTimeout', '3s')}
        {text('responseTimeout', '不限')}
        {text('streamCloseDelay', '馬上中斷', '改設定時，熱更新用的連線多久之後才斷。太短的話，正在開發的頁面會重新載入。')}
        {text('maxBody', '不限')}
      </Section>
      <Section title="CORS 和標頭" keys={sections.headers} {...section}>
        <div className="field field-wide">
          <Check checked={o.cors} label={optionLabels.cors} onChange={(cors) => onOptions({ cors })} />
        </div>
        {o.cors && (
          <Field label={optionLabels.corsOrigins} wide error={err('corsOrigins')}>
            {(p) => <TextList {...p} label="來源" placeholder="全部都允許" add="再加一個來源" values={o.corsOrigins} onChange={(corsOrigins) => onOptions({ corsOrigins })} />}
          </Field>
        )}
        <HeaderList label={optionLabels.requestHeaders} values={o.requestHeaders} errors={(i, part) => err(`requestHeaders[${i}].${part}`)} onChange={(requestHeaders) => onOptions({ requestHeaders })} />
        <HeaderList label={optionLabels.responseHeaders} values={o.responseHeaders} errors={(i, part) => err(`responseHeaders[${i}].${part}`)} onChange={(responseHeaders) => onOptions({ responseHeaders })} />
      </Section>
      <Section title="帳號密碼" keys={sections.access} {...section}>
        <Field label={optionLabels.username} error={err('username')}>
          {(p) => <Text {...p} value={o.username} placeholder="不用登入" onChange={(username) => onOptions({ username })} />}
        </Field>
        {o.username && (
          <Field label={optionLabels.passwordHash} error={err('password')}>
            {(p) => <Text {...p} type="password" autoComplete="new-password" value={password} placeholder={o.passwordHash ? '已設定，要換再填' : ''} onChange={onPassword} />}
          </Field>
        )}
      </Section>
      <Section title="其他" keys={sections.other} {...section}>
        <div className="field field-wide">
          <Check checked={o.compress} label={optionLabels.compress} onChange={(compress) => onOptions({ compress })} />
          <Check checked={o.accessLog} label={optionLabels.accessLog} onChange={(accessLog) => onOptions({ accessLog })} />
        </div>
      </Section>
      <Section title="自訂指令" keys={sections.custom} {...section}>
        <Field label={optionLabels.custom} tip="這裡的指令會比目標先處理。" wide error={err('custom')}>
          {(p) => <CodeInput {...p} value={o.custom} placeholder={'respond /health "ok"'} onChange={(custom) => onOptions({ custom })} />}
        </Field>
      </Section>
      <div className="row">
        <Button tone="quiet" className="add" onClick={onPreview}>
          看 Caddyfile
        </Button>
        {!same(o, defaults) && (
          <Button tone="quiet" className="add" onClick={() => onOptions(structuredClone(defaults))}>
            進階設定換回預設值
          </Button>
        )}
      </div>
    </section>
  )
}

/** 新增時先收起來，常用的才不用捲動。裡面有欄位要修改時會自己打開。 */
function More({ errors, children }: { errors: FieldErrors; children: ReactNode }) {
  const broken = Object.keys(errors).some((e) => /^(rules|options)\b/.test(e))
  const [open, setOpen] = useState(false)
  useEffect(() => {
    if (broken) setOpen(true)
  }, [broken])
  return (
    <details className="section more" open={open} onToggle={(e) => setOpen(e.currentTarget.open)}>
      <summary>路徑規則和進階</summary>
      <div className="form">{children}</div>
    </details>
  )
}

interface SiteFormProps {
  /** 沒有 id 的還沒存過。 */
  site: Site
  /** 用「新增」頁打開的。 */
  adding?: boolean
  /** 存了一筆新的。 */
  onCreated?: (site: Site) => void
  onCancel?: () => void
  /** 放在目標下面，例如現在開著的 server。 */
  suggestions?: (choose: (part: Partial<Site>) => void) => ReactNode
}

/** 網域的設定。新增和修改、接到專案和只有 port 的，都用同一張表單。 */
export function SiteForm({ site: saved, adding = false, onCreated, onCancel, suggestions }: SiteFormProps) {
  const { state, refresh, notify } = useApp()
  const { host } = state!
  const projects = host.state?.projects
  const defaults = state!.defaults.site
  // 密碼只有要換的時候才填，跟網域分開記
  const { draft, dirty, set, stored, discard } = useDraft({ site: saved, password: '', launch: launchOf(linkOf(saved, projects)) }, undefined, followUp)
  const { site, password, launch } = draft
  const link = linkOf(site, projects)
  const { form, busy, errors, submit, clear } = useSubmit([saved.id, link?.project.id ?? saved.id])
  const [previewing, setPreviewing] = useState(false)
  const home = launchOf(link)
  const moving = launch.folder.trim() !== home.folder // 換成另一個資料夾
  const look = useLook(moving ? launch.folder : '')
  const port = launchPort(site, host)
  const types = useTypes(site.type)
  useEffect(() => {
    if (adding) form.current?.querySelector('input')?.focus({ preventScroll: true })
  }, [adding, form])
  const change = (part: Partial<Site>) => {
    const next = { ...site, ...part }
    const to = linkOf(next, projects)
    const same = to?.project.id === link?.project.id && to?.server.path === link?.server.path
    set({ site: next, launch: same ? launch : launchOf(to) })
  }

  /** 先存伺服器怎麼啟動，再存網域。回傳網域要接到哪裡。 */
  const saveLaunch = async (): Promise<Site> => {
    if (adding) return site
    if (moving && (link || (port > 0 && launch.folder.trim()))) {
      const { project, server } = await api.host.add({ ...launch, port: link ? 0 : port })
      return { ...site, type: 'project', project, server }
    }
    if (link && !same(launch, home)) {
      const { command, env, port } = launch
      const servers = link.project.servers.map((s) => (s === link.server ? { ...s, command, env, port: Number.isNaN(port) ? 0 : port } : s)) // 清空的數字換成 0，讓背景程式說明範圍
      await api.host.save({ ...link.project, servers })
    }
    return site
  }
  const save = () =>
    submit(async () => {
      const next = await saveLaunch()
      // 只改了怎麼啟動的，網域不用再存一次。自動的網域也不用多存一筆
      const changed = adding || password !== '' || !same(next, saved)
      const body = { site: next, password: password || undefined }
      const result = !changed ? saved : saved.id ? await api.updateSite(body) : await api.createSite(body)
      await stored(refresh)
      notify(`${adding ? '已新增' : '已儲存'} ${result.domains[0]}`)
      if (changed && !saved.id) onCreated?.(result)
    })
  const cancel = () => {
    clear()
    if (onCancel) onCancel()
    else discard()
  }

  const at = link ? `servers[${link.project.servers.indexOf(link.server)}].` : ''
  const elsewhere = Object.keys(errors).find((e) => e.startsWith('servers[') && !e.startsWith(at)) // 錯在這一頁沒有的伺服器
  const setLaunch = (part: Partial<Launch>) => set({ launch: editLaunch(launch, part, home) })
  const rest = (
    <>
      <Rules site={site} errors={errors} onChange={(rules) => change({ rules })} make={() => ({ ...structuredClone(defaults), path: '', stripPrefix: false })} />
      <Advanced site={site} password={password} errors={errors} onOptions={(part) => change({ options: { ...site.options, ...part } })} onPassword={(text) => set({ password: text })} onPreview={() => setPreviewing(true)} />
    </>
  )
  return (
    <Form form={form} dirty={dirty} adding={adding} busy={busy} errors={elsewhere ? { ...errors, other: errors[elsewhere]! } : errors} onSubmit={() => void save()} onDiscard={cancel}>
      <div className="fields">
        <Field label="網域" error={errors.domains}>
          {(p) => <TextList {...p} label="網域" placeholder="shop" add="再加一個網域" values={site.domains} onChange={(domains) => change({ domains })} />}
        </Field>
        <Field label="名稱" error={errors.name}>
          {(p) => <Text {...p} value={site.name} placeholder="可以不填" onChange={(name) => change({ name })} />}
        </Field>
        <HostsHelp domains={site.domains} />
      </div>
      <section>
        <h2>接到哪裡</h2>
        <Segmented label={actionLabels.type} value={site.type} options={types} onChange={(type) => change({ type })} />
        <div className="fields">
          <ActionFields value={site} errors={errors} onChange={change} />
        </div>
        {suggestions?.(change)}
      </section>
      {!adding && (link || port > 0) && (
        <section>
          <h2>
            從 DevDomain 啟動
            {link && <Link to={`/project/${link.project.id}/settings`}>整個專案的設定</Link>}
          </h2>
          <LaunchFields
            value={launch}
            look={look}
            guess={link && !moving ? link.project.guesses[link.server.path] : look.found?.command}
            errors={{ folder: errors.folder, command: errors.command ?? errors[`${at}command`], env: errors.env ?? errors[`${at}env`], port: errors[`${at}port`] }}
            onChange={setLaunch}
            port={link !== undefined && !moving}
            env
          />
        </section>
      )}
      {adding ? <More errors={errors}>{rest}</More> : rest}
      {previewing && <Preview site={site} onClose={() => setPreviewing(false)} />}
    </Form>
  )
}

/** 「設定」分頁。專案自動的網域還沒有存過，改了網域的設定才會存成一筆。 */
export function DomainForm({ item: { site, project, domain } }: { item: Item }) {
  const { state } = useApp()
  if (site) return <SiteForm site={site} />
  const own: Site = { ...structuredClone(state!.defaults.site), domains: [domain], type: 'project', project: project!.id, server: mainServer(project!)?.path ?? '', paused: project!.off }
  return <SiteForm site={own} onCreated={(made) => navigate(`/site/${made.id}/settings`, { replace: true, same: true })} />
}
