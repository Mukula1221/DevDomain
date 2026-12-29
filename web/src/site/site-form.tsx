import { type ReactNode, useEffect, useState } from 'react'
import { useDraft, useEditFocus, useSubmit } from '../hooks'
import { api } from '../lib/api'
import { currentOS } from '../lib/browser'
import { type Item, launchPort } from '../lib/items'
import { actionLabels, balances, hostModes, httpsModes, optionLabels, tlsVersions, verifyModes } from '../lib/labels'
import { list, sentences, t } from '../lib/lang'
import { noLaunch } from '../lib/launch'
import { type FieldErrors, messageOf } from '../lib/problems'
import { mainServer } from '../lib/projects'
import { same } from '../lib/same'
import { dials, domainsNeedingHosts, keepUp, siteOfProject } from '../lib/sites'
import { isSplit, splits } from '../lib/targets'
import type { Options, Site } from '../lib/types'
import { navigate } from '../router'
import { useApp } from '../state'
import { Button, CheckField, CodeInput, Field, Segmented, Select, Text } from '../ui/controls'
import { HeaderList, TextList } from '../ui/lists'
import { Copyable, Dialog } from '../ui/overlay'
import { Fold, Form } from '../ui/page'
import { ActionFields } from './action-fields'
import { ErrorPages } from './error-pages'
import { FailureFields } from './failure-fields'
import { CacheFields, LimitFields, MirrorFields, NetworkFields, ReplaceFields } from './filter-fields'
import { LaunchFields, useLook } from './launch-fields'
import { MockList } from './mocks'
import { CertField } from './own-cert'
import { Rules } from './rules'
import { turnInto, useTypes } from './types'

const sections = {
  connection: ['https', 'cert', 'minTLS', 'hostHeader', 'hostHeaderValue', 'verifyTarget', 'balance', 'balanceKey', 'dialTimeout', 'responseTimeout', 'streamCloseDelay', 'maxBody'],
  failure: ['waitFor', 'retryAfter', 'maxFails', 'failStatus', 'healthPath', 'healthEvery', 'healthTimeout', 'healthStatus'],
  headers: ['cors', 'corsOrigins', 'requestHeaders', 'responseHeaders'],
  access: ['username', 'passwordHash', 'authURL', 'authHeaders', 'authSkip', 'authSignIn'],
  other: ['compress', 'accessLog'],
  custom: ['custom'],
} satisfies Record<string, (keyof Options)[]>

