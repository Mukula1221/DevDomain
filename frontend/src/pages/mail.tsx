import { ArrowLeft, Download, Paperclip, Play, Trash2 } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import { useDraft, useReveal, useSubmit } from '../hooks'
import { api } from '../lib/api'
import { decoded, type EdgeView, hiddenCopies, type Letter, linkify, type MailDetail, mailFields, type MailList, type MailSettings } from '../lib/edge'
import { settingLabels } from '../lib/labels'
import { list, t } from '../lib/lang'
import { poll } from '../lib/poll'
import { messageOf } from '../lib/problems'
import { sendable } from '../lib/settings'
import { bytes } from '../lib/requests'
import { clock, dateTime } from '../lib/time'
import type { Settings } from '../lib/types'
import { useRemembered } from '../preferences'
import { Link, navigate } from '../router'
import { Alarm, Notice } from '../site/status'
import { useApp } from '../state'
import { AmountField, Button, CheckField, Field, Keeping, NumberInput, PauseIcon, SearchBox, Segmented } from '../ui/controls'
import { Confirm, Copyable } from '../ui/overlay'
import { Dot, Empty, Form, Head, Loading, Tabs } from '../ui/page'
import { PublishHint } from './ports'
import { AllKept } from './settings'

/** 一次多列幾封。 */
const PAGE = 200
/** 原始內容最多顯示幾個字，附件很大時畫面才不會卡住。 */
const MOST = 300_000

const subjectOf = (l: Pick<Letter, 'subject'>) => decodeSubject(l.subject) || t('無標題')

/** 後端解不開的編碼會留著原樣，例如 =?big5?B?xXeq7w==?=。 */
export const decodeSubject = (text: string) =>
  text.replace(/=\?([^?\s]+)\?b\?([^?\s]*)\?=/gi, (whole, charset: string, raw: string) => {
    const { text: found, unknown } = decoded({ text: '', charset, raw })
    return unknown ? whole : found
  })

/** 今天的只寫時間。 */
const when = (iso: string) => (new Date(iso).toDateString() === new Date().toDateString() ? clock(iso).slice(0, 5) : dateTime(iso))

/** 程式要填的設定。 */
function HowTo({ port }: { port: number }) {
  const { app } = useApp().state!
  return (
    <div className="hosts">
      <p>{t('將程式的寄信設定改為以下內容，不需帳號密碼：')}</p>
      <Copyable label={t('寄信的設定')} text={`SMTP_HOST=localhost\nSMTP_PORT=${port}`} />
      {app.hostDetected && <p className="fine">{t('程式在 container 中執行時，主機請填{address}。', app.hostAddress)}</p>}
      <PublishHint port={port} />
    </div>
  )
}

/** 收到的信，每隔一下就問一次。 */
function useLetters(query: string) {
  const [limit, setLimit] = useState(PAGE)
  const [got, setGot] = useState<MailList | null>(null)
  const load = useCallback(async () => setGot(await api.mail.list(query, limit)), [query, limit])
  useEffect(
    () =>
      poll(async () => {
        try {
          await load()
        } catch {
          // 這次問失敗就等下一次，畫面留著上次的內容
        }
        return 2000
      }),
    [load],
  )
  return { got, load, more: () => setLimit((n) => n + PAGE) }
}

function LetterRow({ letter: l, current }: { letter: Letter; current: boolean }) {
  return (
    <li>
      <Link to={`/mail/${l.id}`} aria-current={current ? 'page' : undefined} className="letter">
        <span className="letter-top">
          <b data-new={!l.read || undefined}>{decodeSubject(l.from).replace(/ <[^>]*>$/, '') || l.sender || t('無寄件人')}</b>
          <time dateTime={l.at}>{when(l.at)}</time>
        </span>
        <span className="letter-subject">
          {!l.read && <Dot tone="moving" label={t('未讀')} />}
          <span>{subjectOf(l)}</span>
          {l.files > 0 && <Paperclip aria-label={t('有附件')} />}
        </span>
        <small>{l.preview}</small>
      </Link>
    </li>
  )
}

type View = 'html' | 'text' | 'raw'

