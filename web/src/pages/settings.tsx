import { type ReactNode, useEffect, useState } from 'react'
import { useDraft, useReveal, useSubmit } from '../hooks'
import type { Unit } from '../lib/amounts'
import { api } from '../lib/api'
import { mailFields } from '../lib/edge'
import { alertKinds, alertPlaces, logLevels, protocolNames, settingLabels } from '../lib/labels'
import { rich, t } from '../lib/lang'
import { type Section, sections } from '../lib/places'
import { bytes } from '../lib/requests'
import { sendable } from '../lib/settings'
import type { FieldErrors } from '../lib/problems'
import type { AppState, HostSettings, Settings } from '../lib/types'
import { Link, navigate } from '../router'
import { useApp } from '../state'
import { Appearance } from '../ui/appearance'
import { Amount, AmountField, Button, Check, CheckField, CodeInput, Field, Keeping, NumberInput, Select, Text, TextField } from '../ui/controls'
import { Fold, Form, Group, Head, Tabs } from '../ui/page'
import { Backup } from './backup'
import { Certificate } from './cert'
import { History } from './history'
import { PasswordSettings } from './password'
import { StorageList } from './storage'
import { CaddyVersion, OwnVersion } from './version'

const titles = (): Record<Section, string> => ({ look: t('外觀和語言'), auto: t('自動偵測'), start: t('啟動｜設定的分類'), alerts: t('通知'), cert: t('憑證'), password: t('密碼'), version: t('版本'), storage: t('儲存空間'), backup: t('備份'), advanced: t('進階') })

interface GroupProps {
  draft: Settings
  errors: FieldErrors
  set: (part: Partial<Settings>) => void
}

/** 時間和大小，填數字再選單位。 */
function AmountSetting({ name, draft, errors, set, ...rest }: GroupProps & { name: keyof Settings; units: readonly Unit[]; usual?: string; none?: string; off?: string; tip?: ReactNode }) {
  const preset = `${useApp().state!.defaults.settings[name]}`
  return <AmountField usual={rest.none && preset} {...rest} label={settingLabels()[name]} error={errors[`settings.${name}`]} value={`${draft[name]}`} onChange={(v) => set({ [name]: v })} />
}
const TextSetting = ({ name, draft, errors, set, ...rest }: GroupProps & { name: keyof Settings; placeholder: string; tip?: ReactNode; wide?: boolean }) => (
  <TextField {...rest} label={settingLabels()[name]} error={errors[`settings.${name}`]} value={`${draft[name]}`} onChange={(v) => set({ [name]: v })} />
)
function NumberSetting({ name, tip, draft, errors, set }: GroupProps & { name: 'updateCheckHours' | 'statsDays' | 'statsPaths' | 'forwardRecent' | 'alertTries' | 'benchClients'; tip?: string }) {
  return (
    <Field name={name} label={settingLabels()[name]} tip={tip} error={errors[`settings.${name}`]}>
      {(p) => <NumberInput {...p} min={0} value={draft[name]} onChange={(v) => set({ [name]: v })} />}
    </Field>
  )
}

/** 選了「不刪除」會怎樣，到哪裡清。 */
export const AllKept = () => rich('會持續占用磁碟空間，可在{storage}清除。', { storage: <Link to="/settings/storage">{t('儲存空間')}</Link> })

const units = { logKeep: () => t('份｜單位'), eventKeep: () => t('份｜單位'), historyKeep: () => t('筆｜單位'), benchKeep: () => t('次｜單位') }

function KeepSetting({ name, draft, errors, set }: GroupProps & { name: keyof typeof units }) {
  const usual = useApp().state!.defaults.settings[name]
  return (
    <Field name={name} label={settingLabels()[name]} tip={draft[name] === 0 && <AllKept />} error={errors[`settings.${name}`]}>
      {(p) => <Keeping {...p} value={draft[name]} unit={units[name]()} usual={usual} onChange={(v) => set({ [name]: v })} />}
    </Field>
  )
}

/** 記下的完整內容用了多少空間。 */
function CaptureUsage() {
  const [used, setUsed] = useState<{ count: number; bytes: number }>()
  useEffect(() => {
    let stopped = false
    api.captureUsage().then(
      (now) => stopped || setUsed(now),
      () => {}, // 只是說明，問不到就不寫
    )
    return () => {
      stopped = true
    }
  }, [])
  return used && <Field label={t('記錄內容的用量')}>{used.count === 0 ? t('無') : t('{n}筆，{size}', used.count, bytes(used.bytes))}</Field>
}

