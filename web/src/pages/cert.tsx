import { Download, LockKeyhole, LockKeyholeOpen } from 'lucide-react'
import { useState } from 'react'
import { currentOS, type OS } from '../lib/browser'
import { fullDate } from '../lib/time'
import { useApp } from '../state'
import { Segmented } from '../ui/controls'
import { Copyable } from '../ui/overlay'
import { useTrust } from './trust'

const systems: readonly (readonly [OS, string])[] = [
  ['windows', 'Windows'],
  ['mac', 'macOS'],
  ['linux', 'Linux'],
]

function Steps({ os, sha1 }: { os: OS; sha1: string }) {
  if (os === 'windows')
    return (
      <ol className="steps">
        <li>
          在 DevDomain 的資料夾打開終端機，執行：
          <Copyable label="信任憑證的指令" text=".\devdomain trust" />
        </li>
        <li>Windows 會問要不要安裝憑證，按「是」。不需要系統管理員權限。</li>
        <li>回到這一頁，上面會變成「已經信任」。沒有變的話，把瀏覽器全部關掉再打開。</li>
        <li>
          不用了就移除：
          <Copyable label="移除憑證的指令" text=".\devdomain untrust" />
        </li>
      </ol>
    )
  if (os === 'mac')
    return (
      <ol className="steps">
        <li>
          在 DevDomain 的資料夾打開終端機，執行：
          <Copyable label="信任憑證的指令" text="./devdomain.sh trust" />
        </li>
        <li>macOS 會要你輸入登入密碼。</li>
        <li>回到這一頁，上面會變成「已經信任」。沒有變的話，把瀏覽器全部關掉再打開。</li>
        <li>
          不用了就移除：
          <Copyable label="移除憑證的指令" text={`security delete-certificate -Z ${sha1} ~/Library/Keychains/login.keychain-db`} />
        </li>
      </ol>
    )
  return (
    <ol className="steps">
      <li>
        在 DevDomain 的資料夾打開終端機，執行：
        <Copyable label="信任憑證的指令" text="./devdomain.sh trust" />
      </li>
      <li>要輸入 sudo 密碼。Chrome 和 Firefox 有自己的憑證清單，要先裝好 certutil（Ubuntu 的套件叫 libnss3-tools）才會一起加進去。</li>
      <li>回到這一頁，上面會變成「已經信任」。沒有變的話，把瀏覽器全部關掉再打開。</li>
      <li>
        不用了就移除：
        <Copyable label="移除憑證的指令" text="./devdomain.sh untrust" />
      </li>
    </ol>
  )
}

export function CertPage() {
  const { state } = useApp()
  const running = state?.service.state === 'running'
  const trusted = useTrust(state?.app.trustUrl ?? '', running)
  const [os, setOS] = useState<OS>(currentOS)
  if (!state) return <div className="skeleton" role="status" aria-label="讀取中" />
  const { cert } = state

  const verdict = !running ? 'Caddy 沒有在執行，現在沒辦法檢查' : trusted === null ? '正在檢查' : trusted ? '這個瀏覽器已經信任憑證' : '這個瀏覽器還不信任憑證'
  return (
    <>
      <div className="page-head">
        <h1>憑證</h1>
      </div>
      <section className="verdict" data-ok={trusted ?? undefined}>
        {trusted ? <LockKeyhole aria-hidden="true" /> : <LockKeyholeOpen aria-hidden="true" />}
        <div role="status">
          <h2>{verdict}</h2>
          {trusted === false && <p>打開網域會看到「不安全」的警告。照下面做一次，之後新增網域都不用再做。</p>}
          {trusted && <p>打開網域不會有警告。</p>}
        </div>
      </section>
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