function Raw({ id }: { id: number }) {
  const [text, setText] = useState<string | null>(null)
  const [cut, setCut] = useState(false)
  useEffect(() => {
    let stopped = false
    const read = async () => {
      const reader = (await api.mail.raw(id)).pipeThrough(new TextDecoderStream()).getReader()
      let all = ''
      while (!stopped && all.length <= MOST) {
        const { done, value } = await reader.read()
        if (done) break
        all += value
      }
      void reader.cancel()
      if (stopped) return
      setCut(all.length > MOST)
      setText(all.slice(0, MOST))
    }
    read().catch((e: unknown) => !stopped && setText(messageOf(e)))
    return () => {
      stopped = true
    }
  }, [id])
  if (text === null) return <Loading />
  return (
    <>
      <pre className="command letter-text">{text}</pre>
      {cut && <p className="fine">{t('內容過長，僅顯示部分。按「下載」取得完整內容。')}</p>}
    </>
  )
}

function PlainText({ mail }: { mail: MailDetail }) {
  const { text, unknown } = decoded(mail.text)
  if (unknown) return <Empty>{t('無法顯示{charset}編碼的內容。', unknown)}</Empty>
  return (
    <>
      {mail.converted && <p className="fine">{t('這封信沒有純文字內容，以下由網頁格式轉換。')}</p>}
      <pre className="letter-text">
        {linkify(text.trimEnd()).map((x, i) =>
          typeof x === 'string' ? (
            x
          ) : (
            <a key={i} href={x.url} target="_blank" rel="noreferrer">
              {x.url}
            </a>
          ),
        )}
      </pre>
    </>
  )
}

/** 網頁格式的信。放在框框裡，不執行程式，也碰不到這個畫面。外面的圖片要按了才載入，不然寄件人會知道有人看了。 */
function Page({ mail }: { mail: MailDetail }) {
  const [images, setImages] = useState(false)
  return (
    <>
      {mail.remote && !images && (
        <Notice mild title={t('未載入外部圖片。')}>
          <Button className="btn-small" onClick={() => setImages(true)}>
            {t('載入圖片')}
          </Button>
        </Notice>
      )}
      <iframe className="letter-page" sandbox="allow-popups allow-popups-to-escape-sandbox" title={subjectOf(mail)} src={`/api/mail/${mail.id}/html${images ? '?images=1' : ''}`} />
    </>
  )
}

function Reader({ id, onChanged }: { id: number; onChanged: () => Promise<void> }) {
  const { run, isBusy, refresh } = useApp()
  const [mail, setMail] = useState<MailDetail | null>(null)
  const [error, setError] = useState('')
  const [view, setView] = useRemembered('mail-view', 'html')
  useEffect(() => {
    let stopped = false
    const open = async () => {
      const got = await api.mail.get(id)
      if (stopped) return
      setMail(got)
      if (got.read) return
      await api.mail.read(id)
      await Promise.all([onChanged(), refresh()]) // 左邊的數字要跟著變
    }
    open().catch((e: unknown) => !stopped && setError(messageOf(e)))
    return () => {
      stopped = true
    }
  }, [id, onChanged, refresh])
  const back = (
    <Link to="/mail" className="back">
      <ArrowLeft />
      {t('收件匣')}
    </Link>
  )
  if (error)
    return (
      <article className="reader">
        {back}
        <Empty>{error}</Empty>
      </article>
    )
  if (!mail)
    return (
      <article className="reader">
        {back}
        <Loading />
      </article>
    )
  const remove = async () => {
    await api.mail.remove(id)
    navigate('/mail', { replace: true })
    await onChanged()
  }
  const views: (readonly [View, string])[] = [...(mail.html ? [['html', t('網頁｜信的格式')] as const] : []), ['text', t('純文字')], ['raw', t('原始內容')]]
  const shown = views.find(([v]) => v === view)?.[0] ?? views[0]![0]
  const hidden = hiddenCopies(mail.to, mail.headers)
  const files = mail.parts.filter((p) => !p.inline)
  const facts: [string, string][] = [
    [t('寄件人'), decodeSubject(mail.from) || mail.sender],
    [t('收件人'), list(mail.to.filter((x) => !hidden.includes(x)))],
    [t('密件副本'), list(hidden)],
    [t('時間'), dateTime(mail.at)],
  ]
  return (
    <article className="reader">
      {back}
      <header>
        <h2>{subjectOf(mail)}</h2>
        <a className="btn btn-plain btn-small" href={`/api/mail/${id}/raw`} download>
          <Download />
          {t('下載')}
        </a>
        <Button className="btn-small" busy={isBusy('mail')} onClick={() => run('mail', remove, { done: t('已刪除{what}', subjectOf(mail)) })}>
          <Trash2 />
          {t('刪除')}
        </Button>
      </header>
      <dl className="facts">
        {facts.map(
          ([name, value]) =>
            value && (
              <div key={name}>
                <dt>{name}</dt>
                <dd>{value}</dd>
              </div>
            ),
        )}
      </dl>
      {files.length > 0 && (
        <ul className="row" aria-label={t('附件')}>
          {files.map((p) => (
            <li key={p.n}>
              <a className="btn btn-plain btn-small" href={`/api/mail/${id}/part/${p.n}`} download>
                <Paperclip />
                {decodeSubject(p.name) || p.type} <small>{bytes(p.size)}</small>
              </a>
            </li>
          ))}
        </ul>
      )}
      <Segmented label={t('檢視方式')} value={shown} options={views} onChange={setView} />
      {shown === 'html' && <Page mail={mail} key={id} />}
      {shown === 'text' && <PlainText mail={mail} />}
      {shown === 'raw' && <Raw id={id} key={id} />}
    </article>
  )
}

