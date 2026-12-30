import { Download } from 'lucide-react'
import { type ReactNode, useState } from 'react'
import { useCount } from '../hooks'
import { type Format, noteFormats, requestFormats, tableFormats } from '../lib/export'
import { t } from '../lib/lang'
import { useRemembered } from '../preferences'
import { useApp } from '../state'
import { Button, CheckField, Field, Select } from '../ui/controls'
import { Dialog } from '../ui/overlay'

interface ExportProps {
  title: string
  /** 等待時顯示的文字。 */
  saying: string
  path: string
  /** 選過的格式記在哪一個名稱底下。 */
  remember: string
  formats: Format[]
  /** 目前的篩選，寫法跟網址上的一樣。 */
  query: string
  /** 沒有篩選的話是什麼。沒有設篩選時不用給，也就不用選。 */
  all?: string
  /** 要不要寫會匯出幾筆。 */
  counted?: boolean
  /** 可以選要不要遮蔽。 */
  masks?: boolean
}

export function ExportDialog({ title, saying, path, remember, formats, query, all, counted, masks, onClose }: ExportProps & { onClose: () => void }) {
  const { download } = useApp()
  const [remembered, setFormat] = useRemembered(remember, 'xlsx')
  const [whole, setWhole] = useState(false)
  const [hide, setHide] = useState(true)
  const [format, , about] = formats.find(([code]) => code === remembered) ?? formats[0]!
  const url = `${path}?${[`format=${format}`, whole ? all : query, !hide && 'raw=1'].filter(Boolean).join('&')}`
  const count = useCount(counted ? url : '')
  const save = () => {
    onClose()
    void download(url, saying)
  }
  return (
    <Dialog
      title={title}
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>{t('取消')}</Button>
          <Button tone="fill" disabled={count === 0} onClick={save}>
            <Download />
            {count === undefined ? t('匯出') : t('匯出{n}筆', count)}
          </Button>
        </>
      }
    >
      <div className="fields" data-compact="">
        <Field label={t('格式')} tip={about}>
          {(p) => <Select {...p} data-first="" value={format} options={formats.map(([code, name]) => [code, name] as const)} onChange={setFormat} />}
        </Field>
        {all !== undefined && (
          <Field label={t('範圍')}>
            {(p) => (
              <Select
                {...p}
                value={whole ? 'all' : ''}
                options={[
                  ['', t('目前的篩選結果')],
                  ['all', t('全部')],
                ]}
                onChange={(v) => setWhole(v === 'all')}
              />
            )}
          </Field>
        )}
        {masks && <CheckField checked={hide} label={t('遮蔽機敏資料')} tip={hide ? t('密碼、token 和個資。') : t('檔案會包含未遮蔽的密碼、token 和個資。')} onChange={setHide} />}
      </div>
    </Dialog>
  )
}

function ExportButton(props: ExportProps) {
  const [open, setOpen] = useState(false)
  return (
    <>
      <Button aria-haspopup="dialog" onClick={() => setOpen(true)}>
        <Download />
        {t('匯出')}
      </Button>
      {open && <ExportDialog {...props} onClose={() => setOpen(false)} />}
    </>
  )
}

type Chosen = Pick<ExportProps, 'query' | 'all'>

/** 匯出連線記錄，跟畫面上看到的一樣。 */
export const ExportRequests = (chosen: Chosen): ReactNode => <ExportButton {...chosen} title={t('匯出連線記錄')} saying={t('正在匯出連線記錄')} path="/api/logs/export" remember="export" formats={requestFormats()} counted masks />

/** 匯出事件或 Caddy 訊息。 */
export const ExportNotes = (props: Chosen & Pick<ExportProps, 'title' | 'saying' | 'path'>): ReactNode => <ExportButton {...props} remember="export-notes" formats={noteFormats()} counted />

/** 匯出畫面上這一段時間的統計。 */
export const ExportStats = ({ range, hosts }: { range: string; hosts: string[] }): ReactNode => (
  <ExportButton title={t('匯出統計')} saying={t('正在匯出統計')} path="/api/stats/export" remember="export-stats" formats={tableFormats()} query={new URLSearchParams([['range', range], ...hosts.map((h) => ['host', h])]).toString()} />
)
