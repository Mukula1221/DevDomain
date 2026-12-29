import { type ReactNode, useEffect } from 'react'
import { same } from '../lib/same'
import { useDraft, useSubmit } from '../hooks'
import { api } from '../lib/api'
import { mailFields } from '../lib/edge'
import { alertKinds, alertPlaces, logLevels, protocolNames, settingLabels } from '../lib/labels'
import { t } from '../lib/lang'
import { type Section, sections } from '../lib/places'
import type { FieldErrors } from '../lib/problems'
import type { AppState, HostSettings, Settings } from '../lib/types'
import { navigate } from '../router'
import { useApp } from '../state'
import { Appearance } from '../ui/appearance'
import { Button, Check, CheckField, CodeInput, Field, NumberInput, Select, Text } from '../ui/controls'
import { Fold, Form, Head, Tabs } from '../ui/page'
import { Backup } from './backup'
import { Certificate } from './cert'
import { History } from './history'
import { PasswordSettings } from './password'
import { CaddyVersion, OwnVersion } from './version'

const titles = (): Record<Section, string> => ({ look: t('外觀和語言'), auto: t('自動接上'), alerts: t('通知'), cert: t('憑證'), password: t('密碼'), version: t('版本'), backup: t('備份'), advanced: t('進階') })

interface GroupProps {
  draft: Settings
  errors: FieldErrors
  set: (part: Partial<Settings>) => void
}

/** 時間和大小都很短，格子不用拉滿。 */
function TextSetting({ name, placeholder, tip, wide, draft, errors, set }: GroupProps & { name: keyof Settings; placeholder: string; tip?: string; wide?: boolean }) {
  return (
    <Field label={settingLabels()[name]} tip={tip} error={errors[`settings.${name}`]}>
      {(p) => <Text {...p} className={wide ? undefined : 'input-short'} value={`${draft[name]}`} placeholder={placeholder} onChange={(v) => set({ [name]: v })} />}
    </Field>
  )
}

/** 平常收起來的一組，看得到裡面有什麼、改了幾項。 */
function Group({ title, note, keys, draft, errors, children }: { title: string; note: string; keys: (keyof Settings)[]; draft: Settings; errors: FieldErrors; children: ReactNode }) {
  const { settings: usual } = useApp().state!.defaults
  return (
    <Fold title={title} note={note} changed={keys.filter((k) => !same(draft[k], usual[k])).length} broken={keys.some((k) => errors[`settings.${k}`])}>
      {children}
    </Fold>
  )
}

function NumberSetting({ name, tip, draft, errors, set }: GroupProps & { name: 'logKeep' | 'historyKeep' | 'updateCheckHours' | 'statsDays' | 'statsPaths' | 'eventKeep' | 'inspectKeep' | 'forwardRecent' | 'alertTries' | 'benchClients' | 'benchKeep'; tip?: string }) {
  return (
    <Field label={settingLabels()[name]} tip={tip} error={errors[`settings.${name}`]}>
      {(p) => <NumberInput {...p} min={0} value={draft[name]} onChange={(v) => set({ [name]: v })} />}
    </Field>
  )
}

