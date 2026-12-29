import { Download } from 'lucide-react'
import { type ReactNode, useState } from 'react'
import { exportUrl, noteFormats, requestFormats } from '../lib/export'
import { allOf } from '../lib/items'
import { t } from '../lib/lang'
import { hostsOf, scopeOf, scopeOptions } from '../lib/scope'
import { useRemembered } from '../preferences'
import { useApp } from '../state'
import { Button, Check, Field, Select, Text } from '../ui/controls'
import { Dialog } from '../ui/overlay'

function ExportDialog({ title, url, onClose, fields, children }: { title: string; url: string; onClose: () => void; fields: ReactNode; children?: ReactNode }) {
  return (
    <Dialog
      title={title}
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>{t('取消')}</Button>
          <a className="btn btn-fill" href={url} download onClick={onClose}>
            <Download />
            {t('匯出')}
          </a>
        </>
      }
    >
      <div className="fields">{fields}</div>
      {children}
    </Dialog>
  )
}

function FormatField({ formats, value, onChange }: { formats: ReturnType<typeof requestFormats>; value: string; onChange: (code: string) => void }) {
  const chosen = formats.find(([code]) => code === value) ?? formats[0]!
  return (
    <Field label={t('格式')} tip={chosen[2]}>
      {(p) => <Select {...p} data-first="" value={chosen[0]} options={formats.map(([code, name]) => [code, name] as const)} onChange={onChange} />}
    </Field>
  )
}

interface StartingWith {
  /** 選了哪個網域，寫法跟網址的 of 一樣。 */
  of: string
  search: string
  problems: boolean
}

function RequestsDialog({ start, onClose }: { start: StartingWith; onClose: () => void }) {
  const app = useApp()
  const [format, setFormat] = useRemembered('export', 'csv')
  const [of, setOf] = useState(start.of)
  const [time, setTime] = useState('')
  const [since, setSince] = useState('')
  const [until, setUntil] = useState('')
  const [status, setStatus] = useState(start.problems ? 'problems' : '')
  const [search, setSearch] = useState(start.search)
  const [hide, setHide] = useState(true)
  const scope = scopeOf(of, app)
  const url = exportUrl({ format, hosts: hostsOf(scope, allOf(app)), time, since, until, status, search, hide })
  const fields = (
    <>
      <FormatField formats={requestFormats()} value={format} onChange={setFormat} />
      <Field label={t('網域')}>{(p) => <Select {...p} value={scope ? of : ''} options={scopeOptions(app, start.of)} onChange={setOf} />}</Field>
      <Field label={t('時間')}>
        {(p) => (
          <Select
            {...p}
            value={time}
            options={[
              ['', t('全部')],
              ['1h', t('最近一小時')],
              ['24h', t('24 小時')],
              ['7d', t('7 天')],
              ['custom', t('自己選')],
            ]}
            onChange={setTime}
          />
        )}
      </Field>
      {time === 'custom' && (
        <>
          <Field label={t('從｜時間')}>{(p) => <Text {...p} type="datetime-local" value={since} onChange={setSince} />}</Field>
          <Field label={t('到｜時間')}>{(p) => <Text {...p} type="datetime-local" value={until} onChange={setUntil} />}</Field>
        </>
      )}
      <Field label={t('狀態碼')}>
        {(p) => (
          <Select
            {...p}
            value={status}
            options={[
              ['', t('全部')],
              ['problems', t('有問題的')],
              ['2xx', '2xx'],
              ['3xx', '3xx'],
              ['4xx', '4xx'],
              ['5xx', '5xx'],
            ]}
            onChange={setStatus}
          />
        )}
      </Field>
      <Field label={t('有這些字的')}>{(p) => <Text {...p} type="search" value={search} onChange={setSearch} />}</Field>
    </>
  )
  return (
    <ExportDialog title={t('匯出連線')} url={url} onClose={onClose} fields={fields}>
      <Check checked={hide} label={t('遮掉密碼、token 和個資')} tip={hide ? undefined : t('檔案裡會有原本的內容，給別人之前先看過。')} onChange={setHide} />
    </ExportDialog>
  )
}

function NotesDialog({ title, path, onClose }: { title: string; path: string; onClose: () => void }) {
  const [format, setFormat] = useRemembered('export-notes', 'csv')
  return <ExportDialog title={title} url={`${path}?${new URLSearchParams({ format })}`} onClose={onClose} fields={<FormatField formats={noteFormats()} value={format} onChange={setFormat} />} />
}

/** 打開對話框的按鈕。 */
function ExportButton({ dialog }: { dialog: (close: () => void) => ReactNode }) {
  const [open, setOpen] = useState(false)
  return (
    <>
      <Button aria-haspopup="dialog" onClick={() => setOpen(true)}>
        <Download />
        {t('匯出')}
      </Button>
      {open && dialog(() => setOpen(false))}
    </>
  )
}

/** 匯出連線。現在的篩選會直接帶進去。 */
export const ExportRequests = (start: StartingWith) => <ExportButton dialog={(close) => <RequestsDialog start={start} onClose={close} />} />

/** 匯出事件或 Caddy 訊息。 */
export const ExportNotes = ({ title, path }: { title: string; path: string }) => <ExportButton dialog={(close) => <NotesDialog title={title} path={path} onClose={close} />} />

/** 匯出畫面上這一段時間的統計，只有 CSV，不用再選。 */
export const ExportStats = ({ range, hosts }: { range: string; hosts: string[] }) => (
  <a className="btn btn-plain" href={`/api/stats/export?${new URLSearchParams([['range', range], ...hosts.map((h) => ['host', h])])}`} download>
    <Download />
    {t('匯出')}
  </a>
)
