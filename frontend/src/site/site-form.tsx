import { type ReactNode, useEffect, useState } from 'react'
import { useDraft, useEditFocus, useSubmit } from '../hooks'
import type { Unit } from '../lib/amounts'
import { api } from '../lib/api'
import { currentOS } from '../lib/browser'
import { type Item, launchPort } from '../lib/items'
import { actionLabels, hostModes, httpsModes, optionLabels, tlsVersions } from '../lib/labels'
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
import { AmountField, Button, CheckField, CodeInput, Field, NoteField, Segmented, Select, Text, TextField } from '../ui/controls'
import { HeaderList, TextList } from '../ui/lists'
import { Copyable, Dialog } from '../ui/overlay'
import { Form, Group } from '../ui/page'
import { ActionFields } from './action-fields'
import { BalanceField, VerifyField } from './dial-fields'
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
        {sentences(t('{names}必須先加入 hosts 檔案才能開啟。', list(needed)), windows ? t('以系統管理員身分執行 PowerShell，輸入：') : t('在終端機輸入：'))}
      </p>
      <Copyable label={t('加入 hosts 檔案的指令')} text={command} />
    </div>
  )
}

export function TypePicker({ value, onChange }: { value: Site; onChange: (part: Partial<Site>) => void }) {
  return <Segmented label={actionLabels().type} value={value.type} options={useTypes(value.type)} onChange={(type) => onChange(turnInto(value, type))} />
}

/** 固定連到同一個目標時，要看哪個名稱。 */
const balanceKeys = (balance: string): [label: string, placeholder: string] | undefined => {
  if (balance === 'header') return [t('標頭名稱'), 'X-User']
  if (balance === 'query') return [t('網址參數名稱'), 'user']
  return balance === 'cookie' ? [t('cookie 名稱'), t('自動命名')] : undefined
}

