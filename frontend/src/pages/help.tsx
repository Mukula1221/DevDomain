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
const spoken = () => ({ ok: t('正常'), warn: t('警告'), bad: t('異常'), wait: t('尚未完成') })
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
        {check.link && <Link className="btn btn-plain btn-small" to={check.link.to}>{check.link.text}</Link>}
      </div>
    </li>
  )
}

/** 照想做的事分組。 */
const uses = (): [group: string, all: [string, ReactNode][]][] => [
  [t('專案和分支'), [
    [t('自動偵測專案'), t('啟動 git 專案的伺服器後，會自動建立網域 https://資料夾名稱.localhost，可在專案的「設定」變更。')],
    [t('手動新增專案'), t('按搜尋上方的 + 並選擇資料夾。若網域只設定了 port，請在網域的「設定」填寫「伺服器的資料夾」。')],
    [t('從 DevDomain 啟動'), t('按「啟動」，完成時會通知。啟動指令可在專案的「設定」變更，伺服器輸出可在「log」檢視。')],
    [t('同時啟動多個專案'), t('在「總覽」勾選專案，再按「啟動已勾選的」。系統會記住勾選的專案。')],
    [t('依序啟動多個專案'), t('在「總覽」按「新增群組」並加入專案，再排好每個專案在第幾步。前一步都就緒後，才會啟動下一步。')],
    [t('一起啟動'), t('在專案的「設定」選擇「一起啟動的群組」，之後按「啟動」即可依序啟動整個群組。')],
    [t('準備新的分支'), t('在專案的「設定」填寫「複製到新分支的檔案」，例如 .env。啟動新的分支時會先複製，也可以設定自動安裝套件。')],
    [t('同時執行多個分支'), t('每個分支都有專屬網址，列於「狀態」。主要網址一次只能對應一個分支，按「改用這個分支」即可切換，已開啟的頁面需重新整理。')],
    [t('檢視所有專案'), t('「總覽」列出所有專案，點選後可檢視分支和網址。要移除專案，請在「更多操作」按「刪除」，電腦上的資料夾不受影響。')],
    [t('改用其他主機'), t('不在這台電腦執行某個服務時，可在專案的「設定」填寫測試環境的網址，不需修改其他專案的設定檔。')],
    [t('手機預覽'), t('在專案或網域的「更多操作」按「手機預覽」，並以手機掃描 QR code。手機必須與這台電腦在同一個網路，到期後自動關閉。')],
  ]],
  [t('網域'), [
    [t('手動新增網域'), t('按搜尋上方的 + 並選擇「網域」。可連線到其他電腦或 container 中的伺服器，或直接瀏覽電腦上的資料夾。')],
    [t('路徑規則、標頭、密碼'), t('在網域的「設定」調整，切換分支後仍然有效。')],
    [t('自動轉址到 https'), t('在專案的「設定」啟用。開啟 http://localhost:3000 時會轉址到 https 網域。')],
  ]],
  [t('container｜標題，好幾個'), [
    [t('檢視所有 container'), t('「Containers」頁列出 Docker 和 Podman 的 container，包含已停止的。compose 專案可以整組啟動和停止。')],
    [t('先啟動資料庫，再啟動專案'), t('在「Containers」頁按「加到群組」，或在群組的「設定」勾選 container。啟動群組時，container 就緒後才會啟動伺服器。')],
    [t('container 的網域'), t('在「設定」的「自動偵測」開啟「自動為 container 建立網域」。compose 服務為 https://服務.專案.localhost，其他使用 container 名稱。')],
  ]],
  [t('問題排查'), [
    [t('找出錯誤或回應緩慢的原因'), t('在「記錄」檢視連線、各網域的回應時間和事件。點選一筆連線，可檢視目標和錯誤原因。')],
    [t('檢視請求的完整內容'), t('在「連線」按「記錄完整內容」，之後的請求會保留標頭和內容，可編輯後重送，或存成假回應。')],
    [t('後端尚未完成，或測試緩慢的網路'), t('在網域的「模擬」新增「假回應」，或啟用「模擬網路」。')],
    [t('比較修改前後的效能'), t('在專案或網域的「壓力測試」執行測試，可檢視每秒請求數和回應時間，並與上一次的結果比較。')],
    [t('異常通知'), t('在「設定」的「通知」選擇 Slack、Microsoft Teams、Discord 或自訂網址。伺服器異常停止或啟動失敗時會傳送通知。')],
    [t('匯出記錄'), t('在「記錄」按「匯出」，支援 Excel、Apache、瀏覽器和 OpenTelemetry 等格式，並自動遮蔽密碼和 token。')],
  ]],
  [t('資料庫和信件'), [
    [t('連線到其他主機的資料庫'), t('在「Port 轉送」將本機 port 轉送到目標，工具連線到 localhost 即可。支援 Redis、MQTT 等服務，也可透過 SSH 主機。')],
    [t('檢視程式寄出的信件'), t('在「信件」按「開始收信」，並將程式的寄信主機設為 localhost、port 設為 1025。信件不會實際寄出。')],
  ]],
  [t('密碼'), [
    [t('限制他人修改設定'), t('在「設定」的「密碼」設定密碼，開啟管理畫面時需先登入。')],
    [t('網站登入保護'), t('在網域「設定」的「登入」填寫帳號密碼，或登入服務的網址，例如 Authelia、oauth2-proxy。')],
  ]],
]

