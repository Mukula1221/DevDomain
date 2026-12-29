import { ChevronDown, ChevronUp, Copy, SquareTerminal } from 'lucide-react'
import { type CSSProperties, type ReactNode, useEffect, useEffectEvent } from 'react'
import { useCopy } from '../hooks'
import { currentOS } from '../lib/browser'
import { t } from '../lib/lang'
import { apart, browserOf, bytes, curlOf, duration, isCut, reasonOf, statusText, toneOf, urlOf } from '../lib/requests'
import { exactTime } from '../lib/time'
import type { LogEntry } from '../lib/types'
import { Button, IconButton } from '../ui/controls'
import { Dialog } from '../ui/overlay'

/** 花費的長條：等伺服器開始回應，再來是傳內容。 */
function Timing({ request: { wait = 0, millis } }: { request: LogEntry }) {
  const first = Math.min(wait, millis)
  return (
    <div className="timing" style={{ '--first': `${(first / millis) * 100}%` } as CSSProperties}>
      <span aria-hidden="true" />
      <small>{t('開始回應{time}', duration(first))}</small>
      <small>{t('傳完{time}', duration(millis - first))}</small>
    </div>
  )
}

/** 一列一項。沒有記到的不顯示。 */
function facts(request: LogEntry): [name: string, value: ReactNode][] {
  const { status, target, branch, millis, wait, size, received = 0, proto, tls, ip, user, agent = '', referer, type, time, uuid } = request
  const browser = browserOf(agent)
  const all: [string, ReactNode][] = [
    [
      t('狀態'),
      <>
        <b className="code" data-tone={toneOf(status)}>
          {status || ''}
        </b>{' '}
        {statusText(status)}
      </>,
    ],
    [t('錯誤原因'), reasonOf(request)],
    [
      t('接到哪裡'),
      target ? (
        <>
          <code>{target}</code> {branch && <small>{t('git 分支：{branch}', branch)}</small>}
        </>
      ) : (
        uuid && !isCut(request) && t('DevDomain 直接回答，沒有接到伺服器')
      ),
    ],
    [
      t('花費'),
      !isCut(request) && (
        <>
          {duration(millis)}
          {wait ? <Timing request={request} /> : null}
        </>
      ),
    ],
    [t('大小'), received > 0 ? apart(t('回應{size}', bytes(size)), t('請求{size}', bytes(received))) : bytes(size)],
    [t('內容類型'), type],
    [t('通訊協定'), apart(proto?.replace(/([23])\.0$/, '$1'), tls?.replace('tls', 'TLS '))],
    [t('從哪裡連來'), ip === '127.0.0.1' ? t('這台電腦') : ip],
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
  return all.filter(([, value]) => value)
}

interface DetailProps {
  request: LogEntry
  /** 換到前一筆或後一筆，沒有就不能按。 */
  newer?: () => void
  older?: () => void
  onClose: () => void
}

/** 一筆連線的詳細。按上下鍵換一筆。 */
export function RequestDetail({ request, newer, older, onClose }: DetailProps) {
  const copy = useCopy()
  const { method, uri } = request
  const url = urlOf(request)
  const onKey = useEffectEvent((e: KeyboardEvent) => {
    const go = e.key === 'ArrowUp' ? newer : e.key === 'ArrowDown' ? older : undefined
    if (!go) return
    e.preventDefault()
    go()
  })
  useEffect(() => {
    document.addEventListener('keydown', onKey)
    return () => document.removeEventListener('keydown', onKey)
  }, [])
  return (
    <Dialog
      title={`${method} ${uri.split('?')[0]}`}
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
          <Button onClick={() => copy(curlOf(request, currentOS()))}>
            <SquareTerminal />
            {t('複製成 curl')}
          </Button>
          <Button data-first="" onClick={() => copy(url, t('已複製網址'))}>
            <Copy />
            {t('複製網址')}
          </Button>
        </>
      }
    >
      <code className="full-url">{url}</code>
      <dl className="facts">
        {facts(request).map(([name, value]) => (
          <div key={name}>
            <dt>{name}</dt>
            <dd>{value}</dd>
          </div>
        ))}
      </dl>
    </Dialog>
  )
}
