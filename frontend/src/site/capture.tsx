import { BookmarkPlus, ChevronDown, Copy, Pencil, Send, Terminal } from 'lucide-react'
import { type ReactNode, useEffect, useState } from 'react'
import { useCopy } from '../hooks'
import { api, OfflineError } from '../lib/api'
import { homeOf, isWatched, keysOf, plainText, type RequestRow } from '../lib/captures'
import { type Copied, curl, curlCmd, fetchCode, powerShell } from '../lib/copy-as'
import { itemOfHost } from '../lib/items'
import { list, sentences, t } from '../lib/lang'
import { poll } from '../lib/poll'
import { messageOf } from '../lib/problems'
import { byText, duration, urlOf } from '../lib/requests'
import { isZeroTime } from '../lib/time'
import type { Capture, CaptureDetail, Site } from '../lib/types'
import { useApp } from '../state'
import { Button, Segmented } from '../ui/controls'
import { Menu } from '../ui/overlay'
import { ContentView, HeaderTable, MessageList, useMessages } from './capture-content'
import { SaveMock } from './mocks'
import { ReplayDialog } from './replay'

/** 清單上網址旁邊的小標籤：不是伺服器回答的、重送的、沒送完的、WebSocket 有幾則訊息。 */
export function Marks({ row: { by, capture } }: { row: RequestRow }) {
  const marks = [capture?.replay && t('重送'), by && byText(by), ['broken', 'stopped'].includes(capture?.broken ?? '') && t('未完成'), capture !== undefined && capture.messages > 0 && t('{n}則訊息', capture.messages)].filter(Boolean)
  return marks.map((text) => (
    <span key={`${text}`} className="chip">
      {text}
    </span>
  ))
}

/** 全部都有結果了：請求結束、複製的那一份有回應、跟原本的比過了。 */
const isDone = (d: CaptureDetail) => !isZeroTime(d.ended) && d.mirror?.done !== false && d.origin?.same !== null

/** 還有東西在變的會一直問，剛送出的問得勤一點。id 是空白就不問。 */
export function useCapture(id: string): { detail?: CaptureDetail; failed?: string } {
  const [got, setGot] = useState<{ id: string; detail?: CaptureDetail; failed?: string }>({ id })
  useEffect(() => {
    if (!id) return
    let stopped = false
    const stop = poll(async () => {
      try {
        const detail = await api.capture(id)
        if (!stopped) setGot({ id, detail })
        return isDone(detail) ? null : Date.now() - Date.parse(detail.started) < 5000 ? 250 : 1000
      } catch (e) {
        if (!stopped) setGot((old) => ({ ...(old.id === id ? old : { id }), failed: messageOf(e) }))
        return e instanceof OfflineError ? 1000 : null
      }
    })
    return () => {
      stopped = true
      stop()
    }
  }, [id])
  return got.id === id ? got : {}
}

export const brokenText = (d: CaptureDetail): string => ({ '': '', gone: t('瀏覽器中斷連線'), broken: t('伺服器中斷連線'), dropped: t('模擬網路中斷連線'), stopped: t('DevDomain 停止，未記錄到結束') })[d.broken]

function mirrorText({ target, status, millis, error, done }: NonNullable<CaptureDetail['mirror']>): string {
  if (!done) return t('等待{target}回應', target)
  if (error === '') return t('{target}：{status}，{time}', target, status, duration(millis))
  return { 'no-answer': t('{names}沒有回應', target), timeout: t('{target}回應逾時', target), 'too-big': t('內容過大，未送出'), busy: t('處理中的請求過多，未送出'), unsent: t('伺服器提前回應，未送出') }[error]
}

/** 中間做了什麼，有做的才列。onOpen 是打開另一筆。 */
export function captureFacts({ origin, network, mirror, replaced }: CaptureDetail, onOrigin: () => void): [name: string, value: ReactNode][] {
  return [
    [
      t('與原請求比較'),
      origin && (
        <>
          {origin.same === null ? t('比較中') : origin.same ? t('內容相同') : t('內容不同')}
          {t('，')}
          {t('原為{status}，{time}', origin.status || t('中斷'), duration(origin.millis))}{' '}
          <button type="button" className="btn btn-plain btn-small" onClick={onOrigin}>
            {t('檢視原請求')}
          </button>
        </>
      ),
    ],
    [t('模擬網路'), network && (network.failed ? t('延遲{time}後失敗', duration(network.delay)) : t('延遲{time}', duration(network.delay)))],
    [t('複製請求'), mirror && mirrorText(mirror)],
    [t('取代文字'), replaced > 0 && t('取代{n}處', replaced)],
  ]
}

/** 記下來之後，網域的設定還會改哪些回應的標頭。不寫的話，會以為設定沒有作用。 */
export function changedAfter(site: Site | undefined): string | undefined {
  const names = site ? [...site.options.responseHeaders.map((h) => h.name), ...(site.options.cors ? ['Access-Control-Allow-Origin'] : [])] : []
  return names.length > 0 ? t('傳回瀏覽器前，會依網域設定修改{names}。', list(names)) : undefined
}

