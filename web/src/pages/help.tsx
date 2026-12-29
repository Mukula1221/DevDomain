import { CircleAlert, CircleCheck, LoaderCircle, TriangleAlert } from 'lucide-react'
import type { ReactNode } from 'react'
import { currentOS } from '../lib/browser'
import { type Check, checkAll, commandOf } from '../lib/checks'
import { connections } from '../lib/connect'
import { rich, t } from '../lib/lang'
import { type HelpTopic, helpTopics } from '../lib/places'
import { Link } from '../router'
import { useApp } from '../state'
import { Copyable } from '../ui/overlay'
import { Fold, Head, Tabs } from '../ui/page'

const icons = { ok: CircleCheck, warn: TriangleAlert, bad: CircleAlert, wait: LoaderCircle }
const spoken = () => ({ ok: t('正常'), warn: t('注意'), bad: t('有問題'), wait: t('還沒好') })
const urgency: Check['tone'][] = ['bad', 'warn', 'wait', 'ok']

function CheckRow({ check }: { check: Check }) {
  const Icon = icons[check.tone]
  return (
    <li data-tone={check.tone}>
      <Icon aria-label={spoken()[check.tone]} />
      <div>
        <b>{check.title}</b>
        {check.fix && <p>{check.fix}</p>}
        {check.command && <Copyable label={t('修正的指令')} text={check.command} />}
        {check.link && <Link to={check.link.to}>{check.link.text}</Link>}
      </div>
    </li>
  )
}

/** 照想做的事分組。 */
const uses = (): [group: string, all: [string, ReactNode][]][] => [
  [t('專案和分支'), [
    [t('專案自己出現'), t('照平常的方式開伺服器就會接上，專案要在 git 裡。網域是 https://資料夾名稱.localhost，在專案的「設定」可以改。')],
    [t('自己新增專案'), t('按搜尋上面的 +，選資料夾就好。已經有網域、只填了 port 的，在網域的「設定」填「伺服器的資料夾」。')],
    [t('從這裡啟動'), t('按「啟動」，開好會通知。指令猜錯時在專案的「設定」改。伺服器印出來的內容在「log」。')],
    [t('一次開好幾個'), t('在「總覽」勾選，按「啟動勾選的」就一次開好。勾過的會記住，下次還是勾著。')],
    [t('一起啟動'), t('常常要一起開的專案，在「設定」勾選「一起啟動的專案」。之後按一次「啟動」就全部開好。')],
    [t('好幾個分支一起開'), t('每個分支有自己的網址，寫在「狀態」裡。平常的網址只能接到其中一個，按「改用這個分支」就接過去，已經打開的頁面要重新整理。')],
    [t('看有哪些專案'), t('「總覽」一個專案一列，點進去看得到每個分支，和哪些網址會打開它。不要的在「更多操作」按「刪除」，電腦上的資料夾不會動到。')],
    [t('改用別台主機'), t('不想在這台電腦開某個服務時，在專案的「設定」填測試環境的網址。其他專案的設定檔不用改。')],
    [t('用手機看'), t('在專案或網域的「更多操作」按「用手機看」，用手機掃 QR code。手機要跟這台電腦在同一個網路，時間到會自己關掉。')],
  ]],
  [t('網域'), [
    [t('自己新增網域'), t('按搜尋上面的 +，選「網域」。可以接到別台電腦或 container 裡的伺服器，也可以直接看電腦上的一個資料夾。')],
    [t('container 的網域'), t('在「設定」的「自動接上」打開「container 也自動有網域」。用 compose 開的是 https://服務.專案.localhost，其他的用 container 的名稱。')],
    [t('路徑規則、標頭、密碼'), t('在網域的「設定」裡。改用別的分支時照舊。')],
    [t('自動轉到 https'), t('在專案的「設定」打開。打開 http://localhost:3000 就會轉到 https 網域。')],
  ]],
  [t('查問題'), [
    [t('查哪裡出錯或變慢'), t('在「記錄」看每一筆連線、每個網域的速度，還有發生過什麼事、是誰做的。點一筆連線，看得到接到哪個目標和錯誤原因。')],
    [t('看請求的完整內容'), t('在「連線」勾選「記下完整內容」，之後的請求點進去看得到標頭和內容，可以改一改再送，也可以存成假回應。')],
    [t('後端還沒好，或想試很慢的網路'), t('在網域的「測試」寫「假回應」，或打開「模擬網路」。開著的會寫在標題下面。')],
    [t('比較改之前和改之後的速度'), t('在專案或網域的「量速度」按一下，看得到每秒幾次、平均多快。改完程式再按一次，會跟上一次比。')],
    [t('出事時通知我'), t('在「設定」的「通知」選 Slack、Microsoft Teams、Discord 或自己的網址。伺服器自己停掉、沒有啟動成功時就會收到。')],
    [t('把記錄交給別的工具'), t('在「記錄」按「匯出」。可以用 Excel 打開，也有 Apache、瀏覽器和 OpenTelemetry 的格式。密碼和 token 會先遮掉。')],
  ]],
  [t('資料庫和信件'), [
    [t('連到別台主機的資料庫'), t('在「Port 轉送」把這台電腦的一個 port 接過去，工具連 localhost 就好。Redis、MQTT 這些也可以，也能透過 SSH 主機。')],
    [t('看程式寄出的信'), t('在「信件」按「開始收信」，程式寄信的主機填 localhost、port 填 1025。信會留在這裡，不會真的寄出去。')],
  ]],
  [t('密碼'), [
    [t('不讓別人改設定'), t('在「設定」的「密碼」設一個密碼，打開這個畫面就要先登入。')],
    [t('打開網站之前先登入'), t('在網域的「設定」的「登入」填帳號密碼，或填登入服務的網址，例如 Authelia、oauth2-proxy。')],
  ]],
]