/** 改了別的才會出現的欄位。 */
const later: (keyof Options)[] = ['hostHeaderValue', 'verifyTarget', 'balance', 'balanceKey', 'healthEvery', 'healthTimeout', 'healthStatus', 'corsOrigins', 'passwordHash', 'authHeaders', 'authSkip', 'authSignIn']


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
  return (
    <Fold title={title} note={note ?? list(keys.filter((k) => !later.includes(k)).map((k) => optionLabels()[k]))} changed={changed} broken={broken}>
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


export function TypePicker({ value, onChange }: { value: Site; onChange: (part: Partial<Site>) => void }) {
  return <Segmented label={actionLabels().type} value={value.type} options={useTypes(value.type)} onChange={(type) => onChange(turnInto(value, type))} />
}

/** 固定連到同一個目標時，要看哪個名稱。 */
const balanceKeys = (balance: string): [label: string, placeholder: string] | undefined => {
  if (balance === 'header') return [t('看哪個標頭'), 'X-User']
  if (balance === 'query') return [t('看哪個網址參數'), 'user']
  return balance === 'cookie' ? [t('cookie 的名稱'), t('自動取名')] : undefined
}

function BalanceField({ value, error, onChange }: { value: Pick<Options, 'balance' | 'balanceKey'>; error?: string; onChange: (part: Partial<Options>) => void }) {
  const [label, placeholder] = balanceKeys(value.balance) ?? []
  return (
    <>
      <Field label={optionLabels().balance}>{(p) => <Select {...p} value={value.balance as ReturnType<typeof balances>[number][0]} options={balances()} onChange={(balance) => onChange({ balance, balanceKey: '' })} />}</Field>
      {label && (
        <Field label={label} error={error}>
          {(p) => <Text {...p} value={value.balanceKey} placeholder={placeholder} autoCapitalize="none" onChange={(balanceKey) => onChange({ balanceKey })} />}
        </Field>
      )}
    </>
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
  const defaults = isSplit(site) ? { ...preset, balance: o.balance, balanceKey: o.balanceKey } : preset
  const err = (name: string) => errors[`options.${name}`]
  const all = [site, ...site.rules].filter((a) => a.type === 'proxy')
  const split = splits(site).length > 0
  const forwards = [site, ...site.rules].some((a) => dials(a) || a.type === 'project')
  const section = { options: o, defaults, errors }
  const text = (name: 'authURL' | 'authSignIn' | 'dialTimeout' | 'responseTimeout' | 'streamCloseDelay' | 'maxBody', placeholder: string, tip?: string) => (
    <Field label={optionLabels()[name]} tip={tip} error={err(name)}>
      {(p) => <Text {...p} className={name.startsWith('auth') ? undefined : 'input-short'} value={o[name]} placeholder={placeholder} onChange={(v) => onOptions({ [name]: v })} />}
    </Field>
  )
  return (
    <section>
      <h2>{t('進階')}</h2>
      <p className="fine">{t('平常不用改。')}</p>
      <div className="fields">
        <Section title={t('連線｜設定的分類')} keys={sections.connection} {...section}>
          <Field label={optionLabels().https}>{(p) => <Select {...p} value={o.https} options={httpsModes()} onChange={(https) => onOptions({ https })} />}</Field>
          {o.https !== 'off' && <CertField value={o.cert} error={err('cert')} onChange={(cert) => onOptions({ cert })} />}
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
          {!isSplit(site) && split && <BalanceField value={o} error={err('balanceKey')} onChange={onOptions} />}
          {text('dialTimeout', '3s')}
          {text('responseTimeout', t('不限'))}
          {text('streamCloseDelay', t('馬上中斷'), t('改設定時，熱更新用的連線多久之後才斷。太短的話，正在開發的頁面會重新載入。'))}
          {text('maxBody', t('不限'))}
        </Section>
        {forwards && (
          <Section title={t('目標壞掉時')} note={split ? undefined : optionLabels().waitFor} keys={sections.failure} {...section}>
            <FailureFields options={o} split={split} error={err} onChange={onOptions} />
          </Section>
        )}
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
        <Section title={t('登入')} note={t('帳號密碼，或先問過登入服務')} keys={sections.access} {...section}>
          <Field label={optionLabels().username} error={err('username')}>
            {(p) => <Text {...p} value={o.username} placeholder={t('不用登入')} onChange={(username) => onOptions({ username })} />}
          </Field>
          {o.username && (
            <Field label={optionLabels().passwordHash} error={err('password')}>
              {(p) => <Text {...p} type="password" autoComplete="new-password" value={password} placeholder={o.passwordHash ? t('已設定，要換再填') : ''} onChange={onPassword} />}
            </Field>
          )}
          {text('authURL', t('不用問'), t('每個請求都先問這個網址，回答 2xx 才放行。Authelia 和 oauth2-proxy 都可以，例如 {example}。', 'http://localhost:9091/api/authz/forward-auth'))}
          {o.authURL && (
            <>
              <Field label={optionLabels().authHeaders} tip={t('登入服務用標頭說是誰，照樣交給目標。瀏覽器自己帶的會先拿掉。要換名稱就寫 {example}。', 'X-Auth-Request-User>Remote-User')} error={err('authHeaders')}>
                {(p) => <TextList {...p} label={t('標頭')} placeholder="Remote-User" add={t('再加一個標頭')} values={o.authHeaders} onChange={(authHeaders) => onOptions({ authHeaders })} />}
              </Field>
              <Field label={optionLabels().authSkip} tip={t('不用登入就看得到，例如登入頁自己。')} error={err('authSkip')}>
                {(p) => <TextList {...p} label={t('路徑')} placeholder="/oauth2/*" add={t('再加一個路徑')} values={o.authSkip} onChange={(authSkip) => onOptions({ authSkip })} />}
              </Field>
              {text('authSignIn', t('照登入服務的回答'), t('{url} 會換成原本要看的網址，例如 {example}。', '{url}', '/oauth2/sign_in?rd={url}'))}
            </>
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

/** 「測試」分頁：試不同的情況用的，跟網域接到哪裡分開。一種一張卡片，打開才看得到細項。 */
function Tools({ site, errors, onOptions }: Pick<AdvancedProps, 'site' | 'errors' | 'onOptions'>) {
  const o = site.options
  const filter = { options: o, errors, onChange: onOptions }
  const all = [
    <MockList values={o.mocks} errors={errors} onChange={(mocks) => onOptions({ mocks })} />,
    <NetworkFields {...filter} />,
    <LimitFields {...filter} />,
    <CacheFields {...filter} site={site.id} />,
    <MirrorFields {...filter} />,
    <ReplaceFields {...filter} />,
    <ErrorPages values={o.errorPages} errors={errors} onChange={(errorPages) => onOptions({ errorPages })} />,
  ]
  return (
    <section>
      <p className="fine">{t('試不同的情況時用，平常不用打開。開著的會寫在標題下面。')}</p>
      <div className="apart">
        {all.map((one, i) => (
          <div key={i} className="fields">
            {one}
          </div>
        ))}
      </div>
    </section>
  )
}

/** 新增時先收起來，常用的才不用捲動。裡面有欄位要修改時會自己打開。 */
function More({ errors, children }: { errors: FieldErrors; children: ReactNode }) {
  return (
    <div className="more">
      <Fold title={t('路徑規則和進階')} broken={Object.keys(errors).some((e) => /^(rules|options)\b/.test(e))}>
        <div className="form">{children}</div>
      </Fold>
    </div>
  )
}

/** 「設定」和「測試」改的是同一筆網域。有錯的欄位在另一個分頁時，這裡看不到，要說是哪一個分頁的什麼。 */
export function withHidden(errors: FieldErrors, tools: boolean): FieldErrors {
  const inTools = (field: string) => /^options\.(mocks|network|limit|cache|mirror|replace|errorPages)/.test(field)
  const hidden = Object.entries(errors).find(([field]) => field !== 'other' && inTools(field) !== tools)
  if (!hidden || errors.other) return errors
  return { ...errors, other: t('「{tab}」分頁有地方要改：{why}', tools ? t('設定') : t('測試｜分頁的名稱'), hidden[1]) }
}

interface SiteFormProps {
  /** 沒有 id 的還沒存過。 */
  site: Site
  /** 用「新增」頁打開的。 */
  adding?: boolean
  /** 只要「測試」分頁的那幾項。 */
  tools?: boolean
  /** 存了一筆新的。 */
  onCreated?: (site: Site) => void
  onCancel?: () => void
  /** 放在目標下面，例如現在開著的 server。 */
  suggestions?: (choose: (part: Partial<Site>) => void) => ReactNode
}

/** 網域的設定。新增和修改、接到專案和只有 port 的，都用同一張表單。只有 port 的可以選資料夾，之後就能從 DevDomain 啟動。 */
export function SiteForm({ site: saved, adding = false, tools = false, onCreated, onCancel, suggestions }: SiteFormProps) {
  const { state, refresh, notify } = useApp()
  const defaults = state!.defaults.site
  // 密碼只有要換的時候才填，跟網域分開記
  const { draft, dirty, set, stored, discard } = useDraft({ site: saved, password: '', launch: noLaunch }, undefined, keepUp)
  const { site, password, launch } = draft
  const { form, busy, errors: found, submit, clear } = useSubmit([saved.id])
  const errors = withHidden(found, tools)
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

  const onOptions = (part: Partial<Options>) => change({ options: { ...site.options, ...part } })
  if (tools)
    return (
      <Form form={form} dirty={dirty} busy={busy} errors={errors} onSubmit={() => void save()} onDiscard={cancel}>
        <Tools site={site} errors={errors} onOptions={onOptions} />
      </Form>
    )
  const rest = (
    <>
      <Rules site={site} errors={errors} onChange={(rules) => change({ rules })} make={() => ({ ...structuredClone(defaults), path: '', exact: false, when: [], stripPrefix: false, rewrite: '' })} />
      <Advanced site={site} password={password} errors={errors} onOptions={onOptions} onPassword={(text) => set({ password: text })} onPreview={() => setPreviewing(true)} />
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
          <ActionFields value={site} site={site} errors={errors} onChange={change} />
          {isSplit(site) && <BalanceField value={site.options} error={errors['options.balanceKey']} onChange={onOptions} />}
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
export function DomainForm({ item: { site, project, domain }, tools }: { item: Item; tools?: boolean }) {
  const { state } = useApp()
  if (site) return <SiteForm site={site} tools={tools} />
  const made = (s: Site) => navigate(`/site/${s.id}${tools ? '/try' : ''}`, { replace: true, same: true })
  return <SiteForm site={siteOfProject(state!.defaults.site, project!, mainServer(project!)?.path ?? '', domain)} tools={tools} onCreated={made} />
}

/** 「測試」分頁。 */
export const DomainTools = ({ item }: { item: Item }) => <DomainForm item={item} tools />