/** host 是這台電腦那邊的設定，背景程式沒有執行時是空的。 */
export function Advanced({ app, host, ...group }: GroupProps & { app: AppState['app']; host?: HostProps }) {
  const { run, isBusy } = useApp()
  const { draft, errors, set } = group
  const err = (name: keyof Settings) => errors[`settings.${name}`]
  const fold = { values: draft, defaults: useApp().state!.defaults.settings, at: 'settings.', errors }
  return (
    <section>
      <div className="fields">
        <Group {...fold} title={t('連線｜設定的分類')} note={t('通訊協定、逾時、本機位址')} keys={['protocols', 'idleTimeout', 'readHeaderTimeout', 'readBodyTimeout', 'writeTimeout', 'maxHeaderSize', 'gracePeriod', 'hostAddress']}>
          <Field label={settingLabels().protocols} error={err('protocols')}>
            <div className="checks">
              {protocolNames.map(([v, name]) => (
                <Check key={v} label={name} checked={draft.protocols.includes(v)} onChange={(on) => set({ protocols: on ? [...draft.protocols, v] : draft.protocols.filter((x) => x !== v) })} />
              ))}
            </div>
          </Field>
          <AmountSetting {...group} name="idleTimeout" units={['s', 'm', 'h']} none={t('不限')} />
          <AmountSetting {...group} name="readHeaderTimeout" units={['s', 'm', 'h']} none={t('不限')} />
          <AmountSetting {...group} name="readBodyTimeout" units={['s', 'm', 'h']} none={t('不限')} />
          <AmountSetting {...group} name="writeTimeout" units={['s', 'm', 'h']} none={t('不限')} />
          <AmountSetting {...group} name="maxHeaderSize" units={['KB', 'MB']} usual="1MB" />
          <AmountSetting {...group} name="gracePeriod" units={['s', 'm', 'h']} none={t('不限')} tip={t('逾時後中斷連線。')} />
          <Field label={settingLabels().hostAddress} tip={t('無法自動偵測時才需填寫。')} error={err('hostAddress')}>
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
        <Group {...fold} title={t('憑證')} note={t('名稱、效期')} keys={['caName', 'certLifetime', 'intermediateLifetime', 'issuedLifetime', 'downloadLifetime', 'certWarn']}>
          <TextSetting {...group} wide name="caName" placeholder="DevDomain Local CA" tip={t('重新產生根憑證時套用。')} />
          <AmountSetting {...group} name="certLifetime" units={['h', 'd']} />
          <AmountSetting {...group} name="intermediateLifetime" units={['h', 'd']} tip={t('必須比網站憑證長。')} />
          <AmountSetting {...group} name="issuedLifetime" units={['h', 'd']} />
          <AmountSetting {...group} name="downloadLifetime" units={['h', 'd']} />
          <AmountSetting {...group} name="certWarn" units={['h', 'd']} none={t('不提醒')} off="0s" />
        </Group>
        <Group {...fold} title={t('手機預覽')} note={t('有效時間、位址')} keys={['shareFor', 'shareAddress']}>
          <AmountSetting {...group} name="shareFor" units={['m', 'h']} />
          <TextSetting {...group} wide name="shareAddress" placeholder={t('自動')} tip={t('無法自動偵測時才需填寫。')} />
        </Group>
        <Group {...fold} title={t('記錄檔')} note={t('記錄等級、保留數量')} keys={['logLevel', 'logMaxSize', 'logKeep', 'historyKeep', 'statsDays', 'statsPaths', 'eventMaxSize', 'eventKeep', 'forwardRecent']} broken={['host.logRuns', 'host.logSize'].some((name) => errors[name])}>
          <Field label={settingLabels().logLevel} error={err('logLevel')}>
            {(p) => <Select {...p} value={draft.logLevel as ReturnType<typeof logLevels>[number][0]} options={logLevels()} onChange={(logLevel) => set({ logLevel })} />}
          </Field>
          <AmountSetting {...group} name="logMaxSize" units={['KB', 'MB', 'GB']} tip={t('也適用於 Caddy 訊息。')} />
          <KeepSetting {...group} name="logKeep" />
          {host && <ServerLogs {...host} />}
          <AmountSetting {...group} name="eventMaxSize" units={['KB', 'MB']} />
          <KeepSetting {...group} name="eventKeep" />
          <KeepSetting {...group} name="historyKeep" />
          <NumberSetting {...group} name="statsDays" />
          <NumberSetting {...group} name="statsPaths" />
          <NumberSetting {...group} name="forwardRecent" />
        </Group>
        <Group {...fold} title={t('記錄完整內容')} note={t('保存時間、空間用量')} keys={['inspectFor', 'inspectBody', 'inspectHold', 'inspectFile', 'inspectDisk', 'inspectSync', 'inspectWait']}>
          <Field label={settingLabels().inspectFor} tip={draft.inspectFor === '' && t('會一直記錄到手動停止，內容包含密碼和 cookie。')} error={err('inspectFor')}>
            {(p) => <Amount {...p} value={draft.inspectFor} units={['m', 'h', 'd']} none={t('不限時間')} onChange={(inspectFor) => set({ inspectFor })} />}
          </Field>
          <AmountSetting {...group} name="inspectBody" units={['KB', 'MB']} />
          <Field name="inspectHold" label={settingLabels().inspectHold} tip={draft.inspectHold === '' && <AllKept />} error={err('inspectHold')}>
            {(p) => <Amount {...p} value={draft.inspectHold} units={['m', 'h', 'd']} none={t('不刪除')} onChange={(inspectHold) => set({ inspectHold })} />}
          </Field>
          <AmountSetting {...group} name="inspectFile" units={['MB', 'GB']} />
          <AmountSetting {...group} name="inspectDisk" units={['MB', 'GB']} none={t('不限')} tip={draft.inspectDisk === '' ? undefined : draft.inspectHold === '' ? t('達到上限時停止記錄。') : t('達到上限時刪除最舊的記錄。')} />
          <CaptureUsage />
          <AmountSetting {...group} name="inspectSync" units={['ms', 's']} />
          <AmountSetting {...group} name="inspectWait" units={['ms', 's']} tip={t('逾時後停止記錄，網站不受影響。')} />
        </Group>
        <Group {...fold} title={t('快取和假回應')} note={t('大小上限')} keys={['cacheSize', 'mockSize', 'holdSize']}>
          <AmountSetting {...group} name="cacheSize" units={['MB', 'GB']} />
          <AmountSetting {...group} name="mockSize" units={['KB', 'MB']} />
          <AmountSetting {...group} name="holdSize" units={['KB', 'MB']} tip={t('用於複製請求，以及使用正規表示式取代文字。')} />
        </Group>
        <Group {...fold} title={t('壓力測試')} note={t('連線數、時間上限')} keys={['benchClients', 'benchTime', 'benchTimeout', 'benchKeep']}>
          <NumberSetting {...group} name="benchClients" />
          <Field label={settingLabels().benchTime} tip={draft.benchTime === '' && t('會測試到手動停止，期間電腦可能變慢。')} error={err('benchTime')}>
            {(p) => <Amount {...p} value={draft.benchTime} units={['s', 'm', 'h']} none={t('不限時間')} onChange={(benchTime) => set({ benchTime })} />}
          </Field>
          <AmountSetting {...group} name="benchTimeout" units={['s', 'm']} />
          <KeepSetting {...group} name="benchKeep" />
        </Group>
        <Group {...fold} title={t('自訂 Caddyfile')} note={t('全域選項、自訂網域設定')} keys={['globalOptions', 'extraCaddyfile']}>
          <Field label={settingLabels().globalOptions} tip={t('Caddyfile 開頭大括號中的內容。')} error={err('globalOptions')}>
            {(p) => <CodeInput {...p} value={draft.globalOptions} placeholder="default_sni shop.localhost" onChange={(globalOptions) => set({ globalOptions })} />}
          </Field>
          <Field label={settingLabels().extraCaddyfile} tip={t('可直接貼上現有的 Caddyfile。')} error={err('extraCaddyfile')}>
            {(p) => <CodeInput {...p} value={draft.extraCaddyfile} placeholder={'old.localhost {\n\trespond "hi"\n}'} onChange={(extraCaddyfile) => set({ extraCaddyfile })} />}
          </Field>
        </Group>
      </div>
    </section>
  )
}

