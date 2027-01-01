import { Trash2 } from 'lucide-react'
import { useState } from 'react'
import { useCount } from '../hooks'
import { api } from '../lib/api'
import { type LogFilter, queryOf } from '../lib/filter'
import { allOf } from '../lib/items'
import { t } from '../lib/lang'
import { hostsOf, scopeOf, scopeOptions } from '../lib/scope'
import { useApp } from '../state'
import { Button, Field, Select, Text } from '../ui/controls'
import { Dialog } from '../ui/overlay'
import { keysOf } from '../lib/captures'
import { FilterFields } from './log-filter'

interface Props {
  /** 現在看的是哪個網域，寫法跟網址的 of 一樣。 */
  of: string
  filter: LogFilter
  onDone: () => void
}

function ClearDialog({ of: from, filter: start, onDone, onClose }: Props & { onClose: () => void }) {
  const app = useApp()
  const { run, isBusy } = app
  const [of, setOf] = useState(from)
  const [filter, setFilter] = useState(start)
  const [what, setWhat] = useState('all')
  const [now] = useState(Date.now) // 「7 天以前」從打開的時候算，筆數和真的刪掉的才會一樣
  const set = (part: Partial<LogFilter>) => setFilter((old) => ({ ...old, ...part }))
  const scope = scopeOf(of, app)
  const items = scope ? ('items' in scope ? scope.items : []) : allOf(app)
  const query = queryOf(filter, now, hostsOf(scope, allOf(app)).map((host) => ['host', host]))
  const count = useCount(what === 'all' ? `/api/logs/export?${query}` : '')
  const keys = keysOf(items)
  const kept = useCount(keys.length > 0 ? `/api/captures/usage?${new URLSearchParams(keys.map((key) => ['of', key]))}` : '')
  const n = what === 'all' ? count : kept
  const clear = async () => {
    const ok = await run('clear', () => (what === 'all' ? api.clearLogs(query) : api.clearCaptures(keys)), { done: t('已清除') })
    if (!ok) return
    onDone()
    onClose()
  }
  return (
    <Dialog
      title={t('清除連線記錄')}
      onClose={onClose}
      footer={
        <>
          <Button data-first="" onClick={onClose}>
            {t('取消')}
          </Button>
          <Button tone="danger" disabled={!n} busy={isBusy('clear')} onClick={() => void clear()}>
            {n ? t('刪除{n}筆', n) : t('刪除')}
          </Button>
        </>
      }
    >
      <div className="fields" data-compact="">
        <Field label={t('網域')}>{(p) => <Select {...p} value={scope ? of : ''} options={scopeOptions(app, from)} onChange={setOf} />}</Field>
        {!!kept && (
          <Field label={t('項目')}>
            {(p) => (
              <Select
                {...p}
                value={what}
                options={[
                  ['all', t('連線記錄和內容')],
                  ['content', t('只清除記錄的內容')],
                ]}
                onChange={setWhat}
              />
            )}
          </Field>
        )}
        {what === 'all' && (
          <>
            <FilterFields value={filter} onChange={set} older />
            {start.search && <Field label={t('包含文字')}>{(p) => <Text {...p} type="search" value={filter.search} onChange={(search) => set({ search })} />}</Field>}
          </>
        )}
      </div>
      <p role="status">{n === 0 ? t('沒有符合條件的記錄。') : what === 'all' ? t('刪除後無法復原，統計資料不受影響。') : t('刪除後無法復原，連線記錄會保留。')}</p>
    </Dialog>
  )
}

/** 清除連線記錄，可以選範圍。一開始是目前看到的這些。 */
export function ClearLogs(props: Props) {
  const [open, setOpen] = useState(false)
  return (
    <>
      <Button aria-haspopup="dialog" onClick={() => setOpen(true)}>
        <Trash2 />
        {t('清除')}
      </Button>
      {open && <ClearDialog {...props} onClose={() => setOpen(false)} />}
    </>
  )
}
