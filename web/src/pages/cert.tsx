import { Download, LockKeyhole, LockKeyholeOpen } from 'lucide-react'
import { useState } from 'react'
import { currentOS, type OS } from '../lib/browser'
import { commandOf } from '../lib/checks'
import { trustCommand, untrustCommand } from '../lib/container'
import { t } from '../lib/lang'
import { fullDate } from '../lib/time'
import { useApp } from '../state'
import { Segmented } from '../ui/controls'
import { Copyable } from '../ui/overlay'

const systems: readonly (readonly [OS, string])[] = [
  ['windows', 'Windows'],
  ['mac', 'macOS'],
  ['linux', 'Linux'],
]

const asks = (): Record<OS, string> => ({
  windows: t('Windows 會問要不要安裝憑證，按「是」。不需要系統管理員權限。'),
  mac: t('macOS 會要你輸入登入密碼。'),
  linux: t('要輸入 sudo 密碼。Chrome 和 Firefox 有自己的憑證清單，要先裝好 certutil（Ubuntu 的套件叫 libnss3-tools）才會一起加進去。'),
})

function Steps({ os, sha1 }: { os: OS; sha1: string }) {
  const { app, host } = useApp().state!
  const alone = !host.enabled // 只用 docker run 開的，電腦上沒有 devdomain 指令
  return (
    <ol className="steps">
      <li>
        {alone ? t('在終端機執行：') : t('在 DevDomain 的資料夾打開終端機，執行：')}
        <Copyable label={t('信任憑證的指令')} text={alone ? trustCommand(os, app.uiPort) : commandOf(os, 'trust')} />
      </li>
      <li>{asks()[os]}</li>
      <li>{t('回到這一頁，上面會變成「這個瀏覽器已經信任憑證」。沒有變的話，把瀏覽器全部關掉再打開。')}</li>
      <li>
        {t('不用了就移除：')}
        <Copyable label={t('移除憑證的指令')} text={alone || os === 'mac' ? untrustCommand(os, sha1) : commandOf(os, 'untrust')} />
      </li>
    </ol>
  )
}

export function Certificate() {
  const { state, trusted } = useApp()
  const [os, setOS] = useState<OS>(currentOS)
  const { cert, service } = state!
  const verdict = service.state !== 'running' ? t('Caddy 沒有在執行，現在沒辦法檢查') : trusted === null ? t('正在檢查') : trusted ? t('這個瀏覽器已經信任憑證') : t('這個瀏覽器還不信任憑證')
  return (
    <>
      <div className="verdict" data-ok={trusted ?? undefined} role="status">
        {trusted ? <LockKeyhole aria-hidden="true" /> : <LockKeyholeOpen aria-hidden="true" />}
        <div>
          <h2>{verdict}</h2>
          {trusted === false && <p>{t('打開網域會看到「不安全」的警告。照下面做一次，之後新增網域都不用再做。')}</p>}
          {trusted && <p>{t('打開網域不會有警告。')}</p>}
        </div>
      </div>
      <section>
        <h2>{t('怎麼讓瀏覽器信任')}</h2>
        <Segmented label={t('作業系統')} value={os} options={systems} onChange={setOS} />
        <Steps os={os} sha1={cert?.sha1 ?? ''} />
      </section>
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
    </>
  )
}