/** 電腦這邊的設定，留空和 0 是用預設值，所以不限制另外寫。跟背景程式的 registry 一樣。 */
const OFF = 'off'
const ALL = -1

interface HostProps {
  draft: HostSettings
  errors: FieldErrors
  set: (part: Partial<HostSettings>) => void
}

/** 伺服器的 log 留多少。跟其他的記錄放在一起，才找得到。 */
const ServerLogs = ({ draft, errors, set }: HostProps) => (
  <>
    <AmountField label={t('單次伺服器 log 大小上限')} error={errors['host.logSize']} value={draft.logSize} units={['KB', 'MB', 'GB']} usual="5MB" onChange={(logSize) => set({ logSize })} />
    <Field name="logRuns" label={t('伺服器 log 保留次數')} tip={draft.logRuns === ALL && <AllKept />} error={errors['host.logRuns']}>
      {(p) => <Keeping {...p} value={draft.logRuns === ALL ? 0 : draft.logRuns} unit={t('次｜單位')} usual={5} onChange={(runs) => set({ logRuns: runs === 0 ? ALL : runs })} />}
    </Field>
  </>
)

/** canLogin 是可以選登入時開啟，macOS 和 Linux 沒有。 */
export function StartSettings({ draft, errors, set, canLogin }: HostProps & { canLogin: boolean }) {
  return (
    <>
      <section>
        <h2>{t('基本')}</h2>
        <div className="fields">
          {canLogin && <CheckField checked={draft.login} label={t('登入 Windows 時開啟 DevDomain')} tip={t('Docker 或 Podman 開啟後才會執行。')} onChange={(login) => set({ login })} />}
          <CheckField checked={draft.reopen} label={t('恢復上次執行中的伺服器')} tip={t('開啟 DevDomain 時自動啟動。')} onChange={(reopen) => set({ reopen })} />
        </div>
      </section>
      <section>
        <h2>{t('進階')}</h2>
        <div className="fields">
          <Fold title={t('群組和新的分支')} note={t('等待時間、大小上限')} broken={['host.startWait', 'host.copySize'].some((name) => errors[name])}>
            <Field label={t('等待前一步的時間上限')} tip={draft.startWait === OFF ? t('前一步未就緒時會一直等待，可按「直接啟動」略過。') : t('逾時後仍會啟動下一步。')} error={errors['host.startWait']}>
              {(p) => <Amount {...p} value={draft.startWait} units={['s', 'm', 'h']} none={t('一直等待')} off={OFF} onChange={(startWait) => set({ startWait })} />}
            </Field>
            <AmountField label={t('複製到新分支的大小上限')} tip={t('超過時不會複製，也不會啟動。')} error={errors['host.copySize']} value={draft.copySize} units={['MB', 'GB']} usual="100MB" onChange={(copySize) => set({ copySize })} />
          </Fold>
        </div>
      </section>
    </>
  )
}