export function Advanced({ app, ...group }: GroupProps & { app: AppState['app'] }) {
  const { run, isBusy } = useApp()
  const { draft, errors, set } = group
  const err = (name: keyof Settings) => errors[`settings.${name}`]
  const fold = { draft, errors }
  return (
    <section>
      <p className="fine">{t('平常不用改。')}</p>
      <div className="fields">
        <Group {...fold} title={t('連線｜設定的分類')} note={t('通訊協定、逾時、連回這台電腦的位址')} keys={['protocols', 'idleTimeout', 'readHeaderTimeout', 'readBodyTimeout', 'writeTimeout', 'maxHeaderSize', 'gracePeriod', 'hostAddress']}>
          <Field label={settingLabels().protocols} error={err('protocols')}>
            <div className="checks">
              {protocolNames.map(([v, name]) => (
                <Check key={v} label={name} checked={draft.protocols.includes(v)} onChange={(on) => set({ protocols: on ? [...draft.protocols, v] : draft.protocols.filter((x) => x !== v) })} />
              ))}
            </div>
          </Field>
          <TextSetting {...group} name="idleTimeout" placeholder={t('不限')} />
          <TextSetting {...group} name="readHeaderTimeout" placeholder={t('不限')} />
          <TextSetting {...group} name="readBodyTimeout" placeholder={t('不限')} />
          <TextSetting {...group} name="writeTimeout" placeholder={t('不限')} />
          <TextSetting {...group} name="maxHeaderSize" placeholder="1MB" />
          <TextSetting {...group} name="gracePeriod" placeholder={t('一直等')} tip={t('時間到還沒結束的連線會被中斷。')} />
          <Field label={settingLabels().hostAddress} tip={t('container 用這個位址連到你的伺服器。通常不用改。')} error={err('hostAddress')}>
            {(p) => (
              <div className="row row-tight">
                <Text {...p} value={draft.hostAddress} placeholder={t('自動（{address}）', app.hostAddress)} onChange={(hostAddress) => set({ hostAddress })} />
                <Button busy={isBusy('detect')} onClick={() => run('detect', api.detectHost, { done: t('已重新偵測') })}>
                  {t('重新偵測')}
                </Button>
              </div>
            )}
          </Field>
        </Group>
        <Group {...fold} title={t('憑證')} note={t('名稱、多久換一次')} keys={['caName', 'certLifetime', 'intermediateLifetime', 'issuedLifetime', 'downloadLifetime', 'certWarn']}>
          <TextSetting {...group} wide name="caName" placeholder="DevDomain Local CA" tip={t('只有下次重新產生根憑證時才會用到。')} />
          <TextSetting {...group} name="certLifetime" placeholder="12h" />
          <TextSetting {...group} name="intermediateLifetime" placeholder="7d" tip={t('要比網站憑證長。')} />
          <TextSetting {...group} name="issuedLifetime" placeholder="30d" />
          <TextSetting {...group} name="downloadLifetime" placeholder="365d" />
          <TextSetting {...group} name="certWarn" placeholder="14d" tip={t('填 0 就不提醒。')} />
        </Group>
        <Group {...fold} title={t('用手機看')} note={t('多久之後關掉、開在哪個位址')} keys={['shareFor', 'shareAddress']}>
          <TextSetting {...group} name="shareFor" placeholder="1h" />
          <TextSetting {...group} wide name="shareAddress" placeholder={t('自動')} tip={t('找不到手機連得到的位址，或找錯了才要填。')} />
        </Group>
        <Group {...fold} title={t('記錄檔')} note={t('記多細、保留多少')} keys={['logLevel', 'logMaxSize', 'logKeep', 'historyKeep', 'statsDays', 'statsPaths', 'eventMaxSize', 'eventKeep', 'forwardRecent']}>
          <Field label={settingLabels().logLevel} error={err('logLevel')}>
            {(p) => <Select {...p} value={draft.logLevel as ReturnType<typeof logLevels>[number][0]} options={logLevels()} onChange={(logLevel) => set({ logLevel })} />}
          </Field>
          <TextSetting {...group} name="logMaxSize" placeholder="5MB" />
          <NumberSetting {...group} name="logKeep" />
          <NumberSetting {...group} name="historyKeep" />
          <NumberSetting {...group} name="statsDays" />
          <NumberSetting {...group} name="statsPaths" />
          <TextSetting {...group} name="eventMaxSize" placeholder="1MB" />
          <NumberSetting {...group} name="eventKeep" />
          <NumberSetting {...group} name="forwardRecent" />
        </Group>
        <Group {...fold} title={t('記下的內容、快取和假回應')} note={t('放在記憶體裡，放不下時先丟最舊的')} keys={['inspectFor', 'inspectKeep', 'inspectBody', 'inspectMemory', 'cacheSize', 'mockSize', 'holdSize']}>
          <TextSetting {...group} name="inspectFor" placeholder="1h" />
          <NumberSetting {...group} name="inspectKeep" />
          <TextSetting {...group} name="inspectBody" placeholder="512KB" />
          <TextSetting {...group} name="inspectMemory" placeholder="64MB" />
          <TextSetting {...group} name="cacheSize" placeholder="100MB" />
          <TextSetting {...group} name="mockSize" placeholder="256KB" />
          <TextSetting {...group} name="holdSize" placeholder="10MB" tip={t('複製請求和用正規表示式取代文字時，要先收下整個內容。')} />
        </Group>
        <Group {...fold} title={t('量速度')} note={t('最多幾個人、最久多久')} keys={['benchClients', 'benchTime', 'benchTimeout', 'benchKeep']}>
          <NumberSetting {...group} name="benchClients" />
          <TextSetting {...group} name="benchTime" placeholder="1m" />
          <TextSetting {...group} name="benchTimeout" placeholder="10s" />
          <NumberSetting {...group} name="benchKeep" />
        </Group>
        <Group {...fold} title={t('自訂 Caddyfile')} note={t('全域選項、其他網域')} keys={['globalOptions', 'extraCaddyfile']}>
          <Field label={settingLabels().globalOptions} tip={t('寫在 Caddyfile 最上面大括號裡的內容。')} error={err('globalOptions')}>
            {(p) => <CodeInput {...p} value={draft.globalOptions} placeholder="default_sni shop.localhost" onChange={(globalOptions) => set({ globalOptions })} />}
          </Field>
          <Field label={settingLabels().extraCaddyfile} tip={t('現成的 Caddyfile 可以直接貼在這裡。')} error={err('extraCaddyfile')}>
            {(p) => <CodeInput {...p} value={draft.extraCaddyfile} placeholder={'old.localhost {\n\trespond "hi"\n}'} onChange={(extraCaddyfile) => set({ extraCaddyfile })} />}
          </Field>
        </Group>
      </div>
    </section>
  )
}

