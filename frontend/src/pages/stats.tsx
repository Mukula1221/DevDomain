import { type ReactNode, useEffect, useState } from 'react'
import { api } from '../lib/api'
import { sentences, t } from '../lib/lang'
import { poll } from '../lib/poll'
import { messageOf } from '../lib/problems'
import { bytes, duration } from '../lib/requests'
import { cellTitle, codeSeries, percent, rangeOf, ranges, tickOf } from '../lib/stats'
import { dateTime } from '../lib/time'
import type { StatsRange, StatsReport, StatsRow } from '../lib/types'
import { useRemembered } from '../preferences'
import { ClearButton } from '../site/clear'
import { ExportStats } from '../site/export'
import { Columns, Legend } from '../ui/chart'
import { Segmented } from '../ui/controls'
import { Empty, Fold, Loading } from '../ui/page'

const EVERY = 5000

/** 持續更新的統計。換範圍時先留著舊的，stale 是還沒換好。 */
export function useStats(range: StatsRange, hosts: string[]) {
  const key = JSON.stringify([range, hosts])
  const [got, setGot] = useState<{ key: string; report: StatsReport } | null>(null)
  const [error, setError] = useState('')
  const [turn, setTurn] = useState(0)
  useEffect(() => {
    let left = false
    const [range, hosts] = JSON.parse(key) as [StatsRange, string[]]
    const stop = poll(async () => {
      try {
        const report = await api.stats(range, hosts)
        if (left) return null
        setGot({ key, report })
        setError('')
      } catch (e) {
        if (!left) setError(messageOf(e))
      }
      return EVERY
    })
    return () => {
      left = true
      stop()
    }
  }, [key, turn])
  return { report: got?.report, stale: got !== null && got.key !== key, error, reload: () => setTurn((n) => n + 1) }
}

const speed = (ms: number | null) => (ms === null ? '—' : duration(ms))

export function Tile({ name, value, note }: { name: string; value: string; note?: string }) {
  return (
    <div>
      <dt>{name}</dt>
      <dd>{value}</dd>
      {note && <dd>{note}</dd>}
    </div>
  )
}

const speedSeries = () => [
  { key: 'usual', name: t('中位數') },
  { key: 'slow', name: 'P95' },
]