export function AutoSettings({ draft, errors, set }: HostProps) {
  const amount = (name: 'checkEvery' | 'stopWait' | 'containerEvery', label: string, units: readonly Unit[], usual: string, tip?: string) => (
    <AmountField label={label} tip={tip} error={errors[`host.${name}`]} value={draft[name]} units={units} usual={usual} onChange={(v) => set({ [name]: v })} />
  )
  const broken = (...names: (keyof HostSettings)[]) => names.some((name) => errors[`host.${name}`])
  return (
    <>
      <section>
        <h2>{t('基本')}</h2>
        <div className="fields">
          <CheckField checked={draft.containers} label={t('自動為 container 建立網域')} tip={t('支援 docker 和 podman 執行的網站。')} onChange={(containers) => set({ containers })} />
          {draft.containers && amount('containerEvery', t('container 檢查間隔'), ['s', 'm'], '10s')}
        </div>
      </section>
      <section>
        <h2>{t('進階')}</h2>
        <div className="fields">
          <Fold title={t('檢查和停止')} note={t('間隔、等待時間')} broken={broken('checkEvery', 'keepChoice', 'stopWait')}>
            {amount('checkEvery', t('伺服器檢查間隔'), ['ms', 's'], '1s')}
            <Field label={t('分支停止後切回主資料夾的時間')} tip={draft.keepChoice === OFF && t('再次啟動該分支時，專案網址會切換過去。')} error={errors['host.keepChoice']}>
              {(p) => <Amount {...p} value={draft.keepChoice} units={['s', 'm', 'h']} none={t('一直記住')} off={OFF} onChange={(keepChoice) => set({ keepChoice })} />}
            </Field>
            {amount('stopWait', t('停止伺服器的等待時間'), ['s', 'm'], '10s', t('逾時後強制結束。'))}
          </Fold>
        </div>
      </section>
    </>
  )
}

