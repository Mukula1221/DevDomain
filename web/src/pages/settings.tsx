import { type ReactNode, useEffect } from 'react'
import { useDraft, useSubmit } from '../hooks'
import { api } from '../lib/api'
import { logLevels, protocolNames, settingLabels } from '../lib/labels'
import { type Section, sections } from '../lib/places'
import type { FieldErrors } from '../lib/problems'
import type { AppState, HostSettings, Settings } from '../lib/types'
import { navigate } from '../router'
import { useApp } from '../state'
import { Appearance } from '../ui/appearance'
import { Button, Check, CodeInput, Field, NumberInput, Select, Text } from '../ui/controls'
import { Form, Head, Tabs } from '../ui/page'
import { Backup } from './backup'
import { CaddyVersion } from './caddy'
import { Certificate } from './cert'
import { History } from './history'

const titles: Record<Section, string> = { look: '外觀', auto: '自動接上', cert: '憑證', caddy: 'Caddy', history: '變更紀錄', backup: '備份', advanced: '進階' }

interface GroupProps {
  draft: Settings
  errors: FieldErrors
  set: (part: Partial<Settings>) => void
}

function TextSetting({ name, placeholder, tip, draft, errors, set }: GroupProps & { name: keyof Settings; placeholder: string; tip?: string }) {
  return (
    <Field label={settingLabels[name]} tip={tip} error={errors[`settings.${name}`]}>
      {(p) => <Text {...p} value={`${draft[name]}`} placeholder={placeholder} onChange={(v) => set({ [name]: v })} />}
    </Field>
  )
}

function NumberSetting({ name, tip, draft, errors, set }: GroupProps & { name: 'logKeep' | 'historyKeep' | 'updateCheckHours'; tip?: string }) {
  return (
    <Field label={settingLabels[name]} tip={tip} error={errors[`settings.${name}`]}>
      {(p) => <NumberInput {...p} min={0} value={draft[name]} onChange={(v) => set({ [name]: v })} />}
    </Field>
  )
}

function Advanced({ app, ...group }: GroupProps & { app: AppState['app'] }) {
  const { run, isBusy } = useApp()
  const { draft, errors, set } = group
  const err = (name: keyof Settings) => errors[`settings.${name}`]
  return (
    <>
      <section>
        <h2>連線</h2>
        <div className="fields">
          <fieldset className="field field-wide" data-invalid={err('protocols') ? '' : undefined}>
            <legend>{settingLabels.protocols}</legend>
            <div className="checks">
              {protocolNames.map(([v, name]) => (
                <Check key={v} label={name} checked={draft.protocols.includes(v)} onChange={(on) => set({ protocols: on ? [...draft.protocols, v] : draft.protocols.filter((x) => x !== v) })} />
              ))}
            </div>
            {err('protocols') && <p className="error">{err('protocols')}</p>}
          </fieldset>
          <TextSetting {...group} name="idleTimeout" placeholder="不限" />
          <TextSetting {...group} name="readHeaderTimeout" placeholder="不限" />
          <TextSetting {...group} name="readBodyTimeout" placeholder="不限" />
          <TextSetting {...group} name="writeTimeout" placeholder="不限" />
          <TextSetting {...group} name="maxHeaderSize" placeholder="1MB" />
          <TextSetting {...group} name="gracePeriod" placeholder="一直等" tip="時間到還沒結束的連線會被中斷。" />
          <Field label={settingLabels.hostAddress} tip="container 用這個位址連到你的開發 server。通常不用改。" error={err('hostAddress')}>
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
        <h2>憑證</h2>
        <div className="fields">
          <TextSetting {...group} name="caName" placeholder="DevDomain Local CA" tip="只有下次重新產生根憑證時才會用到。" />
          <TextSetting {...group} name="certLifetime" placeholder="12h" />
          <TextSetting {...group} name="intermediateLifetime" placeholder="7d" tip="要比網站憑證長。" />
        </div>
      </section>
      <section>
        <h2>記錄檔</h2>
        <div className="fields">
          <Field label={settingLabels.logLevel} error={err('logLevel')}>
            {(p) => <Select {...p} value={draft.logLevel as (typeof logLevels)[number][0]} options={logLevels} onChange={(logLevel) => set({ logLevel })} />}
          </Field>
          <TextSetting {...group} name="logMaxSize" placeholder="5MB" />
          <NumberSetting {...group} name="logKeep" />
          <NumberSetting {...group} name="historyKeep" />
        </div>
      </section>
      <section>
        <h2>自訂 Caddyfile</h2>
        <div className="fields">
          <Field label={settingLabels.globalOptions} tip="寫在 Caddyfile 最上面大括號裡的內容。" wide error={err('globalOptions')}>
            {(p) => <CodeInput {...p} value={draft.globalOptions} placeholder="default_sni shop.localhost" onChange={(globalOptions) => set({ globalOptions })} />}
          </Field>
          <Field label={settingLabels.extraCaddyfile} tip="現成的 Caddyfile 可以直接貼在這裡。" wide error={err('extraCaddyfile')}>
            {(p) => <CodeInput {...p} value={draft.extraCaddyfile} placeholder={'old.localhost {\n\trespond "hi"\n}'} onChange={(extraCaddyfile) => set({ extraCaddyfile })} />}
          </Field>
        </div>
      </section>
    </>
  )
}

