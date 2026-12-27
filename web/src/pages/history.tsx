import { useCallback, useEffect, useState } from 'react'
import { api } from '../lib/api'
import { messageOf } from '../lib/problems'
import { dateTime } from '../lib/time'
import type { HistoryEntry } from '../lib/types'
import { useApp } from '../state'
import { Button } from '../ui/controls'

export function HistoryPage() {
  const { state, run, isBusy } = useApp()
  const [entries, setEntries] = useState<HistoryEntry[] | null>(null)
  const [error, setError] = useState('')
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

  return (
    <>
      <div className="page-head">
        <h1>變更紀錄</h1>
      </div>
      {error && <p className="error">{error}</p>}
      {entries === null && !error && <div className="skeleton" role="status" aria-label="讀取中" />}
      {entries?.length === 0 && <p className="empty">還沒有變更。新增或修改網域之後，會在這裡留下紀錄。</p>}
      <ol className="history">
        {entries?.map((e, i) => (
          <li key={e.id}>
            <time dateTime={e.at}>{dateTime(e.at)}</time>
            <span className="what">{e.label}</span>
            <small>{e.sites} 個網域</small>
            {i === 0 && state?.config ? (
              <small className="now">目前</small>
            ) : (
              <Button busy={isBusy(`restore:${e.id}`)} aria-label={`還原到 ${dateTime(e.at)}，${e.label}`} onClick={() => run(`restore:${e.id}`, () => api.restore(e.id), { done: `已還原到 ${dateTime(e.at)}` })}>
                還原
              </Button>
            )}
          </li>
        ))}
      </ol>
    </>
  )
}
