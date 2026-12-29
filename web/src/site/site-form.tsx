import { Plus, Trash2 } from 'lucide-react'
import { type ReactNode, useEffect, useState } from 'react'
import { useDraft, useEditFocus, useSubmit } from '../hooks'
import { api } from '../lib/api'
import { currentOS } from '../lib/browser'
import { type Item, launchPort } from '../lib/items'
import { actionLabels, balances, hostModes, httpsModes, optionLabels, tlsVersions, typeNames, verifyModes } from '../lib/labels'
import { list, sentences, t } from '../lib/lang'
import { noLaunch } from '../lib/launch'
import { type FieldErrors, messageOf } from '../lib/problems'
import { mainServer } from '../lib/projects'
import { domainsNeedingHosts, keepUp } from '../lib/sites'
import type { Action, Options, Rule, Site } from '../lib/types'
import { navigate } from '../router'
import { useApp } from '../state'
import { Button, Check, CheckField, CodeInput, Field, IconButton, Segmented, Select, Text } from '../ui/controls'
import { HeaderList, TextList } from '../ui/lists'
import { Copyable, Dialog } from '../ui/overlay'
import { Fold, Form } from '../ui/page'
import { ActionFields } from './action-fields'
import { LaunchFields, useLook } from './launch-fields'

const sections = {
  connection: ['https', 'minTLS', 'hostHeader', 'hostHeaderValue', 'verifyTarget', 'balance', 'dialTimeout', 'responseTimeout', 'streamCloseDelay', 'maxBody'],
  headers: ['cors', 'corsOrigins', 'requestHeaders', 'responseHeaders'],
  access: ['username', 'passwordHash'],
  other: ['compress', 'accessLog'],
  custom: ['custom'],
} satisfies Record<string, (keyof Options)[]>

/** 改了別的才會出現的欄位。 */
const later: (keyof Options)[] = ['hostHeaderValue', 'verifyTarget', 'balance', 'corsOrigins', 'passwordHash']

const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b)

interface SectionProps {
  title: string
  /** 沒有寫就列出裡面的欄位。 */
  note?: string
  keys: (keyof Options)[]
  options: Options
  defaults: Options
  errors: FieldErrors
  children: ReactNode
}

function Section({ title, note, keys, options, defaults, errors, children }: SectionProps) {
  const changed = keys.filter((k) => !same(options[k], defaults[k])).length
  const broken = Object.keys(errors).some((e) => keys.some((k) => e.startsWith(`options.${k}`)) || (e === 'options.password' && keys.includes('username')))
  const [open, setOpen] = useState(false)
  useEffect(() => {
    if (broken) setOpen(true)
  }, [broken])
  const heading = (
    <>
      {title}
      {changed > 0 && <small>{t('改了{n}項', changed)}</small>}
    </>
  )
  return (
    <Fold title={heading} note={note ?? list(keys.filter((k) => !later.includes(k)).map((k) => optionLabels()[k]))} open={open} onToggle={setOpen}>
      {children}
    </Fold>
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
    <div className="hosts">
      <p>
        {sentences(t('{names}要先加進 hosts 檔才打得開。', list(needed)), windows ? t('用系統管理員身分打開 PowerShell，執行：') : t('在終端機執行：'))}
      </p>
      <Copyable label={t('加進 hosts 檔的指令')} text={command} />
    </div>
  )
}

/** 可以選的類型。背景程式沒有在跑時看不到專案，不用列。 */
function useTypes(current: Site['type']) {
  const { state } = useApp()
  return typeNames().filter(([type]) => type !== 'project' || current === 'project' || state?.host.online)
}

/** 換成另一種。第一次換成資料夾時先打開「列出檔案」，不然沒有 index.html 就什麼都看不到。 */
const turnInto = (a: Action, type: Action['type']): Partial<Action> => (type === 'files' && !a.folder ? { type, browse: true } : { type })

export function TypePicker({ value, onChange }: { value: Site; onChange: (part: Partial<Site>) => void }) {
  return <Segmented label={actionLabels().type} value={value.type} options={useTypes(value.type)} onChange={(type) => onChange(turnInto(value, type))} />
}

