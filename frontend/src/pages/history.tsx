import { useCallback, useEffect, useState } from 'react'
import { api } from '../lib/api'
import { type Change, changes } from '../lib/diff'
import { list, t } from '../lib/lang'
import { messageOf } from '../lib/problems'
import { dateTime } from '../lib/time'
import type { HistoryEntry } from '../lib/types'
import { MoreRows } from '../site/requests'
import { useApp } from '../state'
import { Button } from '../ui/controls'
import { Confirm } from '../ui/overlay'
import { Empty, Loading } from '../ui/page'

function Changes({ all }: { all: Change[] }) {
  const titles = (kind: Change['kind']) => all.filter((c) => c.kind === kind).map((c) => c.title)
  const [back, gone] = [titles('add'), titles('remove')]
  return (
    <dl className="changes">
      {back.length > 0 && (
        <div>
          <dt data-kind="add">{t('將重新加入')}</dt>
          <dd>{list(back)}</dd>
        </div>
      )}
      {gone.length > 0 && (
        <div>
          <dt data-kind="remove">{t('將刪除')}</dt>
          <dd>{list(gone)}</dd>
        </div>
      )}
      {all.map(
        ({ kind, title, details }) =>
          kind === 'change' && (
            <div key={title}>
              <dt data-kind="change">{t('{title}將變更', title)}</dt>
              <dd>
                {details.map((d) => (
                  <span key={d}>{d}</span>
                ))}
              </dd>
            </div>
          ),
      )}
    </dl>
  )
}

/** 還原之前先列出會變什麼。 */
function Restore({ entry, onClose }: { entry: HistoryEntry; onClose: () => void }) {
  const { state, run } = useApp()
  const [list, setList] = useState<Change[] | null>(null)
  const [error, setError] = useState('')
  const now = state?.config
  useEffect(() => {
    if (!now) return setList([]) // 設定檔壞了，沒有東西可以比
    api.historyEntry(entry.id).then(
      (then) => setList(changes(now, then)),
      (e) => setError(messageOf(e)),
    )
  }, [entry.id, now])
  return (
    <Confirm title={t('還原到{when}？', dateTime(entry.at))} confirm={t('還原')} safe busyKey={`restore:${entry.id}`} onClose={onClose} onConfirm={() => run(`restore:${entry.id}`, () => api.restore(entry.id), { done: t('已還原到{when}', dateTime(entry.at)) })}>
      {error && <p className="error">{error}</p>}
      {!error && list === null && <Loading />}
      {list?.length === 0 && <p>{now ? t('與目前設定相同。') : t('將還原為當時的{n}個網域。', entry.sites)}</p>}
      {list && list.length > 0 && <Changes all={list} />}
    </Confirm>
  )
}

/** 一次多列幾筆。變更紀錄可以一直留著。 */
const PAGE = 200

export function History() {
  const { state } = useApp()
  const [entries, setEntries] = useState<HistoryEntry[] | null>(null)
  const [error, setError] = useState('')
  const [chosen, setChosen] = useState<HistoryEntry | null>(null)
  const [most, setMost] = useState(PAGE)
  const load = useCallback(() => {
    api.history().then(
      (list) => {
        setEntries(list)
        setError('')
      },
      (e) => setError(messageOf(e)),
    )
  }, [])

  // 設定有變（包含用指令改的）就重新讀一次。
  const signature = JSON.stringify(state?.config)
  useEffect(load, [load, signature])

  if (error) return <p className="error">{error}</p>
  if (entries === null) return <Loading />
  if (entries.length === 0) return <Empty>{t('尚無變更紀錄。新增或修改網域後會顯示在這裡。')}</Empty>
  return (
    <>
      <ol className="history">
        {entries.slice(0, most).map((e, i) => (
          <li key={e.id}>
            <time dateTime={e.at}>{dateTime(e.at)}</time>
            <b>{e.label}</b>
            <small>{t('{n}個網域', e.sites)}</small>
            {i === 0 && state?.config ? (
              <span className="chip">{t('目前')}</span>
            ) : (
              <Button className="btn-small" aria-label={t('還原到{when}，{label}', dateTime(e.at), e.label)} onClick={() => setChosen(e)}>
                {t('還原')}
              </Button>
            )}
          </li>
        ))}
      </ol>
      {entries.length > PAGE && <MoreRows shown={Math.min(most, entries.length)} total={entries.length} loading={false} onMore={() => setMost(most + PAGE)} />}
      {chosen && <Restore entry={chosen} onClose={() => setChosen(null)} />}
    </>
  )
}
