import { ChevronDown, ChevronUp, Copy, SquareTerminal } from 'lucide-react'
import { type CSSProperties, type ReactNode, useEffect, useEffectEvent, useRef, useState } from 'react'
import { useCopy } from '../hooks'
import { api } from '../lib/api'
import { currentOS } from '../lib/browser'
import { type RequestRow, rowOf } from '../lib/captures'
import { t } from '../lib/lang'
import { apart, browserOf, bytes, byText, curlOf, duration, isCut, reasonOf, statusText, toneOf, urlOf } from '../lib/requests'
import { exactTime } from '../lib/time'
import type { Capture, CaptureDetail, LogEntry } from '../lib/types'
import { Button, IconButton } from '../ui/controls'
import { Dialog } from '../ui/overlay'
import { Loading } from '../ui/page'
import { Actions, brokenText, captureFacts, Contents, CopyAs, NotKept, useCapture, type View } from './capture'
import { useContent } from './capture-content'

/** 花費的長條：等伺服器開始回應，再來是傳內容。 */
function Timing({ request: { wait = 0, millis } }: { request: LogEntry }) {
  const first = Math.min(wait, millis)
  return (
    <div className="timing" style={{ '--first': `${(first / millis) * 100}%` } as CSSProperties}>
      <span aria-hidden="true" />
      <small>{t('開始回應{time}', duration(first))}</small>
      <small>{t('傳輸完成{time}', duration(millis - first))}</small>
    </div>
  )
}

/** 沒有接到伺服器的，說是誰回答的。 */
function answeredBy({ by, uuid, running, ...rest }: RequestRow, mock: CaptureDetail['mock'] | undefined): string | false | undefined {
  if (by) return t('{what}，未送到伺服器', mock ? t('假回應{path}', `${mock.method} ${mock.path}`.trim()) : byText(by))
  return uuid && !running && !isCut(rest) && t('由 DevDomain 回應，未送到伺服器')
}

/** 一列一項。沒有記到的不顯示。detail 是有記錄完整內容的。 */
export function Facts({ request, detail, onOrigin = () => {} }: { request: RequestRow; detail?: CaptureDetail; onOrigin?: () => void }) {
  const { status, target, branch, millis, wait, size, received = 0, proto, tls, ip, user, agent = '', referer, type, time, running } = request
  const browser = browserOf(agent)
  const all: [string, ReactNode][] = [
    [
      t('狀態'),
      <>
        <b className="code" data-tone={running && status === 0 ? 'none' : toneOf(status)}>
          {status || ''}
        </b>{' '}
        {running ? t('進行中') : statusText(status)}
      </>,
    ],
    [t('錯誤原因'), detail?.broken ? brokenText(detail) : !running && reasonOf(request)],
    [
      t('目的地'),
      target ? (
        <>
          <code>{target}</code> {branch && <small>{t('git 分支：{branch}', branch)}</small>}
        </>
      ) : (
        answeredBy(request, detail?.mock)
      ),
    ],
    [
      t('回應時間'),
      !isCut(request) && (
        <>
          {duration(millis)}
          {wait ? <Timing request={request} /> : null}
        </>
      ),
    ],
    ...(detail ? captureFacts(detail, onOrigin) : []),
    [t('大小'), status === 101 && size === 0 ? null : received > 0 ? apart(t('回應{size}', bytes(size)), t('請求{size}', bytes(received))) : bytes(size)],
    [t('內容類型'), type],
    [t('通訊協定'), apart(proto?.replace(/([23])\.0$/, '$1'), tls?.replace('tls', 'TLS '))],
    [t('來源 IP'), ip === '127.0.0.1' ? t('這台電腦') : ip],
    [t('帳號'), user],
    [
      t('瀏覽器'),
      browser && (
        <>
          {browser}
          {browser !== agent && <small className="agent">{agent}</small>}
        </>
      ),
    ],
    [t('來源頁'), referer],
    [t('時間'), exactTime(time)],
  ]
  return (
    <dl className="facts">
      {all.map(
        ([name, value]) =>
          value && (
            <div key={name}>
              <dt>{name}</dt>
              <dd>{value}</dd>
            </div>
          ),
      )}
    </dl>
  )
}

/** 在這些地方按上下鍵是捲動內容或換選項，不是換一筆。 */
const usesArrows = 'input, select, textarea, pre'

interface DetailProps {
  request: RequestRow
  /** 換到前一筆或後一筆，沒有就不能按。 */
  newer?: () => void
  older?: () => void
  /** 打開另一筆，例如剛重送的。 */
  onOpen: (capture: Capture) => void
  onClose: () => void
}

/** 一筆連線的詳細。有記錄完整內容的，下面還有標頭和內容。按上下鍵換一筆。 */
export function RequestDetail({ request, newer, older, onOpen, onClose }: DetailProps) {
  const copy = useCopy()
  const here = useRef<HTMLElement>(null)
  const id = request.capture?.uuid ?? ''
  const { detail, failed } = useCapture(id)
  const asked = useContent(id, 'request', detail?.request.kept)
  const replied = useContent(id, 'response', detail?.response.kept)
  const [view, setView] = useState<View>()
  // 還在進行中和重送的不在連線記錄裡，最新的狀況要看記下的那一份
  const now = detail && request.id === 0 ? rowOf(detail) : request
  const url = urlOf(now)
  const onKey = useEffectEvent((e: KeyboardEvent) => {
    const go = e.key === 'ArrowUp' ? newer : e.key === 'ArrowDown' ? older : undefined
    const top = [...document.querySelectorAll('dialog[open]')].at(-1)
    if (!go || e.defaultPrevented || top !== here.current?.closest('dialog') || (e.target as Element).closest(usesArrows)) return
    e.preventDefault()
    go()
  })
  useEffect(() => {
    document.addEventListener('keydown', onKey)
    return () => document.removeEventListener('keydown', onKey)
  }, [])
  // 重送之後換成新的一筆，剛剛按的按鈕不能按了，焦點會掉到視窗外面
  useEffect(() => {
    if (document.activeElement === document.body) here.current?.closest('dialog')?.querySelector<HTMLElement>('[data-first]')?.focus()
  }, [id])
  return (
    <Dialog
      title={`${now.method} ${now.uri.split('?')[0]}`}
      wide
      onClose={onClose}
      footer={
        <>
          <IconButton label={t('上一筆')} disabled={!newer} onClick={newer}>
            <ChevronUp />
          </IconButton>
          <IconButton label={t('下一筆')} disabled={!older} onClick={older}>
            <ChevronDown />
          </IconButton>
          <span className="grow" />
          {detail ? (
            <CopyAs detail={detail} asked={asked} />
          ) : (
            <Button onClick={() => copy(curlOf(now, currentOS()))}>
              <SquareTerminal />
              {t('複製為 curl')}
            </Button>
          )}
          <Button data-first="" onClick={() => copy(url, t('已複製網址'))}>
            <Copy />
            {t('複製網址')}
          </Button>
        </>
      }
    >
      <code className="full-url" ref={here}>
        {url}
      </code>
      <Facts request={now} detail={detail} onOrigin={async () => detail?.origin && onOpen(await api.capture(detail.origin.uuid))} />
      {failed && <p className="form-error">{failed}</p>}
      {detail ? (
        <>
          <Actions key={`actions-${id}`} detail={detail} asked={asked} replied={replied} onOpen={onOpen} />
          <Contents key={id} detail={detail} asked={asked} replied={replied} view={view} onView={setView} />
        </>
      ) : id ? (
        !failed && <Loading />
      ) : (
        <NotKept host={request.host} />
      )}
    </Dialog>
  )
}