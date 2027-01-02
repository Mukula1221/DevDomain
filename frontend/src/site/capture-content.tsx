import { useEffect, useState } from 'react'
import { api, contentUrl } from '../lib/api'
import { decode, indent, jwtOf, look, type Look, messageBytes, unreadable } from '../lib/captures'
import { t } from '../lib/lang'
import { poll } from '../lib/poll'
import { bytes } from '../lib/requests'
import { clock, dateTime } from '../lib/time'
import type { CapturedContent, CapturedHeader, CapturedMessage } from '../lib/types'
import { Copyable } from '../ui/overlay'
import { Empty, Loading } from '../ui/page'

type Part = 'request' | 'response'

/** 記下的內容。kept 變了代表又多收到一些。還沒讀到是 undefined，已經被清掉是 null。id 是空白就不讀。 */
export function useContent(id: string, part: Part, kept = 0): Uint8Array | null | undefined {
  const [got, setGot] = useState<{ id: string; content: Uint8Array | null }>()
  useEffect(() => {
    if (!id) return
    let stopped = false
    api.captureContent(id, part).then(
      (content) => stopped || setGot({ id, content }),
      () => stopped || setGot({ id, content: null }), // 上面會說這一筆不在了
    )
    return () => {
      stopped = true
    }
  }, [id, part, kept])
  return got?.id === id ? got.content : undefined
}

const SHOWN = 200_000 // 太長的瀏覽器會卡住，全部的用下載看

function Seen({ id, part, label, seen }: { id: string; part: Part; label: string; seen: Look }) {
  switch (seen.kind) {
    case 'image':
      return <img className="capture-image" src={contentUrl(id, part)} alt={label} />
    case 'fields':
      return (
        <div className="scroll">
          <table className="log">
            <thead>
              <tr>
                <th>{t('名稱')}</th>
                <th>{t('內容')}</th>
              </tr>
            </thead>
            <tbody>
              {seen.fields.map((f, i) => (
                <tr key={i}>
                  <td>
                    <b>{f.name}</b>
                  </td>
                  <td className="url">{'value' in f ? f.value : t('檔案{name}，{size}', f.file, bytes(f.size))}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )
    case 'text':
    case 'json':
      return (
        <div className="capture-text">
          <Copyable label={label} text={seen.text.slice(0, SHOWN)} />
        </div>
      )
  }
  return <p>{t('非文字內容，請下載檢視。')}</p>
}

/** 照內容的類型顯示。label 是「請求的內容」這種稱呼。 */
export function ContentView({ id, part, label, info, content }: { id: string; part: Part; label: string; info: CapturedContent; content: Uint8Array | null | undefined }) {
  if (info.size === 0) return <Empty>{t('無內容。')}</Empty>
  if (content === undefined) return <Loading />
  if (content === null) return null
  const packed = unreadable(info.encoding)
  const seen = look(content, info.type)
  const long = !packed && 'text' in seen && seen.text.length > SHOWN
  return (
    <>
      {packed ? <p>{t('無法解開{way}壓縮的內容。', packed)}</p> : <Seen id={id} part={part} label={label} seen={seen} />}
      <p className="fine capture-about">
        <span>{info.type || t('未指定內容類型')}</span>
        <span>{bytes(info.size)}</span>
        {info.kept < info.size && <span>{t('僅記錄前{size}', bytes(info.kept))}</span>}
        {long && <span>{t('內容過長，僅顯示部分')}</span>}
        <a href={contentUrl(id, part, true)} download>
          {t('下載')}
        </a>
      </p>
    </>
  )
}

const hidden = '••••••'

function JWT({ value }: { value: string }) {
  const jwt = jwtOf(value)
  if (!jwt) return null
  const { header, payload, expires } = jwt
  const when = expires && dateTime(expires.toISOString())
  return (
    <div className="jwt">
      <small>{!when ? t('JWT，未指定到期時間') : expires.getTime() < Date.now() ? t('JWT，已於{time}過期', when) : t('JWT，將於{time}到期', when)}</small>
      <pre>{`${JSON.stringify(header)}\n${JSON.stringify(payload, null, 2)}`}</pre>
    </div>
  )
}

/** 一邊的標頭。登入用的先遮起來。changed 是寫在下面的說明。 */
export function HeaderTable({ title, lines, changed }: { title: string; lines: CapturedHeader[] | null; changed?: string }) {
  const [open, setOpen] = useState<ReadonlySet<number>>(new Set())
  if (!lines?.length) return null
  return (
    <section>
      <h3>{title}</h3>
      <div className="scroll">
        <table className="log">
          <tbody>
            {lines.map((h, i) => (
              <tr key={i}>
                <td>
                  <b>{h.name}</b>
                </td>
                <td className="url">
                  {h.secret && !open.has(i) ? (
                    <>
                      {hidden}{' '}
                      <button type="button" className="btn btn-plain btn-small" aria-label={t('顯示{name}', h.name)} onClick={() => setOpen(new Set(open).add(i))}>
                        {t('顯示')}
                      </button>
                    </>
                  ) : (
                    <>
                      {h.value}
                      <JWT value={h.value} />
                    </>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {changed && <p className="fine">{changed}</p>}
    </section>
  )
}

/** WebSocket 的訊息，還沒關掉的會一直接著讀。 */
export function useMessages(id: string, running: boolean): CapturedMessage[] | undefined {
  const [all, setAll] = useState<CapturedMessage[]>()
  useEffect(() => {
    let next = 0
    return poll(async () => {
      const first = next === 0
      try {
        const { messages, from } = await api.captureMessages(id, next)
        next = from + messages.length
        if (first || messages.length > 0) setAll((old) => (first ? messages : [...(old ?? []), ...messages]))
      } catch {
        // 斷線時畫面上方會說明，已經清掉的話上面也會說
      }
      return running ? 1000 : null
    })
  }, [id, running])
  return all
}

const LONG = 300

function Words({ text }: { text: string }) {
  if (text.length <= LONG) return text
  return (
    <details>
      <summary>{text.slice(0, LONG)}…</summary>
      <pre>{indent(text) ?? text}</pre>
    </details>
  )
}

export function MessageList({ messages }: { messages: CapturedMessage[] | undefined }) {
  if (!messages) return <Loading />
  if (messages.length === 0) return <Empty>{t('尚無訊息。')}</Empty>
  return (
    <div className="scroll">
      <table className="log">
        <thead>
          <tr>
            <th>{t('時間')}</th>
            <th>{t('方向')}</th>
            <th>{t('內容')}</th>
            <th className="num">{t('大小')}</th>
          </tr>
        </thead>
        <tbody>
          {messages.map((m, i) => (
            <tr key={i}>
              <td>{clock(m.at)}</td>
              <td>{m.sent ? t('↑ 送出') : t('↓ 收到')}</td>
              <td className="url mono">{m.kind === 'text' ? <Words text={decode(messageBytes(m.data))} /> : m.kind === 'close' ? t('關閉連線') : t('非文字內容')}</td>
              <td className="num">{bytes(m.size)}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}