function AutoSettings({ draft, errors, set }: { draft: HostSettings; errors: FieldErrors; set: (part: Partial<HostSettings>) => void }) {
  const text = (name: 'checkEvery' | 'keepChoice' | 'stopWait' | 'logSize' | 'containerEvery', label: string, placeholder: string, tip?: string) => (
    <Field label={label} tip={tip} error={errors[`host.${name}`]}>
      {(p) => <Text {...p} className="input-short" value={draft[name]} placeholder={placeholder} onChange={(v) => set({ [name]: v })} />}
    </Field>
  )
  const broken = (...names: (keyof HostSettings)[]) => names.some((name) => errors[`host.${name}`])
  return (
    <>
      <div className="fields">
        <CheckField checked={draft.containers} label={t('container 也自動有網域')} tip={t('用 docker 或 podman 開的網站，會多一個 https 網域。')} onChange={(containers) => set({ containers })} />
        {draft.containers && text('containerEvery', t('多久看一次 container'), '10s')}
      </div>
      <section>
        <h2>{t('進階')}</h2>
        <p className="fine">{t('平常不用改。')}</p>
        <div className="fields">
          <Fold title={t('檢查和停止')} note={t('多久檢查一次、最多等多久')} broken={broken('checkEvery', 'keepChoice', 'stopWait')}>
            {text('checkEvery', t('多久檢查一次伺服器'), '1s')}
            {text('keepChoice', t('分支停掉多久後換回主資料夾'), '30s')}
            {text('stopWait', t('停止伺服器時最多等多久'), '10s', t('時間到還沒結束就強制關掉。'))}
          </Fold>
          <Fold title={t('伺服器 log')} note={t('保留幾次、每次最大')} broken={broken('logRuns', 'logSize')}>
            <Field label={t('伺服器 log 保留幾次')} error={errors['host.logRuns']}>
              {(p) => <NumberInput {...p} min={1} max={100} value={draft.logRuns} onChange={(logRuns) => set({ logRuns })} />}
            </Field>
            {text('logSize', t('伺服器 log 每次最大'), '5MB')}
          </Fold>
        </div>
      </section>
    </>
  )
}

/** 網址要去哪裡拿。 */
const alertTips = (): Record<Settings['alertTo'], string | undefined> => ({
  '': undefined,
  slack: t('在 Slack 的 app 設定打開 Incoming Webhooks，把網址貼過來。'),
  teams: t('在 Teams 的 Workflows 用 Send webhook alerts to a channel 建立，把網址貼過來。'),
  discord: t('在頻道設定的整合建立 webhook，把網址貼過來。'),
  json: t('會送一份 JSON 過去。http 只能是 localhost。'),
})

/** saved 是存著的，裡面的網址只是一個記號。 */
export function AlertSettings({ saved, ...group }: GroupProps & { saved: Settings }) {
  const { run, isBusy } = useApp()
  const { draft, errors, set } = group
  const err = (name: keyof Settings) => errors[`settings.${name}`]
  const kept = draft.alertTo === saved.alertTo ? saved.alertUrl : '' // 換了地方，原本的網址就不能用
  const untouched = kept !== '' && draft.alertUrl === kept
  return (
    <div className="fields">
      <Field label={settingLabels().alertTo} error={err('alertTo')}>
        {(p) => <Select {...p} value={draft.alertTo} options={alertPlaces()} onChange={(alertTo) => set({ alertTo, alertUrl: alertTo === saved.alertTo ? saved.alertUrl : '' })} />}
      </Field>
      {draft.alertTo && (
        <>
          <Field label={settingLabels().alertUrl} tip={alertTips()[draft.alertTo]} error={err('alertUrl')}>
            {(p) => (
              <div className="row row-tight">
                <Text {...p} type="password" autoComplete="new-password" value={untouched ? '' : draft.alertUrl} placeholder={untouched ? t('已設定，要換再填') : 'https://'} onChange={(url) => set({ alertUrl: url || kept })} />
                <Button busy={isBusy('test-alert')} disabled={!draft.alertUrl} onClick={() => run('test-alert', () => api.testAlert(draft.alertTo, draft.alertUrl), { done: t('已送出，看看有沒有收到') })}>
                  {t('送一則測試')}
                </Button>
              </div>
            )}
          </Field>
          <Field label={settingLabels().alertOn} tip={t('有好幾個目標的網域，才看得出目標壞掉。')} error={err('alertOn')}>
            <div className="checks">
              {alertKinds().map(([kind, name]) => (
                <Check key={kind} label={name} checked={draft.alertOn.includes(kind)} onChange={(on) => set({ alertOn: on ? [...draft.alertOn, kind] : draft.alertOn.filter((x) => x !== kind) })} />
              ))}
            </div>
          </Field>
          <TextSetting {...group} name="alertGroup" placeholder="5m" />
          <NumberSetting {...group} name="alertTries" />
        </>
      )}
    </div>
  )
}

