import { Check, Globe, Plus } from 'lucide-react'
import type { ReactNode } from 'react'
import { api } from '../lib/api'
import { currentOS } from '../lib/browser'
import { connectCommand } from '../lib/container'
import { rich, t } from '../lib/lang'
import type { Site } from '../lib/types'
import { Link, navigate } from '../router'
import { useApp } from '../state'
import { Button } from '../ui/controls'
import { Copyable } from '../ui/overlay'
import { Head } from '../ui/page'

const page = () => `<!doctype html><meta charset="utf-8"><title>${t('已連線')}</title><body style="font:600 32px/1.5 system-ui;display:grid;place-items:center;height:100vh;margin:0"><p>${t('已連線，https 正常。')}</p>`

/** 還沒有任何網域的時候，教使用者怎麼開始。有了第一個，這一頁就會換成那個網域。 */
export function Welcome() {
  const { state, trusted, run, isBusy } = useApp()
  const sample = async () => {
    const site: Site = { ...structuredClone(state!.defaults.site), name: t('範例'), domains: ['hello.localhost'], type: 'respond', contentType: 'text/html; charset=utf-8', body: page() }
    navigate(`/site/${(await api.createSite({ site })).id}`)
  }
  const steps: { done?: boolean; title: string; text: ReactNode }[] = [
    {
      done: trusted === true,
      title: t('讓瀏覽器信任憑證'),
      text: rich('<a>依照步驟設定</a>後，開啟網域時不會顯示警告。', { a: (text) => <Link to="/settings/cert">{text}</Link> }),
    },
    ...(state!.host.enabled
      ? []
      : [
          {
            title: t('連接這台電腦'),
            text: (
              <>
                {t('container 無法讀取或啟動這台電腦上的專案。請在終端機執行以下指令，會安裝相同版本並保留設定：')}
                <Copyable label={t('連接這台電腦的指令')} text={connectCommand(currentOS(), state!.app.uiPort)} />
              </>
            ),
          },
        ]),
    { title: t('啟動專案的伺服器'), text: rich('以平常的方式啟動即可，例如 Visual Studio 或 npm run dev，專案會自動顯示。也可以<a>選擇資料夾新增專案</a>。', { a: (text) => <Link to="/new">{text}</Link> }) },
    { title: t('按「開啟」'), text: t('透過 https 網址檢視專案。') },
  ]
  return (
    <>
      <title>DevDomain</title>
      <Head title={t('開始使用')} />
      <div className="body">
        <ol className="guide">
          {steps.map((s) => (
            <li key={s.title} data-done={s.done || undefined}>
              <b>
                {s.title}
                {s.done && <Check aria-label={t('已完成')} />}
              </b>
              {!s.done && <div className="guide-text">{s.text}</div>}
            </li>
          ))}
        </ol>
        <section>
          <h2>{t('伺服器不在這台電腦上')}</h2>
          <p>{t('伺服器位於其他電腦或 container 時，請手動填寫網域和位址。')}</p>
          <div className="row">
            <Link to="/new?kind=site" className="btn btn-plain">
              <Plus />
              {t('新增網域')}
            </Link>
            <Button tone="quiet" busy={isBusy('sample')} disabled={!state?.config} onClick={() => run('sample', sample, { done: t('已新增 hello.localhost') })}>
              <Globe />
              {t('使用範例')}
            </Button>
          </div>
        </section>
      </div>
    </>
  )
}