const troubles = (): [string, ReactNode][] => [
  [t('打開網域有「不安全」的警告'), rich('還沒信任憑證，<a>照著做一次</a>。做過了還有的話，把瀏覽器全部關掉再打開。', { a: (text) => <Link to="/settings/cert">{text}</Link> })],
  [t('專案沒有出現'), t('確認專案在 git 裡，而且伺服器不是用系統管理員身分開的。認不出來的會列在清單最下面，可以取網域、新增專案，或指定是哪個專案。放在 test、tests 資料夾裡的不會列出來。')],
  [t('專案停掉了還在清單上'), t('看過的會一直留著，下次可以直接按「啟動」。不要的話，在「更多操作」按「刪除」，之後再開它的伺服器才會重新出現。')],
  [t('網頁寫「沒有回應」'), t('伺服器還沒開，或開在別的 port。開好之後，網頁會自己打開。')],
  [t('改用別的分支時說 port 被佔住'), t('有別的伺服器開在同一個 port，按旁邊的「停掉佔住的」。')],
  [t('按「啟動」說還沒安裝套件'), t('新的 worktree 沒有 node_modules。照說明執行一次，再按「再試一次」。')],
  [t('按「啟動」說要某個版本'), t('這台電腦沒有專案要的 SDK 或 Node。照說明裝好，再按「再試一次」。')],
  [t('Visual Studio 說 port 被佔用'), t('專案已經從 DevDomain 啟動了。先按「停止」，再從 Visual Studio 開。')],
  [t('分支的網址不能登入'), t('登入服務通常只認登記過的網址。先按那個分支的「改用這個分支」，再從平常的網址登入。')],
  [t('電腦重開機之後打不開'), t('先開 Docker 或 Podman，再啟動 DevDomain。設定和憑證都還在。')],
  [t('程式寄不出信'), t('先看「信件」有沒有寫「收信中」。程式在 container 裡的話不能填 localhost，要填的位址寫在「信件」的「設定」。程式說憑證不對的話，把那裡的「可以加密（STARTTLS）」關掉。')],
  [t('AI 工具說連不上 DevDomain'), t('通常是 AI 工具比 DevDomain 早開。這個畫面打得開的話，開一個新的對話就好。')],
]