const sectionOf = (field: string): Section => (field.startsWith('host.') ? 'auto' : field.startsWith('settings.alert') ? 'alerts' : field === 'settings.updateCheckHours' ? 'version' : field === 'settings.loginFor' ? 'password' : 'advanced')

/** 整頁共用一份草稿，換到別的分類再回來，改到一半的還在。 */
function SettingsForm({ section, settings, host, app }: { section: Section; settings: Settings; host: HostSettings | null; app: AppState['app'] }) {
  const { state, refresh, notify } = useApp()
  const { draft, dirty, set, stored, discard } = useDraft({ settings, host }, '/settings')
  const { form, busy, errors, submit, clear } = useSubmit([''], section)
  const wrong = Object.keys(errors).find((field) => field !== 'other')
  useEffect(() => {
    if (wrong) navigate(`/settings/${sectionOf(wrong)}`) // 有錯的欄位可能在別的分類
  }, [wrong])
  const group: GroupProps = { draft: draft.settings, errors, set: (part) => set({ settings: { ...draft.settings, ...part } }) }

  const save = () =>
    submit(async () => {
      const next = { ...draft.settings, ...mailFields(settings) } // 收信的在「信件」頁改，這裡的可能是舊的
      if (JSON.stringify(next) !== JSON.stringify(settings)) await api.saveSettings(next)
      if (draft.host && JSON.stringify(draft.host) !== JSON.stringify(host)) await api.host.saveSettings({ ...draft.host, logRuns: Number.isNaN(draft.host.logRuns) ? 0 : draft.host.logRuns }) // 清空就換回預設值
      await stored(refresh)
      notify(t('已儲存設定'))
    })

  const pages: Partial<Record<Section, ReactNode>> = {
    look: <Appearance />,
    auto: draft.host ? <AutoSettings draft={draft.host} errors={errors} set={(part) => set({ host: { ...draft.host!, ...part } })} /> : <p className="fine">{t('背景程式沒有在跑，現在改不了。')}</p>,
    alerts: <AlertSettings {...group} saved={settings} />,
    cert: <Certificate />,
    password: state!.login.on && (
      <div className="fields">
        <TextSetting {...group} name="loginFor" placeholder="7d" />
      </div>
    ),
    version: (
      <>
        <div className="pair">
          <OwnVersion />
          <CaddyVersion />
        </div>
        <section>
          <h2>{t('檢查新版')}</h2>
          <div className="fields">
            <NumberSetting {...group} name="updateCheckHours" tip={t('填 0 就不檢查。')} />
            <CheckField checked={draft.settings.autoDownload} label={settingLabels().autoDownload} tip={t('DevDomain 有新版時先下載好，按「更新」才換上。')} onChange={(autoDownload) => group.set({ autoDownload })} />
          </div>
        </section>
      </>
    ),
    advanced: <Advanced {...group} app={app} />,
  }
  return (
    <Form form={form} dirty={dirty} busy={busy} errors={errors} onSubmit={() => void save()} onDiscard={() => (discard(), clear())}>
      {pages[section]}
    </Form>
  )
}

export function SettingsPage({ section }: { section: Section }) {
  const { state } = useApp()
  const newer = [state!.caddy, state!.release].some((v) => v.newer && !v.skipped)
  const config = state!.config
  return (
    <>
      <title>{`${titles()[section]} - DevDomain`}</title>
      <Head title={t('設定')} />
      <Tabs label={t('設定的分類')} items={sections.map((s) => ({ to: `/settings/${s}`, title: titles()[s], current: s === section, badge: s === 'version' && newer ? <span className="count" aria-label={t('有新版')} /> : undefined }))} />
      <div className="body">
        {section === 'backup' && (
          <>
            {config && <Backup config={config} />}
            <section>
              <h2>{t('變更紀錄')}</h2>
              <History />
            </section>
          </>
        )}
        {section === 'password' && <PasswordSettings />}
        {/* 一直留著，換分類時草稿才不會不見 */}
        {config && (
          <div hidden={section === 'backup'}>
            <SettingsForm section={section} settings={config.settings} host={state!.host.state?.settings ?? null} app={state!.app} />
          </div>
        )}
      </div>
    </>
  )
}
