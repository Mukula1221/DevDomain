import { Download, LockKeyhole, LockKeyholeOpen } from 'lucide-react'
import { useState } from 'react'
import { useSubmit } from '../hooks'
import { api } from '../lib/api'
import { currentOS, type OS, saveFile } from '../lib/browser'
import { commandOf } from '../lib/checks'
import { trustCommand, untrustCommand } from '../lib/container'
import { t } from '../lib/lang'
import { fullDate } from '../lib/time'
import { useApp } from '../state'
import { Button, Field, Segmented, Text } from '../ui/controls'
import { TextList } from '../ui/lists'
import { Copyable } from '../ui/overlay'
import { Fold } from '../ui/page'

const systems: readonly (readonly [OS, string])[] = [
  ['windows', 'Windows'],
  ['mac', 'macOS'],
  ['linux', 'Linux'],
]

const asks = (): Record<OS, string> => ({
  windows: t('Windows 詢問是否安裝憑證時，請按「是」。不需系統管理員權限。'),
  mac: t('macOS 會要求輸入登入密碼。'),
  linux: t('需要輸入 sudo 密碼。Chrome 和 Firefox 使用各自的憑證清單，請先安裝 certutil（Ubuntu 套件為 libnss3-tools）。'),
})

function Steps({ os, sha1 }: { os: OS; sha1: string }) {
  const { app, host } = useApp().state!
  const alone = !host.enabled // 只用 docker run 開的，電腦上沒有 devdomain 指令
  return (
    <ol className="steps">
      <li>
        {alone ? t('在終端機執行：') : t('在 DevDomain 資料夾開啟終端機，執行：')}
        <Copyable label={t('信任憑證的指令')} text={alone ? trustCommand(os, app.uiPort) : commandOf(os, 'trust')} />
      </li>
      <li>{asks()[os]}</li>
      <li>{t('返回這一頁，上方應顯示「這個瀏覽器已信任憑證」。若未更新，請關閉所有瀏覽器視窗後重新開啟。')}</li>
      <li>
        {t('不再使用時，移除憑證：')}
        <Copyable label={t('移除憑證的指令')} text={alone || os === 'mac' ? untrustCommand(os, sha1) : commandOf(os, 'untrust')} />
      </li>
    </ol>
  )
}

/** 資料庫、訊息佇列這些自己收 TLS 的程式，用這裡簽的憑證，這台電腦就會信任。 */
function IssueCert() {
  const { state, notify } = useApp()
  const [names, setNames] = useState<string[]>([])
  const [lifetime, setLifetime] = useState(state!.config?.settings.downloadLifetime ?? '')
  const { busy, errors, submit } = useSubmit([''], { value: { names, lifetime }, ask: () => [api.check('issue', { names, lifetime })] })
  const first = names.find((n) => n.trim())?.trim()
  const save = () =>
    submit(async () => {
      saveFile(`${first!.replaceAll('*', '_').replaceAll(':', '-')}.zip`, await api.issueCert(names, lifetime))
      notify(t('已簽發，私鑰僅包含在下載的檔案中'))
    })
  return (
    <div className="fields">
      <Fold title={t('簽發憑證給其他程式')} note={t('例如直接接收 TLS 連線的資料庫')} broken={Object.keys(errors).length > 0}>
        <Field label={t('名稱')} tip={t('支援 .localhost、.test、.internal、.home.arpa 結尾的網域，或這台電腦的 IP。')} error={errors.names}>
          {(p) => <TextList {...p} label={t('名稱')} placeholder="db.shop.test" add={t('新增名稱')} values={names} onChange={setNames} />}
        </Field>
        <Field label={t('有效期限')} error={errors.lifetime}>
          {(p) => <Text {...p} className="input-short" value={lifetime} placeholder="365d" onChange={setLifetime} />}
        </Field>
        {errors.other && <p className="error form-error">{errors.other}</p>}
        <div className="buttons">
          <Button busy={busy} disabled={!first} onClick={() => void save()}>
            <Download />
            {t('簽發並下載')}
          </Button>
        </div>
      </Fold>
    </div>
  )
}

export function Certificate() {
  const { state, trusted } = useApp()
  const [os, setOS] = useState<OS>(currentOS)
  const { cert, service } = state!
  const verdict = service.state !== 'running' ? t('Caddy 未執行，無法檢查') : trusted === null ? t('正在檢查') : trusted ? t('這個瀏覽器已信任憑證') : t('這個瀏覽器尚未信任憑證')
  const steps = (
    <>
      <Segmented label={t('作業系統')} value={os} options={systems} onChange={setOS} />
      <Steps os={os} sha1={cert?.sha1 ?? ''} />
    </>
  )
  return (
    <>
      <div className="verdict" data-ok={trusted ?? undefined} role="status">
        {trusted ? <LockKeyhole aria-hidden="true" /> : <LockKeyholeOpen aria-hidden="true" />}
        <div>
          <h2>{verdict}</h2>
          {trusted === false && <p>{t('開啟網域時會顯示「不安全」的警告。依照以下步驟設定一次，之後新增的網域也適用。')}</p>}
          {trusted && <p>{t('開啟網域時不會顯示警告。')}</p>}
        </div>
      </div>
      {trusted ? (
        <div className="fields">
          <Fold title={t('信任憑證的步驟')} note={t('更換電腦或瀏覽器時使用')}>
            <div className="stack">{steps}</div>
          </Fold>
        </div>
      ) : (
        <section>
          <h2>{t('信任憑證的步驟')}</h2>
          {steps}
        </section>
      )}
      {cert && (
        <section>
          <h2>{t('根憑證')}</h2>
          <dl className="facts">
            <dt>{t('名稱')}</dt>
            <dd>{cert.name}</dd>
            <dt>{t('到期日')}</dt>
            <dd>{fullDate(cert.notAfter)}</dd>
            <dt>{t('SHA-1 指紋')}</dt>
            <dd className="mono">{cert.sha1}</dd>
            <dt>{t('SHA-256 指紋')}</dt>
            <dd className="mono">{cert.sha256}</dd>
          </dl>
          <a className="btn btn-plain" href="/api/cert/root.crt" download="devdomain-root.crt">
            <Download />
            {t('下載根憑證')}
          </a>
        </section>
      )}
      {cert && <IssueCert />}
    </>
  )
}