/** 網址要去哪裡拿。 */
const alertTips = (): Record<Settings['alertTo'], string | undefined> => ({
  '': undefined,
  slack: t('在 Slack 應用程式設定中啟用 Incoming Webhooks，並貼上網址。'),
  teams: t('在 Teams 的 Workflows 建立 Send webhook alerts to a channel，並貼上網址。'),
  discord: t('在 Discord 頻道的整合設定中建立 webhook，並貼上網址。'),
  json: t('以 JSON 傳送。使用 http 時僅限 localhost。'),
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
                <Text {...p} type="password" autoComplete="new-password" value={untouched ? '' : draft.alertUrl} placeholder={untouched ? t('已設定，變更時才需填寫') : 'https://'} onChange={(url) => set({ alertUrl: url || kept })} />
                <Button busy={isBusy('test-alert')} disabled={!draft.alertUrl} onClick={() => run('test-alert', () => api.testAlert(draft.alertTo, draft.alertUrl), { done: t('已傳送測試通知') })}>
                  {t('傳送測試')}
                </Button>
              </div>
            )}
          </Field>
          <Field label={settingLabels().alertOn} tip={t('目標狀態僅適用於設定多個目標的網域。')} error={err('alertOn')}>
            <div className="checks">
              {alertKinds().map(([kind, name]) => (
                <Check key={kind} label={name} checked={draft.alertOn.includes(kind)} onChange={(on) => set({ alertOn: on ? [...draft.alertOn, kind] : draft.alertOn.filter((x) => x !== kind) })} />
              ))}
            </div>
          </Field>
          <AmountSetting {...group} name="alertGroup" units={['s', 'm', 'h']} />
          <NumberSetting {...group} name="alertTries" />
        </>
      )}
    </div>
  )
}

const sectionOf = (field: string): Section => (['host.startWait', 'host.copySize', 'host.login', 'host.reopen'].includes(field) ? 'start' : field.startsWith('host.') && !field.startsWith('host.log') ? 'auto' : field.startsWith('settings.alert') ? 'alerts' : field === 'settings.updateCheckHours' ? 'version' : field === 'settings.loginFor' ? 'password' : field === 'settings.diskWarn' ? 'storage' : 'advanced')

/** 整頁共用一份草稿，換到別的分類再回來，改到一半的還在。 */
function SettingsForm({ section, settings, host, app }: { section: Section; settings: Settings; host: HostSettings | null; app: AppState['app'] }) {
  const { state, refresh, notify } = useApp()
  const { draft, dirty, set, stored, discard } = useDraft({ settings, host }, '/settings')
  const next = sendable({ ...draft.settings, ...mailFields(settings) }) // 收信的在「信件」頁改，這裡的可能是舊的
  const nextHost = draft.host && { ...draft.host, logRuns: Number.isNaN(draft.host.logRuns) ? 0 : draft.host.logRuns } // 清空就換回預設值
  const { form, busy, errors, failed = {}, submit, clear } = useSubmit([''], { value: draft, ask: () => [api.check('settings', next), ...(nextHost ? [api.host.check('settings', nextHost)] : [])] }, section)
  const wrong = Object.keys(failed).find((field) => field !== 'other')
  useEffect(() => {
    if (wrong) navigate(`/settings/${sectionOf(wrong)}`) // 有錯的欄位可能在別的分類
  }, [wrong])
  useReveal()
  const group: GroupProps = { draft: draft.settings, errors, set: (part) => set({ settings: { ...draft.settings, ...part } }) }

  const save = () =>
    submit(async () => {
      if (JSON.stringify(next) !== JSON.stringify(settings)) await api.saveSettings(next)
      if (draft.host && JSON.stringify(draft.host) !== JSON.stringify(host)) await api.host.saveSettings(nextHost!)
      await stored(refresh)
      notify(t('已儲存設定'))
    })

  const onHost = (part: Partial<HostSettings>) => set({ host: { ...draft.host!, ...part } })
  const away = <p className="fine">{t('背景程式未執行，無法變更設定。')}</p>

  const pages: Partial<Record<Section, ReactNode>> = {
    look: <Appearance />,
    auto: draft.host ? <AutoSettings draft={draft.host} errors={errors} set={onHost} /> : away,
    start: draft.host ? <StartSettings draft={draft.host} canLogin={state!.host.state?.canLogin ?? false} errors={errors} set={onHost} /> : away,
    alerts: <AlertSettings {...group} saved={settings} />,
    cert: <Certificate />,
    password: state!.login.on && (
      <div className="fields">
        <AmountSetting {...group} name="loginFor" units={['m', 'h', 'd']} />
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
            <NumberSetting {...group} name="updateCheckHours" tip={t('0 代表不檢查。')} />
            <CheckField checked={draft.settings.autoDownload} label={settingLabels().autoDownload} tip={t('自動下載，按「更新」後才安裝。')} onChange={(autoDownload) => group.set({ autoDownload })} />
          </div>
        </section>
      </>
    ),
    storage: (
      <StorageList>
        <AmountSetting {...group} name="diskWarn" units={['MB', 'GB']} none={t('不提醒')} off="0" tip={t('剩餘空間低於此大小時提醒。')} />
      </StorageList>
    ),
    advanced: <Advanced {...group} app={app} host={draft.host ? { draft: draft.host, errors, set: onHost } : undefined} />,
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