const commands = (): [string, string][] => [
  ['server', t('列出專案、分支和 port')],
  ['server start shop', t('啟動專案，等到打得開才結束')],
  ['server use shop fix-cart', t('切換到 fix-cart 這個分支')],
  ['server logs shop -f', t('持續看伺服器印出來的內容')],
  ['run npm run dev', t('在目前的終端機啟動，並接上專案')],
  ['save shop', t('把 shop 的網域存起來，才能改路徑規則、標頭和密碼')],
  ['events -f', t('持續看發生了什麼事，和是誰做的')],
  ['logs export -o requests.log', t('把連線記錄存成檔案')],
  ['port add 5433 db.internal:5432', t('程式連 localhost:5433 就會到 db.internal:5432')],
  ['mail', t('列出收到的信')],
  ['share shop', t('用手機掃 QR code 看 shop')],
  ['password', t('重設管理畫面的密碼')],
  ['doctor', t('檢查環境。這個畫面打不開時用')],
  ['help', t('全部的指令')],
]

const titles = (): Record<HelpTopic, string> => ({ check: t('檢查環境'), uses: t('怎麼用'), troubles: t('遇到問題'), ai: t('AI 工具'), commands: t('指令') })

function Checks() {
  const { state, trusted } = useApp()
  const checks = checkAll(state!, trusted, currentOS()).toSorted((a, b) => urgency.indexOf(a.tone) - urgency.indexOf(b.tone))
  const wrong = checks.filter((c) => c.tone === 'bad' || c.tone === 'warn').length
  return (
    <section>
      <p role="status">{wrong === 0 ? t('都正常。') : t('有{n}項可以處理。', wrong)}</p>
      <ul className="checks-list">
        {checks.map((c) => (
          <CheckRow key={c.id} check={c} />
        ))}
      </ul>
    </section>
  )
}

const Uses = () =>
  uses().map(([group, all]) => (
    <section key={group}>
      <h2>{group}</h2>
      <dl className="uses">
        {all.map(([title, text]) => (
          <div key={title}>
            <dt>{title}</dt>
            <dd>{text}</dd>
          </div>
        ))}
      </dl>
    </section>
  ))

const Troubles = () => (
  <div className="fields">
    {troubles().map(([title, text]) => (
      <Fold key={title} title={title}>
        <p>{text}</p>
      </Fold>
    ))}
  </div>
)

function Assistants() {
  const { app, login } = useApp().state!
  const words = t('接好之後，AI 可以查專案、看 log 和信件、啟動和停止伺服器，但是不能改設定。')
  if (login.on)
    return (
      <section>
        <p>{words}</p>
        <p>{rich('管理畫面有設密碼，要帶 token。在<a>「設定」的「密碼」</a>產生，那裡也有完整的指令。', { a: (text) => <Link to="/settings/password">{text}</Link> })}</p>
      </section>
    )
  return (
    <section>
      <p>{words}</p>
      <dl className="connect">
        {connections(app.uiPort).map(({ tool, text, link, note }) => (
          <div key={tool}>
            <dt>{tool}</dt>
            <dd>
              {note}
              {text && <Copyable label={t('{tool}的接法', tool)} text={text} />}
              {link && (
                <a className="btn btn-plain" href={link}>
                  {t('加到{tool}', tool)}
                </a>
              )}
            </dd>
          </div>
        ))}
      </dl>
      <p>{t('接好之後開一個新的對話，請 AI「列出 DevDomain 的專案」。')}</p>
    </section>
  )
}

const Commands = () => (
  <section>
    <p>{t('在 DevDomain 的資料夾打開終端機執行。')}</p>
    <dl className="commands">
      {commands().map(([command, text]) => (
        <div key={command}>
          <dt>
            <code>{commandOf(currentOS(), command)}</code>
          </dt>
          <dd>{text}</dd>
        </div>
      ))}
    </dl>
  </section>
)

const pages: Record<HelpTopic, () => ReactNode> = { check: Checks, uses: Uses, troubles: Troubles, ai: Assistants, commands: Commands }

export function HelpPage({ topic }: { topic: HelpTopic }) {
  const Page = pages[topic]
  return (
    <>
      <title>{t('說明 - DevDomain')}</title>
      <Head title={t('說明')} />
      <Tabs label={t('說明的分類')} items={helpTopics.map((x) => ({ to: x === 'check' ? '/help' : `/help/${x}`, title: titles()[x], current: x === topic }))} />
      <div className="body" key={topic}>
        <Page />
      </div>
    </>
  )
}