/** 收到的信：左邊清單、右邊內容。手機寬度分成兩頁。 */
function Inbox({ id, settings, edge }: { id: string; settings: Settings; edge: EdgeView }) {
  const [query, setQuery] = useState('')
  const { got, load, more } = useLetters(query.trim())
  const now = edge.state!.mail
  if (now.total === 0)
    return now.state === 'listening' ? (
      <Empty>
        <p>{t('尚無信件。')}</p>
        <HowTo port={settings.mailPort} />
      </Empty>
    ) : null
  const chosen = Number(id)
  return (
    <div className="mailbox" data-open={id || undefined}>
      <div className="letters">
        <SearchBox label={t('搜尋信件')} value={query} onChange={setQuery} />
        {!got ? (
          <Loading />
        ) : got.letters.length === 0 ? (
          <p className="fine">{t('沒有符合條件的信件。')}</p>
        ) : (
          <ul>
            {got.letters.map((l) => (
              <LetterRow key={l.id} letter={l} current={l.id === chosen} />
            ))}
          </ul>
        )}
        {got?.more && (
          <Button tone="quiet" onClick={more}>
            {t('顯示更多')}
          </Button>
        )}
      </div>
      {chosen > 0 ? <Reader key={id} id={chosen} onChanged={load} /> : <Empty>{t('選擇信件以檢視內容。')}</Empty>}
    </div>
  )
}

/** 收信的設定。跟「設定」頁存在同一個地方，只換自己的那幾項。 */
function MailForm({ settings, edge }: { settings: Settings; edge: EdgeView }) {
  const { refresh, notify } = useApp()
  const { draft, dirty, set, stored, discard } = useDraft<MailSettings>(mailFields(settings))
  const next = sendable({ ...settings, ...draft, mailOn: settings.mailOn })
  const { form, busy, errors, submit, clear } = useSubmit([''], { value: draft, ask: () => [api.check('settings', next)] })
  const names = settingLabels()
  const usual = useApp().state!.defaults.settings.mailKeep
  useReveal()
  const save = () =>
    submit(async () => {
      await api.saveSettings(next)
      await stored(refresh)
      notify(t('已儲存設定'))
    })
  return (
    <Form form={form} dirty={dirty} busy={busy} errors={errors} onSubmit={() => void save()} onDiscard={() => (discard(), clear())}>
      <div className="fields">
        <Field label={names.mailPort} error={errors['settings.mailPort']}>
          {(p) => <NumberInput {...p} min={1} max={65535} value={draft.mailPort} onChange={(mailPort) => set({ mailPort })} />}
        </Field>
        <Field name="mailKeep" label={names.mailKeep} tip={draft.mailKeep === 0 ? <AllKept /> : t('超過時刪除最舊的信件。')} error={errors['settings.mailKeep']}>
          {(p) => <Keeping {...p} value={draft.mailKeep} unit={t('封｜單位')} usual={usual} onChange={(mailKeep) => set({ mailKeep })} />}
        </Field>
        <AmountField label={names.mailMaxSize} error={errors['settings.mailMaxSize']} value={draft.mailMaxSize} units={['KB', 'MB']} onChange={(mailMaxSize) => set({ mailMaxSize })} />
        <CheckField checked={draft.mailTLS} label={names.mailTLS} tip={t('程式要求加密時才需開啟，且程式必須信任 DevDomain 的憑證。')} onChange={(mailTLS) => set({ mailTLS })} />
        {edge.by === 'host' && <CheckField checked={draft.mailNotify} label={names.mailNotify} onChange={(mailNotify) => set({ mailNotify })} />}
      </div>
      <section>
        <h2>{t('程式的寄信設定')}</h2>
        <HowTo port={settings.mailPort} />
      </section>
    </Form>
  )
}

