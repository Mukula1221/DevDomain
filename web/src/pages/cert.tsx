import { Download, LockKeyhole, LockKeyholeOpen } from 'lucide-react'
import { type ReactNode, useState } from 'react'
import { currentOS, type OS } from '../lib/browser'
import { commandOf } from '../lib/checks'
import { fullDate } from '../lib/time'
import { useApp } from '../state'
import { Segmented } from '../ui/controls'
import { Copyable } from '../ui/overlay'

const systems: readonly (readonly [OS, string])[] = [
  ['windows', 'Windows'],
  ['mac', 'macOS'],
  ['linux', 'Linux'],
]

const asks: Record<OS, ReactNode> = {
  windows: 'Windows 會問要不要安裝憑證，按「是」。不需要系統管理員權限。',
  mac: 'macOS 會要你輸入登入密碼。',
  linux: '要輸入 sudo 密碼。Chrome 和 Firefox 有自己的憑證清單，要先裝好 certutil（Ubuntu 的套件叫 libnss3-tools）才會一起加進去。',
}

function Steps({ os, sha1 }: { os: OS; sha1: string }) {
  return (
    <ol className="steps">
      <li>
        在 DevDomain 的資料夾打開終端機，執行：
        <Copyable label="信任憑證的指令" text={commandOf(os, 'trust')} />
      </li>
      <li>{asks[os]}</li>
      <li>回到這一頁，上面會變成「這個瀏覽器已經信任憑證」。沒有變的話，把瀏覽器全部關掉再打開。</li>
      <li>
        不用了就移除：
        <Copyable label="移除憑證的指令" text={os === 'mac' ? `security delete-certificate -Z ${sha1} ~/Library/Keychains/login.keychain-db` : commandOf(os, 'untrust')} />
      </li>
    </ol>
  )
}

export function Certificate() {
  const { state, trusted } = useApp()
  const [os, setOS] = useState<OS>(currentOS)
  const { cert, service } = state!
  const verdict = service.state !== 'running' ? 'Caddy 沒有在執行，現在沒辦法檢查' : trusted === null ? '正在檢查' : trusted ? '這個瀏覽器已經信任憑證' : '這個瀏覽器還不信任憑證'
  return (
    <>
      <div className="verdict" data-ok={trusted ?? undefined} role="status">
        {trusted ? <LockKeyhole aria-hidden="true" /> : <LockKeyholeOpen aria-hidden="true" />}
        <div>
          <h2>{verdict}</h2>
          {trusted === false && <p>打開網域會看到「不安全」的警告。照下面做一次，之後新增網域都不用再做。</p>}
          {trusted && <p>打開網域不會有警告。</p>}
        </div>
      </div>
      <section>
        <h2>怎麼讓瀏覽器信任</h2>
        <Segmented label="作業系統" value={os} options={systems} onChange={setOS} />
        <Steps os={os} sha1={cert?.sha1 ?? ''} />
      </section>
      {cert && (
        <section>
          <h2>根憑證</h2>
          <dl className="facts">
            <dt>名稱</dt>
            <dd>{cert.name}</dd>
            <dt>到期日</dt>
            <dd>{fullDate(cert.notAfter)}</dd>
            <dt>SHA-1 指紋</dt>
            <dd className="mono">{cert.sha1}</dd>
            <dt>SHA-256 指紋</dt>
            <dd className="mono">{cert.sha256}</dd>
          </dl>
          <a className="btn btn-plain" href="/api/cert/root.crt" download="devdomain-root.crt">
            <Download />
            下載根憑證
          </a>
        </section>
      )}
    </>
  )
}