const troubles = (): [string, ReactNode][] => [
  [t('開啟網域時顯示「不安全」的警告'), rich('尚未信任憑證，請<a>依照步驟設定</a>。若設定後仍顯示警告，請關閉所有瀏覽器視窗後重新開啟。', { a: (text) => <Link to="/settings/cert">{text}</Link> })],
  [t('未顯示專案'), t('請確認專案位於 git 儲存庫，且伺服器未以系統管理員身分執行。無法辨識的伺服器列於清單最下方，可設定網域、新增專案或指定專案。test、tests 資料夾中的不會列出。')],
  [t('已停止的專案仍在清單中'), t('偵測過的專案會保留，方便下次啟動。要移除請在「更多操作」按「刪除」，再次啟動伺服器時會重新顯示。')],
  [t('網頁顯示「沒有回應」'), t('伺服器尚未啟動，或使用其他 port。啟動後網頁會自動開啟。')],
  [t('切換分支時 port 被佔用'), t('其他伺服器使用相同的 port，請按「停止佔用的程式」。')],
  [t('啟動時顯示尚未安裝套件'), t('新的 worktree 沒有 node_modules。請按「安裝並啟動」，或依說明安裝後按「重試」。')],
  [t('啟動時顯示需要特定版本'), t('這台電腦缺少專案需要的 SDK 或 Node。請依說明安裝後按「重試」。')],
  [t('Visual Studio 顯示 port 被佔用'), t('專案已由 DevDomain 啟動。請先按「停止」，再從 Visual Studio 啟動。')],
  [t('分支網址無法登入'), t('登入服務通常只接受已登記的網址。請先按「改用這個分支」，再從主要網址登入。')],
  [t('電腦重新開機後無法開啟'), t('請先啟動 Docker 或 Podman，再啟動 DevDomain。設定和憑證會保留。在 Windows 上，可在「設定」選擇登入時開啟。')],
  [t('程式無法寄信'), t('請確認「信件」顯示「收信中」。程式在 container 中執行時，主機請填寫「信件」設定頁列出的位址。若顯示憑證錯誤，請關閉「支援加密（STARTTLS）」。')],
  [t('AI 工具無法連線到 DevDomain'), t('AI 工具可能在 DevDomain 啟動前已開啟。若管理畫面正常，請開啟新的對話。')],
]

const commands = (): [string, string][] => [
  ['server', t('列出專案、分支和 port')],
  ['server start shop', t('啟動專案，並等到可以開啟為止')],
  ['server use shop fix-cart', t('切換到 fix-cart 分支')],
  ['server logs shop -f', t('持續顯示伺服器輸出')],
  ['run npm run dev', t('在目前的終端機啟動，並加入專案')],
  ['save shop', t('儲存 shop 的網域，以便設定路徑規則、標頭和密碼')],
  ['events -f', t('持續顯示事件和操作者')],
  ['logs export -o requests.log', t('將連線記錄存成檔案')],
  ['port add 5433 db.internal:5432', t('將 localhost:5433 轉送到 db.internal:5432')],
  ['mail', t('列出收到的信件')],
  ['share shop', t('以手機掃描 QR code 預覽 shop')],
  ['password', t('重設管理畫面的密碼')],
  ['doctor', t('檢查環境，適用於無法開啟管理畫面時')],
  ['help', t('所有指令')],
]

const titles = (): Record<HelpTopic, string> => ({ check: t('檢查環境'), uses: t('使用教學'), troubles: t('疑難排解'), ai: t('AI 工具'), commands: t('指令') })

function Checks() {
  const { state, trusted } = useApp()
  const checks = checkAll(state!, trusted, currentOS()).toSorted((a, b) => urgency.indexOf(a.tone) - urgency.indexOf(b.tone))
  const wrong = checks.filter((c) => c.tone === 'bad' || c.tone === 'warn').length
  return (
    <section>
      <p role="status">{wrong === 0 ? t('一切正常。') : t('有{n}項需要處理。', wrong)}</p>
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
  const words = t('設定後，AI 可查詢專案、檢視 log 和信件、啟動和停止伺服器，但無法修改設定。')
  if (login.on)
    return (
      <section>
        <p>{words}</p>
        <p>{rich('管理畫面已設定密碼，需要 token。請在<a>「設定」的「密碼」</a>產生，並可檢視完整指令。', { a: (text) => <Link to="/settings/password">{text}</Link> })}</p>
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
              {text && <Copyable label={t('{tool}的設定方式', tool)} text={text} />}
              {link && (
                <a className="btn btn-plain" href={link}>
                  {t('加入{tool}', tool)}
                </a>
              )}
            </dd>
          </div>
        ))}
      </dl>
      <p>{t('設定後開啟新的對話，並輸入「列出 DevDomain 的專案」。')}</p>
    </section>
  )
}

const Commands = () => (
  <section>
    <p>{t('請在 DevDomain 資料夾開啟終端機執行。')}</p>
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