/** 填了兩個以上的目標，要決定怎麼分。 */
const isSplit = (a: Action) => a.type === 'proxy' && a.targets.filter((t) => t.trim()).length > 1

function BalanceField({ value, onChange }: { value: string; onChange: (part: Partial<Options>) => void }) {
  return <Field label={optionLabels().balance}>{(p) => <Select {...p} value={value as ReturnType<typeof balances>[number][0]} options={balances()} onChange={(balance) => onChange({ balance })} />}</Field>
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
    <section>
      <h2>{t('路徑規則')}</h2>
      <p className="fine">{t('某一段路徑要接到別的地方時才加，例如 /api 接到後端。')}</p>
      {site.rules.map((r, i) => {
        const prefix = `rules[${i}].`
        return (
          <div className="fields" key={i}>
            <Field label={t('路徑')} error={errors[`${prefix}path`]}>
              {(p) => (
                <>
                  <div className="row row-tight">
                    <Text {...p} value={r.path} placeholder={'\u200e/api'} autoCapitalize="none" onChange={(path) => set(i, { path })} />
                    <IconButton label={t('移除路徑規則{path}', r.path || i + 1)} onClick={() => onChange(site.rules.filter((_, j) => j !== i))}>
                      <Trash2 />
                    </IconButton>
                  </div>
                  {['proxy', 'project', 'files'].includes(r.type) && (
                    <Check checked={r.stripPrefix} label={t('去掉這段路徑再送出')} tip={t('{before}會變成{after}。', `${r.path || '/api'}/users`, '/users')} onChange={(stripPrefix) => set(i, { stripPrefix })} />
                  )}
                </>
              )}
            </Field>
            <Field label={t('轉到')} error={errors[`${prefix}type`]}>
              {(p) => <Select {...p} value={r.type} options={types} onChange={(type) => set(i, turnInto(r, type))} />}
            </Field>
            <ActionFields value={r} prefix={prefix} errors={errors} onChange={(part) => set(i, part)} />
          </div>
        )
      })}
      <Button tone="quiet" className="add" onClick={() => onChange([...site.rules, make()])}>
        <Plus />
        {t('加路徑規則')}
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
    <Dialog title={t('產生的 Caddyfile')} wide onClose={onClose}>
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
  const o = site.options
  const preset = state!.defaults.site.options
  // 怎麼分寫在目標下面的話，不算在這裡
  const defaults = isSplit(site) ? { ...preset, balance: o.balance } : preset
  const err = (name: string) => errors[`options.${name}`]
  const all = [site, ...site.rules].filter((a) => a.type === 'proxy')
  const section = { options: o, defaults, errors }
  const text = (name: 'dialTimeout' | 'responseTimeout' | 'streamCloseDelay' | 'maxBody', placeholder: string, tip?: string) => (
    <Field label={optionLabels()[name]} tip={tip} error={err(name)}>
      {(p) => <Text {...p} value={o[name]} placeholder={placeholder} onChange={(v) => onOptions({ [name]: v })} />}
    </Field>
  )
  return (
    <section>
      <h2>{t('進階')}</h2>
      <p className="fine">{t('平常不用改。')}</p>
      <div className="fields">
        <Section title={t('連線｜設定的分類')} keys={sections.connection} {...section}>
          <Field label={optionLabels().https}>{(p) => <Select {...p} value={o.https} options={httpsModes()} onChange={(https) => onOptions({ https })} />}</Field>
          <Field label={optionLabels().minTLS}>{(p) => <Select {...p} value={o.minTLS === 'tls1.3' ? 'tls1.3' : ''} options={tlsVersions} onChange={(minTLS) => onOptions({ minTLS })} />}</Field>
          <Field label={optionLabels().hostHeader} tip={t('伺服器說不認得這個網域時，改成目標位址。')}>
            {(p) => <Select {...p} value={o.hostHeader} options={hostModes()} onChange={(hostHeader) => onOptions({ hostHeader })} />}
          </Field>
          {o.hostHeader === 'custom' && (
            <Field label={optionLabels().hostHeaderValue} error={err('hostHeaderValue')}>
              {(p) => <Text {...p} value={o.hostHeaderValue} placeholder="localhost:5173" onChange={(hostHeaderValue) => onOptions({ hostHeaderValue })} />}
            </Field>
          )}
          {all.some((a) => a.scheme === 'https') && (
            <Field label={optionLabels().verifyTarget} tip={t('自動：這台電腦上的伺服器不檢查，外部網站才檢查。')}>
              {(p) => <Select {...p} value={o.verifyTarget} options={verifyModes()} onChange={(verifyTarget) => onOptions({ verifyTarget })} />}
            </Field>
          )}
          {!isSplit(site) && site.rules.some(isSplit) && <BalanceField value={o.balance} onChange={onOptions} />}
          {text('dialTimeout', '3s')}
          {text('responseTimeout', t('不限'))}
          {text('streamCloseDelay', t('馬上中斷'), t('改設定時，熱更新用的連線多久之後才斷。太短的話，正在開發的頁面會重新載入。'))}
          {text('maxBody', t('不限'))}
        </Section>
        <Section title={t('CORS 和標頭')} keys={sections.headers} {...section}>
          <CheckField checked={o.cors} label={optionLabels().cors} onChange={(cors) => onOptions({ cors })} />
          {o.cors && (
            <Field label={optionLabels().corsOrigins} error={err('corsOrigins')}>
              {(p) => <TextList {...p} label={t('來源')} placeholder={t('全部都允許')} add={t('再加一個來源')} values={o.corsOrigins} onChange={(corsOrigins) => onOptions({ corsOrigins })} />}
            </Field>
          )}
          <HeaderList label={optionLabels().requestHeaders} values={o.requestHeaders} errors={(i, part) => err(`requestHeaders[${i}].${part}`)} onChange={(requestHeaders) => onOptions({ requestHeaders })} />
          <HeaderList label={optionLabels().responseHeaders} values={o.responseHeaders} errors={(i, part) => err(`responseHeaders[${i}].${part}`)} onChange={(responseHeaders) => onOptions({ responseHeaders })} />
        </Section>
        <Section title={t('帳號密碼')} note={t('填了之後，要先登入才看得到')} keys={sections.access} {...section}>
          <Field label={optionLabels().username} error={err('username')}>
            {(p) => <Text {...p} value={o.username} placeholder={t('不用登入')} onChange={(username) => onOptions({ username })} />}
          </Field>
          {o.username && (
            <Field label={optionLabels().passwordHash} error={err('password')}>
              {(p) => <Text {...p} type="password" autoComplete="new-password" value={password} placeholder={o.passwordHash ? t('已設定，要換再填') : ''} onChange={onPassword} />}
            </Field>
          )}
        </Section>
        <Section title={t('其他')} keys={sections.other} {...section}>
          <CheckField checked={o.compress} label={optionLabels().compress} onChange={(compress) => onOptions({ compress })} />
          <CheckField checked={o.accessLog} label={optionLabels().accessLog} onChange={(accessLog) => onOptions({ accessLog })} />
        </Section>
        <Section title={t('自訂指令')} keys={sections.custom} {...section}>
          <Field label={optionLabels().custom} tip={t('這裡的指令會比目標先處理。')} error={err('custom')}>
            {(p) => <CodeInput {...p} value={o.custom} placeholder={'respond /health "ok"'} onChange={(custom) => onOptions({ custom })} />}
          </Field>
        </Section>
      </div>
      <div className="row">
        <Button tone="quiet" className="add" onClick={onPreview}>
          {t('看 Caddyfile')}
        </Button>
        {!same(o, defaults) && (
          <Button tone="quiet" className="add" onClick={() => onOptions(structuredClone(defaults))}>
            {t('進階設定換回預設值')}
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
    <div className="more">
      <Fold title={t('路徑規則和進階')} open={open} onToggle={setOpen}>
        <div className="form">{children}</div>
      </Fold>
    </div>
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

/** 網域的設定。新增和修改、接到專案和只有 port 的，都用同一張表單。只有 port 的可以選資料夾，之後就能從 DevDomain 啟動。 */
export function SiteForm({ site: saved, adding = false, onCreated, onCancel, suggestions }: SiteFormProps) {
  const { state, refresh, notify } = useApp()
  const defaults = state!.defaults.site
  // 密碼只有要換的時候才填，跟網域分開記
  const { draft, dirty, set, stored, discard } = useDraft({ site: saved, password: '', launch: noLaunch }, undefined, keepUp)
  const { site, password, launch } = draft
  const { form, busy, errors, submit, clear } = useSubmit([saved.id])
  const [previewing, setPreviewing] = useState(false)
  const port = adding ? 0 : launchPort(site, state!.host)
  const look = useLook(port > 0 ? launch.folder : '')
  useEditFocus(form)
  useEffect(() => {
    if (adding) form.current?.querySelector('input')?.focus({ preventScroll: true })
  }, [adding, form])
  const change = (part: Partial<Site>) => set({ site: { ...site, ...part } })
  const save = () =>
    submit(async () => {
      // 選了資料夾，就先加進專案，網域改接到那個伺服器
      const added = port > 0 && launch.folder.trim() ? await api.host.add({ ...launch, port }) : undefined
      const next: Site = added ? { ...site, type: 'project', project: added.project, server: added.server } : site
      const changed = adding || password !== '' || !same(next, saved) // 自動的網域沒有改就不用多存一筆
      const body = { site: next, password: password || undefined }
      const result = !changed ? saved : saved.id ? await api.updateSite(body) : await api.createSite(body)
      await stored(refresh)
      const [domain = ''] = result.domains
      notify(adding ? t('已新增{domain}', domain) : t('已儲存{name}', domain))
      if (added) navigate(`/project/${added.project}`) // 接下來要在專案裡面啟動
      else if (changed && !saved.id) onCreated?.(result)
    })
  const cancel = () => {
    clear()
    if (onCancel) onCancel()
    else discard()
  }

  const rest = (
    <>
      <Rules site={site} errors={errors} onChange={(rules) => change({ rules })} make={() => ({ ...structuredClone(defaults), path: '', stripPrefix: false })} />
      <Advanced site={site} password={password} errors={errors} onOptions={(part) => change({ options: { ...site.options, ...part } })} onPassword={(text) => set({ password: text })} onPreview={() => setPreviewing(true)} />
    </>
  )
  return (
    <Form form={form} dirty={dirty} adding={adding} busy={busy} errors={errors} onSubmit={() => void save()} onDiscard={cancel}>
      <section>
        <h2>{t('基本')}</h2>
        <div className="fields">
          <Field label={t('網域')} error={errors.domains}>
            {(p) => (
              <>
                <TextList {...p} label={t('網域')} placeholder="shop" add={t('再加一個網域')} values={site.domains} onChange={(domains) => change({ domains })} />
                <HostsHelp domains={site.domains} />
              </>
            )}
          </Field>
          <Field label={t('名稱')} tip={t('顯示在標題下面，也可以用來搜尋。')} error={errors.name}>
            {(p) => <Text {...p} value={site.name} placeholder={t('可以不填')} onChange={(name) => change({ name })} />}
          </Field>
        </div>
      </section>
      <section>
        <h2>{t('接到哪裡')}</h2>
        <div className="fields">
          <Field label={actionLabels().type}>
            <TypePicker value={site} onChange={change} />
          </Field>
          <ActionFields value={site} errors={errors} onChange={change} />
          {isSplit(site) && <BalanceField value={site.options.balance} onChange={(part) => change({ options: { ...site.options, ...part } })} />}
          {port > 0 && <LaunchFields value={launch} look={look} errors={errors} onChange={(part) => set({ launch: { ...launch, ...part } })} optional />}
        </div>
        {suggestions?.(change)}
      </section>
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
  return <SiteForm site={own} onCreated={(made) => navigate(`/site/${made.id}`, { replace: true, same: true })} />
}
