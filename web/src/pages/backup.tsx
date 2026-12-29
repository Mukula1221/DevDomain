import { Download, Upload } from 'lucide-react'
import { type ChangeEvent, useEffect, useRef, useState } from 'react'
import { api } from '../lib/api'
import { type Forward, forwardTitle, sameForward } from '../lib/edge'
import { list, sentences, t } from '../lib/lang'
import { messageOf } from '../lib/problems'
import type { Config, ForeignPlan, Site } from '../lib/types'
import { useApp } from '../state'
import { Button, Segmented } from '../ui/controls'
import { Confirm, Copyable, Dialog } from '../ui/overlay'
import { Foreign } from './foreign'

const title = (s: Site) => s.name || s.domains[0] || t('還沒取名的網域')

/** 裡面有幾個網域、幾筆 port 轉送。沒有的那一種不寫。 */
function amount(sites: Site[], forwards: Forward[]): string {
  const all = [...(sites.length > 0 || forwards.length === 0 ? [t('{n}個網域', sites.length)] : []), ...(forwards.length > 0 ? [t('{n}筆 port 轉送', forwards.length)] : [])]
  return list(all)
}

export function Import({ file, config, onClose }: { file: Config; config: Config; onClose: () => void }) {
  const { run, notify } = useApp()
  const taken = new Set(config.sites.flatMap((s) => s.domains))
  const has = (s: Site) => s.domains.some((d) => taken.has(d))
  const hasPort = (f: Forward) => config.forwards.some((x) => sameForward(x, f))
  const forwards = file.forwards ?? [] // 舊版匯出的檔案沒有
  const [sites, ports] = [file.sites.filter((s) => !has(s)), forwards.filter((f) => !hasPort(f))]
  const [fresh, old] = [[...sites.map(title), ...ports.map(forwardTitle)], [...file.sites.filter(has).map(title), ...forwards.filter(hasPort).map(forwardTitle)]]
  const [mode, setMode] = useState<'add' | 'all'>(fresh.length > 0 ? 'add' : 'all')
  const load = async () => {
    const { waiting, held } = await api.importConfig(file, mode === 'add')
    if (waiting.length > 0) notify(t('{names}先暫停了。匯出的檔案不含密碼、標頭裡的 token 和資料夾的位置，到這些網域的「設定」填好，再按「恢復」。', list(waiting)), 'bad')
    if (held.length > 0) notify(t('{names}先暫停了。到「Port 轉送」看過接到哪裡，再按「恢復」。', list(held)), 'bad')
  }
  return (
    <Confirm title={t('匯入設定')} confirm={t('匯入')} safe={mode === 'add'} busyKey="import" onClose={onClose} onConfirm={() => run('import', load, { done: mode === 'add' ? t('已加進{what}', amount(sites, ports)) : t('已匯入設定') })}>
      {fresh.length > 0 && (
        <Segmented
          label={t('怎麼匯入')}
          value={mode}
          options={[
            ['add', t('加進來')],
            ['all', t('全部取代')],
          ]}
          onChange={setMode}
        />
      )}
      {mode === 'add' ? (
        <dl className="changes">
          <dt data-kind="add">{t('會新增')}</dt>
          <dd>{list(fresh)}</dd>
          {old.length > 0 && (
            <>
              <dt>{t('已經有，不會動')}</dt>
              <dd>{list(old)}</dd>
            </>
          )}
        </dl>
      ) : (
        <p>
          {t('裡面有{sites}，會取代目前的{current}和所有設定。之後可以從變更紀錄還原。', amount(file.sites, forwards), amount(config.sites, config.forwards))}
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
    <Dialog title={t('目前的 Caddyfile')} wide onClose={onClose}>
      <Copyable label="Caddyfile" text={text} />
    </Dialog>
  )
}

/** 匯出、匯入和重設。 */
export function Backup({ config }: { config: Config }) {
  const { run, notify, state } = useApp()
  const [asking, setAsking] = useState<'settings' | 'all' | null>(null)
  const [incoming, setIncoming] = useState<Config | null>(null)
  const [foreign, setForeign] = useState<ForeignPlan | null>(null)
  const [viewing, setViewing] = useState(false)
  const file = useRef<HTMLInputElement>(null)
  const count = config.sites.length

  const pick = async (e: ChangeEvent<HTMLInputElement>) => {
    const chosen = e.target.files?.[0]
    e.target.value = ''
    if (!chosen) return
    const text = await chosen.text()
    let got: Config
    try {
      got = JSON.parse(text) as Config
    } catch { // 不是 JSON，看是不是 nginx 或 Caddy 的設定檔
      try {
        setForeign(await api.readForeign(chosen.name, text))
      } catch (e) {
        notify(messageOf(e), 'bad')
      }
      return
    }
    if (Array.isArray(got?.sites) && got.sites.every((s) => Array.isArray(s?.domains))) setIncoming(got)
    else notify(t('這不是 DevDomain 匯出的設定檔'), 'bad')
  }
  const reset = (all: boolean, done: string) => run('reset', () => api.reset(all), { done })

  return (
    <>
      <section>
        <h2>{t('匯出和匯入')}</h2>
        <p className="fine">{sentences(t('匯出的檔案不含密碼、標頭裡的 token、資料夾的位置和憑證的私鑰，可以給別人。'), t('也可以匯入 nginx 的設定檔和 Caddyfile。'))}</p>
        <div className="row">
          <a className="btn btn-plain" href="/api/export" download>
            <Download />
            {t('匯出設定')}
          </a>
          <Button onClick={() => file.current?.click()}>
            <Upload />
            {t('匯入設定')}
          </Button>
          <Button tone="quiet" onClick={() => setViewing(true)}>
            {t('看 Caddyfile')}
          </Button>
          <input ref={file} type="file" hidden onChange={pick} />
        </div>
      </section>
      <section>
        <h2>{t('重設')}</h2>
        <div className="row">
          <Button onClick={() => setAsking('settings')}>{t('重設設定')}</Button>
          <Button tone="danger" onClick={() => setAsking('all')}>
            {t('全部重設')}
          </Button>
        </div>
      </section>
      {asking === 'settings' && (
        <Confirm title={t('要重設設定嗎？')} confirm={t('重設設定')} busyKey="reset" onClose={() => setAsking(null)} onConfirm={() => reset(false, t('已重設設定'))}>
          <p>{t('Caddy 和進階的設定會換回預設值。{n}個網域會留著。', count)}</p>
        </Confirm>
      )}
      {asking === 'all' && (
        <Confirm title={t('要全部重設嗎？')} confirm={t('全部重設')} busyKey="reset" onClose={() => setAsking(null)} onConfirm={() => reset(true, t('已全部重設'))}>
          <p>{t('會清掉存過的{what}和所有設定。專案和憑證會留著，之後也可以從變更紀錄還原。', amount(config.sites, config.forwards))}</p>
        </Confirm>
      )}
      {incoming && <Import file={incoming} config={config} onClose={() => setIncoming(null)} />}
      {foreign && <Foreign plan={foreign} config={config} usual={state!.defaults.site.options} onClose={() => setForeign(null)} />}
      {viewing && <Caddyfile onClose={() => setViewing(false)} />}
    </>
  )
}