/** 怎麼分，和固定連到同一個目標時要看哪個名稱。 */
function SplitFields({ value, error, onChange }: { value: Pick<Options, 'balance' | 'balanceKey'>; error?: string; onChange: (part: Partial<Options>) => void }) {
  const [label, placeholder] = balanceKeys(value.balance) ?? []
  return (
    <>
      <BalanceField value={value.balance} onChange={(balance) => onChange({ balance, balanceKey: '' })} />
      {label && <TextField wide label={label} error={error} value={value.balanceKey} placeholder={placeholder} onChange={(balanceKey) => onChange({ balanceKey })} />}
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
export function Advanced({ site, password, errors, onOptions, onPassword, onPreview }: AdvancedProps) {
  const { state } = useApp()
  const o = site.options
  const preset = state!.defaults.site.options
  // 怎麼分寫在目標下面的話，不算在這裡
  const defaults = isSplit(site) ? { ...preset, balance: o.balance, balanceKey: o.balanceKey } : preset
  const err = (name: string) => errors[`options.${name}`]
  const all = [site, ...site.rules].filter((a) => a.type === 'proxy')
  const split = splits(site).length > 0
  const forwards = [site, ...site.rules].some((a) => dials(a) || a.type === 'project')
  const group = { values: o, defaults, at: 'options.', errors, names: optionLabels(), later }
  const amount = (name: 'dialTimeout' | 'responseTimeout' | 'streamCloseDelay' | 'maxBody', units: readonly Unit[], rest: { usual?: string; none?: string; tip?: string }) => (
    <AmountField {...rest} label={optionLabels()[name]} error={err(name)} value={o[name]} units={units} onChange={(v) => onOptions({ [name]: v })} />
  )
  const text = (name: 'authURL' | 'authSignIn' | 'hostHeaderValue', placeholder: string, tip?: string) => (
    <TextField label={optionLabels()[name]} tip={tip} error={err(name)} wide value={o[name]} placeholder={placeholder} onChange={(v) => onOptions({ [name]: v })} />
  )
  return (
    <section>
      <h2>{t('進階')}</h2>
      <div className="fields">
        <Group {...group} title={t('連線｜設定的分類')} keys={sections.connection}>
          <Field label={optionLabels().https}>{(p) => <Select {...p} value={o.https} options={httpsModes()} onChange={(https) => onOptions({ https })} />}</Field>
          {o.https !== 'off' && <CertField value={o.cert} error={err('cert')} onChange={(cert) => onOptions({ cert })} />}
          <Field label={optionLabels().minTLS}>{(p) => <Select {...p} value={o.minTLS === 'tls1.3' ? 'tls1.3' : ''} options={tlsVersions} onChange={(minTLS) => onOptions({ minTLS })} />}</Field>
          <Field label={optionLabels().hostHeader} tip={t('目標伺服器不接受這個網域時，改用目標位址。')}>
            {(p) => <Select {...p} value={o.hostHeader} options={hostModes()} onChange={(hostHeader) => onOptions({ hostHeader })} />}
          </Field>
          {o.hostHeader === 'custom' && text('hostHeaderValue', 'localhost:5173')}
          {all.some((a) => a.scheme === 'https') && <VerifyField value={o.verifyTarget} onChange={(verifyTarget) => onOptions({ verifyTarget })} />}
          {!isSplit(site) && split && <SplitFields value={o} error={err('balanceKey')} onChange={onOptions} />}
          {amount('dialTimeout', ['ms', 's', 'm'], { usual: '3s' })}
          {amount('responseTimeout', ['s', 'm', 'h'], { none: t('不限') })}
          {amount('streamCloseDelay', ['s', 'm', 'h'], { none: t('立即中斷'), tip: t('修改設定後，WebSocket 連線保留的時間。過短會使開發中的頁面重新載入。') })}
          {amount('maxBody', ['KB', 'MB', 'GB'], { none: t('不限') })}
        </Group>
        {forwards && (
          <Group {...group} title={t('故障處理')} note={split ? undefined : optionLabels().waitFor} keys={sections.failure}>
            <FailureFields options={o} split={split} error={err} onChange={onOptions} />
          </Group>
        )}
        <Group {...group} title={t('CORS 和標頭')} keys={sections.headers}>
          <CheckField checked={o.cors} label={optionLabels().cors} onChange={(cors) => onOptions({ cors })} />
          {o.cors && (
            <Field label={optionLabels().corsOrigins} error={err('corsOrigins')}>
              {(p) => <TextList {...p} label={t('來源')} placeholder={t('全部允許')} add={t('新增來源')} values={o.corsOrigins} onChange={(corsOrigins) => onOptions({ corsOrigins })} />}
            </Field>
          )}
          <HeaderList label={optionLabels().requestHeaders} values={o.requestHeaders} errors={(i, part) => err(`requestHeaders[${i}].${part}`)} onChange={(requestHeaders) => onOptions({ requestHeaders })} />
          <HeaderList label={optionLabels().responseHeaders} values={o.responseHeaders} errors={(i, part) => err(`responseHeaders[${i}].${part}`)} onChange={(responseHeaders) => onOptions({ responseHeaders })} />
        </Group>
        <Group {...group} title={t('登入')} note={t('帳號密碼、登入服務')} keys={sections.access} also={['password']}>
          <Field label={optionLabels().username} error={err('username')}>
            {(p) => <Text {...p} value={o.username} placeholder={t('不需登入')} onChange={(username) => onOptions({ username })} />}
          </Field>
          {o.username && (
            <Field label={optionLabels().passwordHash} error={err('password')}>
              {(p) => <Text {...p} type="password" autoComplete="new-password" value={password} placeholder={o.passwordHash ? t('已設定，變更時才需填寫') : ''} onChange={onPassword} />}
            </Field>
          )}
          {text('authURL', t('不使用'), t('每個請求先經過這個網址驗證，傳回 2xx 才放行。支援 Authelia 和 oauth2-proxy，例如 {example}。', 'http://localhost:9091/api/authz/forward-auth'))}
          {o.authURL && (
            <>
              <Field label={optionLabels().authHeaders} tip={t('將登入服務傳回的標頭轉送給目標。變更名稱時，請填寫 {example}。', 'X-Auth-Request-User>Remote-User')} error={err('authHeaders')}>
                {(p) => <TextList {...p} label={t('標頭')} placeholder="Remote-User" add={t('新增標頭')} values={o.authHeaders} onChange={(authHeaders) => onOptions({ authHeaders })} />}
              </Field>
              <Field label={optionLabels().authSkip} tip={t('不需登入即可瀏覽，例如登入頁。')} error={err('authSkip')}>
                {(p) => <TextList {...p} label={t('路徑')} placeholder="/oauth2/*" add={t('新增路徑')} values={o.authSkip} onChange={(authSkip) => onOptions({ authSkip })} />}
              </Field>
              {text('authSignIn', t('依登入服務的回應'), t('{url} 會取代為原本的網址，例如 {example}。', '{url}', '/oauth2/sign_in?rd={url}'))}
            </>
          )}
        </Group>
        <Group {...group} title={t('其他')} keys={sections.other}>
          <CheckField checked={o.compress} label={optionLabels().compress} onChange={(compress) => onOptions({ compress })} />
          <CheckField checked={o.accessLog} label={optionLabels().accessLog} onChange={(accessLog) => onOptions({ accessLog })} />
        </Group>
        <Group {...group} title={t('自訂指令')} keys={sections.custom}>
          <Field label={optionLabels().custom} tip={t('在目標之前執行的 Caddyfile 指令。')} error={err('custom')}>
            {(p) => <CodeInput {...p} value={o.custom} placeholder={'respond /health "ok"'} onChange={(custom) => onOptions({ custom })} />}
          </Field>
        </Group>
      </div>
      <div className="row">
        <Button tone="quiet" className="add" onClick={onPreview}>
          {t('檢視 Caddyfile')}
        </Button>
        {!same(o, defaults) && (
          <Button tone="quiet" className="add" onClick={() => onOptions(structuredClone(defaults))}>
            {t('還原進階設定的預設值')}
          </Button>
        )}
      </div>
    </section>
  )
}

/** 「模擬」分頁：試不同的情況用的，跟網域接到哪裡分開。一種一張卡片，打開才看得到細項。 */
function Tools({ site, errors, onOptions }: Pick<AdvancedProps, 'site' | 'errors' | 'onOptions'>) {
  const o = site.options
  const filter = { options: o, errors, onChange: onOptions }
  return (
    <div className="apart">
      <MockList values={o.mocks} errors={errors} onChange={(mocks) => onOptions({ mocks })} />
      <ReplaceFields {...filter} />
      <ErrorPages values={o.errorPages} errors={errors} onChange={(errorPages) => onOptions({ errorPages })} />
      <div className="fields">
        <NetworkFields {...filter} />
      </div>
      <div className="fields">
        <LimitFields {...filter} />
      </div>
      <div className="fields">
        <CacheFields {...filter} site={site.id} />
      </div>
      <div className="fields">
        <MirrorFields {...filter} />
      </div>
    </div>
  )
}

/** 「設定」和「模擬」改的是同一筆網域。有錯的欄位在另一個分頁時，這裡看不到，要說是哪一個分頁的什麼。 */
export function withHidden(errors: FieldErrors, tools: boolean): FieldErrors {
  const inTools = (field: string) => /^options\.(mocks|network|limit|cache|mirror|replace|errorPages)/.test(field)
  const hidden = Object.entries(errors).find(([field]) => field !== 'other' && inTools(field) !== tools)
  if (!hidden || errors.other) return errors
  return { ...errors, other: t('「{tab}」分頁有欄位需要修改：{why}', tools ? t('設定') : t('模擬｜分頁的名稱'), hidden[1]) }
}

interface SiteFormProps {
  /** 沒有 id 的還沒存過。 */
  site: Site
  /** 用「新增」頁打開的。 */
  adding?: boolean
  /** 只要「模擬」分頁的那幾項。 */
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
  const port = adding ? 0 : launchPort(site, state!.host)
  const joins = port > 0 && launch.folder.trim() !== '' // 選了資料夾的，會先加成專案
  const { form, busy, errors: found, submit, clear } = useSubmit([saved.id], { value: draft, ask: () => [api.check('site', { site, password: password || undefined }), ...(joins ? [api.host.check('add', { ...launch, port })] : [])] })
  const errors = withHidden(found, tools)
  const [previewing, setPreviewing] = useState(false)
  const look = useLook(port > 0 ? launch.folder : '')
  useEditFocus(form)
  useEffect(() => {
    if (adding) form.current?.querySelector('input')?.focus({ preventScroll: true })
  }, [adding, form])
  const change = (part: Partial<Site>) => set({ site: { ...site, ...part } })
  const save = () =>
    submit(async () => {
      // 選了資料夾，就先加進專案，網域改接到那個伺服器
      const added = joins ? await api.host.add({ ...launch, port }) : undefined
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
  return (
    <Form form={form} dirty={dirty} adding={adding} busy={busy} errors={errors} onSubmit={() => void save()} onDiscard={cancel}>
      <section>
        <h2>{t('基本')}</h2>
        <div className="fields">
          <Field label={t('網域')} error={errors.domains}>
            {(p) => (
              <>
                <TextList {...p} label={t('網域')} placeholder="shop" add={t('新增網域')} values={site.domains} onChange={(domains) => change({ domains })} />
                <HostsHelp domains={site.domains} />
              </>
            )}
          </Field>
          <NoteField value={site.name} error={errors.name} onChange={(name) => change({ name })} />
        </div>
      </section>
      <section>
        <h2>{t('目的地')}</h2>
        <div className="fields">
          <Field label={actionLabels().type}>
            <TypePicker value={site} onChange={change} />
          </Field>
          <ActionFields value={site} site={site} errors={errors} onChange={change} />
          {isSplit(site) && <SplitFields value={site.options} error={errors['options.balanceKey']} onChange={onOptions} />}
          {port > 0 && <LaunchFields value={launch} look={look} errors={errors} onChange={(part) => set({ launch: { ...launch, ...part } })} optional />}
        </div>
        {suggestions?.(change)}
      </section>
      <Rules site={site} errors={errors} onChange={(rules) => change({ rules })} make={() => ({ ...structuredClone(defaults), path: '', exact: false, when: [], stripPrefix: false, rewrite: '' })} />
      <Advanced site={site} password={password} errors={errors} onOptions={onOptions} onPassword={(text) => set({ password: text })} onPreview={() => setPreviewing(true)} />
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

/** 「模擬」分頁。 */
export const DomainTools = ({ item }: { item: Item }) => <DomainForm item={item} tools />