function AutoSettings({ draft, errors, set }: { draft: HostSettings; errors: FieldErrors; set: (part: Partial<HostSettings>) => void }) {
  const text = (name: 'checkEvery' | 'keepChoice' | 'stopWait' | 'logSize', label: string, placeholder: string, tip?: string) => (
    <Field label={label} tip={tip} error={errors[`host.${name}`]}>
      {(p) => <Text {...p} value={draft[name]} placeholder={placeholder} onChange={(v) => set({ [name]: v })} />}
    </Field>
  )
  return (
    <div className="fields">
      {text('checkEvery', '多久檢查一次 server', '1s')}
      {text('keepChoice', '分支停掉多久後換回主資料夾', '30s')}
      {text('stopWait', '停止 server 時最多等多久', '10s', '時間到還沒結束就強制關掉。')}
      <Field label="server log 保留幾次" error={errors['host.logRuns']}>
        {(p) => <NumberInput {...p} min={1} max={100} value={draft.logRuns} onChange={(logRuns) => set({ logRuns })} />}
      </Field>
      {text('logSize', 'server log 每次最大', '5MB')}
    </div>
  )
}

const sectionOf = (field: string): Section => (field.startsWith('host.') ? 'auto' : field === 'settings.updateCheckHours' ? 'caddy' : 'advanced')

/** 整頁共用一份草稿，換到別的分類再回來，改到一半的還在。 */
function SettingsForm({ section, settings, host, app }: { section: Section; settings: Settings; host: HostSettings | null; app: AppState['app'] }) {
  const { refresh, notify } = useApp()
  const { draft, dirty, set, stored, discard } = useDraft({ settings, host }, '/settings')
  const { form, busy, errors, submit, clear } = useSubmit('', section)
  const wrong = Object.keys(errors).find((field) => field !== 'other')
  useEffect(() => {
    if (wrong) navigate(`/settings/${sectionOf(wrong)}`) // 有錯的欄位可能在別的分類
  }, [wrong])
  const group: GroupProps = { draft: draft.settings, errors, set: (part) => set({ settings: { ...draft.settings, ...part } }) }

  const save = () =>
    submit(async () => {
      if (JSON.stringify(draft.settings) !== JSON.stringify(settings)) await api.saveSettings(draft.settings)
      if (draft.host && JSON.stringify(draft.host) !== JSON.stringify(host)) await api.host.saveSettings({ ...draft.host, logRuns: Number.isNaN(draft.host.logRuns) ? 0 : draft.host.logRuns }) // 清空就換回預設值
      stored()
      await refresh()
      notify('已儲存設定')
    })

  const pages: Partial<Record<Section, ReactNode>> = {
    look: <Appearance />,
    auto: draft.host ? <AutoSettings draft={draft.host} errors={errors} set={(part) => set({ host: { ...draft.host!, ...part } })} /> : <p className="fine">背景程式沒有在跑，現在改不了。</p>,
    cert: <Certificate />,
    caddy: (
      <>
        <CaddyVersion />
        <section>
          <h2>檢查新版</h2>
          <div className="fields">
            <NumberSetting {...group} name="updateCheckHours" tip="填 0 就不檢查。" />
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
  const newer = state!.caddy.newer && !state!.caddy.skipped
  const config = state!.config
  return (
    <>
      <title>{`${titles[section]} - DevDomain`}</title>
      <Head title="設定" />
      <Tabs label="設定的分類" items={sections.map((s) => ({ to: `/settings/${s}`, title: titles[s], current: s === section, badge: s === 'caddy' && newer ? <span className="count" aria-label="有新版" /> : undefined }))} />
      <div className="body">
        {section === 'history' && <History />}
        {section === 'backup' && config && <Backup config={config} />}
        {/* 一直留著，換分類時草稿才不會不見 */}
        {config && (
          <div hidden={section === 'history' || section === 'backup'}>
            <SettingsForm section={section} settings={config.settings} host={state!.host.state?.settings ?? null} app={state!.app} />
          </div>
        )}
      </div>
    </>
  )
}