function Clear({ total, onClose }: { total: number; onClose: () => void }) {
  const { run } = useApp()
  const clear = async () => {
    await api.mail.clear()
    navigate('/mail', { replace: true })
  }
  return (
    <Confirm title={t('要刪除全部信件嗎？')} confirm={t('全部刪除')} busyKey="mail" onClose={onClose} onConfirm={() => run('mail', clear, { done: t('已刪除全部信件') })}>
      <p>{t('將刪除{n}封信件，無法復原。', total)}</p>
    </Confirm>
  )
}

/** 收下開發中的程式寄出的信。id 是哪一封，空白是清單，settings 是收信的設定。 */
export function MailPage({ id }: { id: string }) {
  const { state, run, isBusy } = useApp()
  const { config, edge } = state!
  const [clearing, setClearing] = useState(false)
  const settings = config?.settings
  const now = edge.state?.mail
  const on = settings?.mailOn ?? false
  const flip = () => void run('mail-switch', () => api.mail.switch(!on), { done: on ? t('已停止收信') : t('已開始收信') })
  const busy = isBusy('mail-switch')
  const power = (
    <Button tone={on ? 'plain' : 'fill'} busy={busy} disabled={!settings} onClick={flip}>
      {!busy && (on ? <PauseIcon /> : <Play />)}
      {on ? t('停止收信') : t('開始收信')}
    </Button>
  )
  const fresh = !on && now?.total === 0 && id !== 'settings' // 還沒用過，按鈕放在說明下面
  const text = !edge.online ? t('無法取得狀態') : now!.state === 'listening' ? t('收信中') : now!.state === 'paused' ? t('未啟用') : t('無法啟動')
  const tone = !edge.online ? 'off' : now!.state === 'listening' ? 'on' : now!.state === 'paused' ? 'off' : 'bad'
  return (
    <>
      <title>{t('信件 - DevDomain')}</title>
      <Head
        title={t('信件')}
        below={
          <p className="status" data-tone={tone}>
            <Dot tone={tone} />
            <span>{text}</span>
            {on && <span className="status-copy">{`localhost:${settings!.mailPort}`}</span>}
          </p>
        }
      >
        {now && now.total > 0 && (
          <Button onClick={() => setClearing(true)}>
            <Trash2 />
            {t('全部刪除')}
          </Button>
        )}
        {!fresh && power}
      </Head>
      <Tabs
        label={t('信件')}
        items={[
          { to: '/mail', title: t('收件匣'), current: id !== 'settings' },
          { to: '/mail/settings', title: t('設定'), current: id === 'settings' },
        ]}
      />
      <div className="body">
        {now && now.why && <Alarm title={now.why}>{now.state === 'busy' && t('釋放後會自動恢復。')}</Alarm>}
        {!settings ? null : id === 'settings' ? (
          <MailForm settings={settings} edge={edge} />
        ) : !now ? (
          <Empty>{edge.by === 'host' ? t('背景程式未執行，無法顯示信件。恢復執行後會重新顯示。') : t('收信功能啟動中。')}</Empty>
        ) : fresh ? (
          <Empty>
            <p>{t('攔截開發中程式寄出的信件，不會實際送達收件人。')}</p>
            {power}
          </Empty>
        ) : (
          <Inbox id={id} settings={settings} edge={edge} />
        )}
      </div>
      {clearing && now && <Clear total={now.total} onClose={() => setClearing(false)} />}
    </>
  )
}
