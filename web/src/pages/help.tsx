import { CircleAlert, CircleCheck, LoaderCircle, TriangleAlert } from 'lucide-react'
import type { ReactNode } from 'react'
import { currentOS } from '../lib/browser'
import { type Check, checkAll, commandOf } from '../lib/checks'
import { connections } from '../lib/connect'
import { Link } from '../router'
import { useApp } from '../state'
import { Copyable } from '../ui/overlay'
import { Steps, useSteps } from './guide'
import { useTrust } from './trust'

const icons = { ok: CircleCheck, warn: TriangleAlert, bad: CircleAlert, wait: LoaderCircle }
const spoken = { ok: '正常', warn: '注意', bad: '有問題', wait: '還沒好' }

function CheckRow({ check }: { check: Check }) {
  const Icon = icons[check.tone]
  return (
    <li className="check-row" data-tone={check.tone}>
      <Icon aria-label={spoken[check.tone]} />
      <div>
        <b>{check.title}</b>
        {check.fix && <p>{check.fix}</p>}
        {check.command && <Copyable label="修正的指令" text={check.command} />}
        {check.link && <Link to={check.link.to}>{check.link.text}</Link>}
      </div>
    </li>
  )
}

const uses: [string, ReactNode][] = [
  ['專案自己出現', '照平常的方式開 server 就會接上，專案要在 git 裡。網域是 https://資料夾名稱.localhost，按「編輯」可以改。'],
  ['切換分支', '同一個專案開了兩份時，那一列會變成選單。選了之後網址不變，換的是背後的 server。已經打開的頁面要重新整理。'],
  ['從這裡啟動', '按「啟動」。指令猜錯時按「編輯」改。log 在「連線記錄」頁的「server log」。'],
  ['一起啟動', '常常要一起開的專案，在「編輯」勾選「一起啟動的專案」。之後按一次「啟動」就全部開好。'],
  ['自動轉到 https', '在「編輯」打開。打開 http://localhost:3000 就會轉到 https 網域。'],
  ['改用別台主機', '不想在本機開某個服務時，在「編輯」填測試環境的網址。其他專案的設定檔不用改。'],
  ['自己新增網域', '目標在別台電腦、在 container 裡，或要設定路徑規則時用。填網域和 port 就好。'],
]

const troubles: [string, ReactNode][] = [
  ['打開網域有「不安全」的警告', <>還沒信任憑證，<Link to="/cert">照著做一次</Link>。做過了還有的話，把瀏覽器全部關掉再打開。</>],
  ['專案沒有出現', '確認專案在 git 裡，而且 server 不是用系統管理員身分開的。認不出來的會列在「網域」頁最下面，可以自己指定。放在 test、tests 資料夾裡的不會列出來。'],
  ['專案停掉了還在清單上', '看過的會一直留著，下次可以直接按「啟動」。不要的話，在「更多操作」按「從清單移除」。'],
  ['網頁寫「沒有回應」', '開發 server 沒開，或只聽 IPv6。Vite 和 Angular 啟動時加上 --host 127.0.0.1。'],
  ['切換時說 port 被佔住', '有別的 server 開在同一個 port，按那一列的「停掉」。'],
  ['按「啟動」說還沒安裝套件', '新的 worktree 沒有 node_modules。照說明執行一次，再按「再試一次」。'],
  ['按「啟動」說要某個版本', '這台電腦沒有專案要的 SDK 或 Node。照說明裝好，再按「再試一次」。'],
  ['Visual Studio 說 port 被佔用', '專案已經從 DevDomain 啟動了。先按「停止」，再從 Visual Studio 開。'],
  ['分支的網址不能登入', '登入服務通常只認登記過的網址。先切換到那個分支，再從平常的網址登入。'],
  ['電腦重開機之後打不開', '先開 Docker 或 Podman，再啟動 DevDomain。設定和憑證都還在。'],
  ['AI 工具說連不上 DevDomain', '通常是 AI 工具比 DevDomain 早開。這個畫面打得開的話，開一個新的對話就好。'],
]

export function HelpPage() {
  const { state } = useApp()
  const trusted = useTrust(state?.app.trustUrl ?? '', state?.service.state === 'running')
  if (!state) return <div className="skeleton" role="status" aria-label="讀取中" />
  return <Help state={state} trusted={trusted} />
}

function Help({ state, trusted }: { state: NonNullable<ReturnType<typeof useApp>['state']>; trusted: boolean | null }) {
  const os = currentOS()
  const steps = useSteps(state, trusted)
  const checks = checkAll(state, trusted, os)
  const wrong = checks.filter((c) => c.tone === 'bad' || c.tone === 'warn').length
  const commands: [string, string][] = [
    ['server', '列出專案、分支和 port'],
    ['server start shop', '啟動專案，等到打得開才結束'],
    ['server use shop fix-cart', '切換到 fix-cart 這個分支'],
    ['server logs shop -f', '持續看 server 印出來的內容'],
    ['run npm run dev', '在目前的終端機啟動，並接上專案'],
    ['doctor', '檢查環境。這個畫面打不開時用'],
    ['help', '全部的指令'],
  ]
  return (
    <>
      <div className="page-head">
        <h1>說明</h1>
      </div>
      <section>
        <h2>檢查環境</h2>
        <p role="status">{wrong === 0 ? '都正常。' : `有 ${wrong} 項可以處理。`}</p>
        <ul className="check-list">
          {checks.map((c) => (
            <CheckRow key={c.id} check={c} />
          ))}
        </ul>
      </section>
      {steps.some((s) => !s.done) && (
        <section>
          <h2>開始使用</h2>
          <Steps steps={steps} />
        </section>
      )}
      <section>
        <h2>怎麼用</h2>
        <dl className="uses">
          {uses.map(([title, text]) => (
            <div key={title}>
              <dt>{title}</dt>
              <dd>{text}</dd>
            </div>
          ))}
        </dl>
      </section>
      <section>
        <h2>接到 AI 工具</h2>
        <p>接好之後，AI 可以查專案、看 log、啟動和停止 server，但是不能改設定。</p>
        <dl className="uses connect">
          {connections(state.app.uiPort).map(({ tool, text, link, note }) => (
            <div key={tool}>
              <dt>{tool}</dt>
              <dd>
                {note}
                {text && <Copyable label={`${tool} 的接法`} text={text} />}
                {link && (
                  <a className="btn btn-plain" href={link}>
                    加到 {tool}
                  </a>
                )}
              </dd>
            </div>
          ))}
        </dl>
        <p>接好之後開一個新的對話，請 AI「列出 DevDomain 的專案」。</p>
      </section>
      <section>
        <h2>遇到問題</h2>
        {troubles.map(([title, text]) => (
          <details key={title}>
            <summary>{title}</summary>
            <p>{text}</p>
          </details>
        ))}
      </section>
      <section>
        <h2>常用指令</h2>
        <p>在 DevDomain 的資料夾打開終端機執行。</p>
        <dl className="commands">
          {commands.map(([command, text]) => (
            <div key={command}>
              <dt>
                <code>{commandOf(os, command)}</code>
              </dt>
              <dd>{text}</dd>
            </div>
          ))}
        </dl>
      </section>
    </>
  )
}