/** 沒有記下內容的，說怎麼才看得到。 */
export function NotKept({ host }: { host: string }) {
  const { own, auto, state, run, isBusy } = useApp()
  const item = itemOfHost([...own, ...auto], host)
  const of = item ? keysOf([item]) : []
  if (of.length === 0) return null
  const on = of.every((key) => isWatched(state!.watching[key], Date.now()))
  return (
    <p className="fine">
      {t('這筆連線未記錄標頭和內容。')}
      {on ? (
        t('正在記錄，請再操作一次。')
      ) : (
        <>
          {' '}
          <button type="button" className="btn btn-plain btn-small" disabled={isBusy('watch')} onClick={() => void run('watch', () => api.watchCaptures(of, true))}>
            {t('記錄完整內容')}
          </button>
        </>
      )}
    </p>
  )
}

/** 內容還沒讀到是 undefined，已經被清掉是 null。 */
type Content = Uint8Array | null | undefined

/** 複製成指令，貼上就能再送一次，標頭和內容都在裡面。 */
export function CopyAs({ detail, asked }: { detail: CaptureDetail; asked: Content }) {
  const copy = useCopy()
  const text = asked && plainText(asked)
  const request: Copied = { method: detail.method, url: urlOf(detail), headers: detail.requestHeaders ?? [], body: text ?? '' }
  const said = text === null ? t('已複製，不含非文字內容') : detail.request.kept < detail.request.size ? t('已複製，內容過大，僅包含部分') : t('已複製')
  const as = (label: string, make: (r: Copied) => string) => ({ label, icon: <Terminal />, run: () => void copy(make(request), said) })
  return (
    <Menu
      label={t('複製為')}
      className="btn btn-plain"
      up
      disabled={asked === undefined}
      items={[[as(t('curl（{shell}）', 'bash'), curl), as(t('curl（{shell}）', 'cmd'), curlCmd), as('PowerShell 7', powerShell), as('fetch', fetchCode)]]}
    >
      <Copy />
      {t('複製為')}
      <ChevronDown />
    </Menu>
  )
}

interface ActionsProps {
  detail: CaptureDetail
  asked: Content
  replied: Content
  onOpen: (capture: Capture) => void
}

/** 可以拿這一筆做什麼：再送一次、存成假回應。 */
export function Actions({ detail, asked, replied, onOpen }: ActionsProps) {
  const { state, run, isBusy } = useApp()
  const [dialog, setDialog] = useState<'replay' | 'mock'>()
  if (detail.status === 101) return null // WebSocket 不能再送一次
  const running = isZeroTime(detail.ended)
  const watched = Boolean(state!.watching[detail.of])
  const cut = detail.request.kept < detail.request.size
  const home = homeOf(detail.host, state!)
  const open = async (id: string) => onOpen(await api.capture(id))
  return (
    <>
      <div className="row">
        <Button busy={isBusy('replay')} disabled={running || !watched || cut} onClick={() => void run('replay', async () => open(await api.replay(detail.uuid)))}>
          <Send />
          {t('重新送出')}
        </Button>
        <Button disabled={running || !watched || !asked} onClick={() => setDialog('replay')}>
          <Pencil />
          {t('編輯後重送')}
        </Button>
        <Button disabled={running || detail.status < 200 || !home || !replied} onClick={() => setDialog('mock')}>
          <BookmarkPlus />
          {t('存成假回應')}
        </Button>
      </div>
      {(!watched || cut || !home) && (
        <p className="fine">
          {sentences(
            !watched ? t('必須先開啟「記錄完整內容」才能重送。') : cut && t('請求內容未完整記錄，僅能「編輯後重送」。'),
            !home && t('這個網址固定對應分支，無法儲存假回應。'),
          )}
        </p>
      )}
      {dialog === 'replay' && asked && <ReplayDialog detail={detail} content={asked} onSent={open} onClose={() => setDialog(undefined)} />}
      {dialog === 'mock' && replied && home && <SaveMock detail={detail} content={replied} home={home} onClose={() => setDialog(undefined)} />}
    </>
  )
}

export type View = 'messages' | 'response' | 'request' | 'headers'

interface ContentsProps {
  detail: CaptureDetail
  asked: Content
  replied: Content
  /** 選了要看哪一部分。換一筆時留著，才能比較。 */
  view: View | undefined
  onView: (view: View) => void
}

/** 記下的標頭、內容和 WebSocket 的訊息。 */
export function Contents({ detail, asked, replied, view: chosen, onView }: ContentsProps) {
  const { state } = useApp()
  const socket = detail.status === 101
  const views: [View, string][] = [...(socket ? [['messages', t('訊息｜WebSocket 的')] as [View, string]] : []), ['response', t('回應')], ['request', t('請求')], ['headers', t('標頭')]]
  const view = views.find(([name]) => name === chosen)?.[0] ?? views[0]![0]
  const messages = useMessages(detail.uuid, socket && isZeroTime(detail.ended))
  return (
    <>
      <Segmented label={t('檢視項目')} value={view} options={views} onChange={onView} />
      {view === 'messages' && <MessageList messages={messages} />}
      {view === 'response' && <ContentView id={detail.uuid} part="response" label={t('回應的內容')} info={detail.response} content={replied} />}
      {view === 'request' && <ContentView id={detail.uuid} part="request" label={t('請求的內容')} info={detail.request} content={asked} />}
      {view === 'headers' && (
        <>
          <HeaderTable title={t('請求')} lines={detail.requestHeaders} />
          <HeaderTable title={t('回應')} lines={detail.responseHeaders} changed={changedAfter(homeOf(detail.host, state!))} />
          <HeaderTable title={t('結尾標頭')} lines={detail.trailers} />
        </>
      )}
    </>
  )
}