function Charts({ report: { cells }, range }: { report: StatsReport; range: StatsRange }) {
  const names = cells.map((c) => tickOf(range, c.at))
  const codes = codeSeries()
  // 兩張圖看到的一樣多，次數突然變多時才看得出有沒有變慢
  const facts = (i: number) => {
    const { p50, p95, codes: counts } = cells[i]!
    return [
      ...codes.map((s, n) => ({ ...s, value: counts[n]! })).filter((s) => s.value > 0).map((s) => ({ ...s, value: s.value.toLocaleString('en') })),
      ...(p50 === null ? [] : speedSeries().map((s, n) => ({ ...s, value: speed(n === 0 ? p50 : p95) }))),
    ]
  }
  const shared = {
    names,
    tip: (i: number) => (
      <>
        <b>{cellTitle(range, cells[i]!.at)}</b>
        {facts(i).length === 0 && <span>{t('無連線')}</span>}
        <dl>
          {facts(i).map((f) => (
            <div key={f.key} data-part={f.key}>
              <dd>{f.value}</dd>
              <dt>{f.name}</dt>
            </div>
          ))}
        </dl>
      </>
    ),
    say: (i: number) => [cellTitle(range, cells[i]!.at), ...(facts(i).length === 0 ? [t('無連線')] : facts(i).map((f) => `${f.name} ${f.value}`))].join(t('，')),
  }
  return (
    <>
      <section>
        <div className="chart-head">
          <h2>{t('請求數')}</h2>
          <Legend series={codes} />
        </div>
        <Columns {...shared} label={t('各時段的請求數')} series={codes} columns={cells.map((c) => c.codes)} format={(n) => n.toLocaleString('en')} whole />
      </section>
      <section>
        <div className="chart-head">
          <h2>{t('回應時間')}</h2>
          <Legend series={speedSeries()} />
        </div>
        <Columns {...shared} label={t('各時段的回應時間')} series={speedSeries()} columns={cells.map((c) => [c.p50 ?? 0, (c.p95 ?? 0) - (c.p50 ?? 0)])} format={(n) => (n === 0 ? '0' : duration(n))} />
      </section>
      <div className="fields">
        <Fold title={t('以表格檢視')}>
          <div className="scroll">
            <table className="log">
              <thead>
                <tr>
                  <th>{t('時間')}</th>
                  <th className="num">{t('請求數')}</th>
                  {codes.map((s) => (
                    <th className="num" key={s.key}>
                      {s.name}
                    </th>
                  ))}
                  <th className="num">{t('中位數')}</th>
                  <th className="num">P95</th>
                </tr>
              </thead>
              <tbody>
                {cells.filter((c) => c.count > 0).toReversed().map((c) => (
                  <tr key={c.at}>
                    <td>{cellTitle(range, c.at)}</td>
                    <td className="num">{c.count.toLocaleString('en')}</td>
                    {codes.map((s, n) => (
                      <td className="num" key={s.key}>
                        {c.codes[n]!.toLocaleString('en')}
                      </td>
                    ))}
                    <td className="num">{speed(c.p50)}</td>
                    <td className="num">{speed(c.p95)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </Fold>
      </div>
    </>
  )
}

function Ranking({ rows, name, onPick }: { rows: StatsRow[]; name: (row: StatsRow) => ReactNode; onPick?: (row: StatsRow) => void }) {
  return (
    <div className="scroll">
      <table className="log ranking">
        <thead>
          <tr>
            <th>{onPick ? t('網域') : t('路徑')}</th>
            <th className="num">{t('請求數')}</th>
            <th className="num">{t('錯誤｜次數')}</th>
            <th className="num">{t('中位數')}</th>
            <th className="num">P95</th>
            <th className="num sent">{t('送出｜送出多少')}</th>
          </tr>
        </thead>
        <tbody>
          {rows.map((r) => (
            <tr key={`${r.host} ${r.path}`} onClick={onPick && (() => onPick(r))}>
              <td className="url">
                {onPick ? (
                  <button type="button" className="row-open">
                    {name(r)}
                  </button>
                ) : (
                  name(r)
                )}
              </td>
              <td className="num">{r.count.toLocaleString('en')}</td>
              <td className="num" data-tone={r.failed > 0 ? 'bad' : undefined}>
                {r.failed.toLocaleString('en')}
              </td>
              <td className="num">{speed(r.p50)}</td>
              <td className="num">{speed(r.p95)}</td>
              <td className="num sent">{bytes(r.out)}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

const rankings = () => [['most', t('最多請求')], ['slow', t('回應最慢')], ['failed', t('最多錯誤')]] as const

/** 路徑前面有方法的，例如 POST /api/cart，網域要插在中間。 */
function PathName({ row: { host, path = '' }, full }: { row: StatsRow; full: boolean }) {
  const [, method, rest] = /^(?:([A-Z]+) )?(.*)$/.exec(path)!
  return (
    <>
      {method && <small>{method} </small>}
      {full && <b>{host}</b>}
      {rest}
    </>
  )
}

function Paths({ report, hosts }: { report: StatsReport; hosts: boolean }) {
  const [by, setBy] = useState<'most' | 'slow' | 'failed'>('most')
  const rows = report[by]
  return (
    <section>
      <div className="chart-head">
        <h2>{t('路徑')}</h2>
        <Segmented label={t('排序方式')} value={by} options={rankings()} onChange={setBy} />
      </div>
      {rows.length === 0 ? <p className="fine">{by === 'failed' ? t('沒有錯誤。') : t('尚無資料。')}</p> : <Ranking rows={rows} name={(r) => <PathName row={r} full={hosts} />} />}
    </section>
  )
}

export function StatsBody({ report, range, onHost }: { report: StatsReport; range: StatsRange; onHost: (host: string) => void }) {
  const { total, cells, since, hosts } = report
  const late = since !== null && new Date(since) > new Date(cells[0]!.at)
  if (total.count === 0) return <Empty>{since === null ? t('尚無統計資料。') : t('這段時間沒有連線。')}</Empty>
  return (
    <>
      <dl className="tiles">
        <Tile name={t('請求數')} value={total.count.toLocaleString('en')} />
        <Tile name={t('錯誤｜次數')} value={percent(total.failed, total.count)} note={t('{n}次', total.failed)} />
        <Tile name={t('回應時間中位數')} value={speed(total.p50)} note={t('50% 的請求在這個時間內')} />
        <Tile name="P95" value={speed(total.p95)} note={t('95% 的請求在這個時間內')} />
      </dl>
      <Charts report={report} range={range} />
      {hosts.length > 1 && (
        <section>
          <h2>{t('每個網域')}</h2>
          <Ranking rows={hosts} name={(r) => r.host} onPick={(r) => onHost(r.host!)} />
        </section>
      )}
      <Paths report={report} hosts={hosts.length > 1} />
      {late && <p className="fine">{t('統計開始時間：{when}', dateTime(since))}</p>}
    </>
  )
}


/** 每個網域的次數、錯誤和速度。children 是選網域的那一格。 */
export function Stats({ hosts, onHost, children }: { hosts: string[]; onHost: (host: string) => void; children: ReactNode }) {
  const [remembered, remember] = useRemembered('stats-range', '1h')
  const range = rangeOf(remembered)
  const { report, stale, error, reload } = useStats(range, hosts)
  return (
    <>
      <div className="toolbar">
        <Segmented label={t('時間範圍')} value={range} options={ranges()} onChange={remember} />
        {children}
        <span className="grow" />
        <ExportStats range={range} hosts={hosts} />
        <ClearButton work={api.clearStats} done={t('已清除統計')} onDone={reload} ask={{ title: t('清除統計'), text: sentences(t('將清除全部網域的統計，無法復原。'), t('連線記錄會保留。')) }} />
      </div>
      {error && !report && <p className="error">{error}</p>}
      {!report && !error && <Loading />}
      {report && (
        <div className="stats" data-stale={stale || undefined}>
          <StatsBody report={report} range={range} onHost={onHost} />
        </div>
      )}
    </>
  )
}
