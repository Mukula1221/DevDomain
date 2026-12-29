import { Gauge, Square, Trash2 } from 'lucide-react'
import { type FormEvent, useEffect, useState } from 'react'
import { useSubmit } from '../hooks'
import { api } from '../lib/api'
import { againOf, bucketName, endedText, exact, failedOf, grouped, isAlike, isSafe, methods, pathText, perSecond, planText, rateChange, speedChange } from '../lib/bench'
import { allOf } from '../lib/items'
import { list, t } from '../lib/lang'
import { poll } from '../lib/poll'
import { messageOf } from '../lib/problems'
import { hostsOf, type Scope } from '../lib/scope'
import { percent } from '../lib/stats'
import { dateTime } from '../lib/time'
import type { BenchInput, BenchResult, BenchView } from '../lib/types'
import { Tile } from '../pages/stats'
import { useApp } from '../state'
import { Columns } from '../ui/chart'
import { Button, Field, IconButton, NumberInput, Select, Text } from '../ui/controls'
import { Fold, Loading } from '../ui/page'

const BUSY = 500
const IDLE = 5000

/** 正在量的和最近量過的。沒有在量時也會問，才看得到用指令量的。 */
function useBench() {
  const [view, setView] = useState<BenchView | null>(null)
  const [error, setError] = useState('')
  const [turn, setTurn] = useState(0)
  useEffect(() => {
    let left = false
    const stop = poll(async () => {
      let busy = false
      try {
        const next = await api.bench()
        if (left) return null
        busy = next.running !== null
        setView(next)
        setError('')
      } catch (e) {
        if (!left) setError(messageOf(e))
      }
      return busy ? BUSY : IDLE
    })
    return () => {
      left = true
      stop()
    }
  }, [turn])
  return { view, error, reload: () => setTurn((n) => n + 1) }
}

/** 正在量的那一次。可能是別的網域的。 */
function Running({ now, onStop }: { now: NonNullable<BenchView['running']>; onStop: () => void }) {
  const { isBusy } = useApp()
  const { progress, count, seconds } = now
  const done = count > 0 ? progress.sent / count : progress.seconds / seconds
  return (
    <div className="bench-now" role="status">
      <p>
        {t('正在量{url}', pathText({ method: now.method, path: now.url }))}
        <small>{list([planText(now), t('已經送了{count}次', grouped(progress.sent))])}</small>
      </p>
      <progress max={1} value={Math.min(1, done)} aria-label={t('量速度的進度')} />
      <Button busy={isBusy('stop-bench')} onClick={onStop}>
        {!isBusy('stop-bench') && <Square />}
        {t('停止')}
      </Button>
    </div>
  )
}

export function BenchForm({ hosts, start, onStarted }: { hosts: string[]; start: BenchInput; onStarted: () => void }) {
  const { state } = useApp()
  const [draft, setDraft] = useState(start)
  const { form, busy, errors, submit } = useSubmit()
  const set = (part: Partial<BenchInput>) => setDraft((d) => ({ ...d, ...part }))
  const err = (name: string) => errors[`bench.${name}`]
  const safe = isSafe(draft.method)
  const number = (n: number) => (Number.isNaN(n) ? 0 : n) // 清空就是沒有填
  const go = (e: FormEvent) => {
    e.preventDefault()
    void submit(async () => {
      await api.startBench({ ...draft, clients: number(draft.clients), count: number(draft.count), rate: number(draft.rate), body: safe ? '' : draft.body })
      onStarted()
    })
  }
  const { benchClients, benchTime } = state!.config!.settings
  const wrong = errors.other ?? (hosts.length > 1 ? undefined : err('host'))
  return (
    <form ref={form} className="bench-form" onSubmit={go} noValidate>
      <div className="fields">
        {hosts.length > 1 && (
          <Field label={t('網域')} error={err('host')}>
            {(p) => <Select {...p} value={draft.host} options={hosts.map((h) => [h, h] as const)} onChange={(host) => set({ host })} />}
          </Field>
        )}
        <Field label={t('路徑')} tip={safe ? undefined : t('會真的送出去，同樣的事會做很多次。')} error={err('path') ?? err('method')}>
          {(p) => (
            <div className="row row-tight">
              <Select className="method" aria-label={t('方法')} value={draft.method} options={methods.map((m) => [m, m] as const)} onChange={(method) => set({ method })} />
              <Text {...p} className="mono" value={draft.path} placeholder="/api/orders" onChange={(path) => set({ path })} />
            </div>
          )}
        </Field>
        {!safe && (
          <Field label={t('送出的內容')} tip={t('用 JSON 寫。')} error={err('body')}>
            {(p) => <Text {...p} className="mono" value={draft.body} placeholder='{"name":"apple"}' onChange={(body) => set({ body })} />}
          </Field>
        )}
        <Field label={t('同時幾個人')} tip={t('最多{most}個。', benchClients)} error={err('clients')}>
          {(p) => <NumberInput {...p} min={1} max={benchClients} value={draft.clients} onChange={(clients) => set({ clients })} />}
        </Field>
        <Field label={t('量多久')} tip={t('最久{time}。', benchTime)} error={err('time')}>
          {(p) => <Text {...p} className="input-short" value={draft.time} placeholder={draft.count > 0 ? benchTime : '10s'} onChange={(time) => set({ time })} />}
        </Field>
      </div>
      <div className="more">
        <Fold title={t('進階')} changed={[draft.count, draft.rate].filter((n) => n > 0).length} broken={!!(err('count') || err('rate'))}>
          <Field label={t('送幾次就停')} error={err('count')}>
            {(p) => <NumberInput {...p} min={0} value={draft.count || NaN} placeholder={t('不限')} onChange={(count) => set({ count })} />}
          </Field>
          <Field label={t('固定每秒送幾次')} tip={t('不填就是收到回應才送下一次。填了的話，伺服器卡住的時間也算得出來。')} error={err('rate')}>
            {(p) => <NumberInput {...p} min={0} value={draft.rate || NaN} placeholder={t('不限')} onChange={(rate) => set({ rate })} />}
          </Field>
        </Fold>
      </div>
      <div className="row">
        <Button type="submit" tone="fill" busy={busy}>
          {!busy && <Gauge />}
          {t('量速度')}
        </Button>
        {wrong ? (
          <p className="form-error" role="alert" tabIndex={-1}>
            {wrong}
          </p>
        ) : (
          <p className="fine">{t('量的時候電腦會變慢。適合拿來比較改之前和改之後。')}</p>
        )}
      </div>
    </form>
  )
}

/** 一次的結果。before 是拿來比的那一次。慢的時候是用區間估的，同樣的程式也會差兩三成，所以不寫快了多少。 */
export function Result({ run, before }: { run: BenchResult; before?: BenchResult }) {
  const failed = failedOf(run)
  const was = (value: string, change: string) => (change ? t('{change}，原本{value}', change, value) : undefined)
  const most = run.buckets.map((b) => b.count)
  const answers: [string, number][] = [...Object.entries(run.codes), [t('等太久沒有回應'), run.errors.timeout ?? 0], [t('斷線'), run.errors.closed ?? 0]]
  const facts: [string, string][] = [
    [t('怎麼量'), planText(run)],
    [t('接到'), run.target],
    [t('回應'), list(answers.filter(([, n]) => n > 0).map(([name, n]) => `${name} × ${grouped(n)}`))],
    [t('來不及送'), run.late > 0 ? t('{n}次', run.late) : ''],
    ...(run.p99 === null ? [] : [[t('最快和最慢'), t('{from}到{to}，99% 在{time}以內', exact(run.fastest), exact(run.slowest), exact(run.p99))] as [string, string]]),
  ]
  return (
    <>
      {run.ended && <p className="warn">{endedText(run.ended)}</p>}
      <dl className="tiles">
        <Tile name={t('每秒幾次')} value={perSecond(run.perSecond)} note={before ? was(perSecond(before.perSecond), rateChange(before.perSecond, run.perSecond)) : t('一共{count}次', grouped(run.sent))} />
        {run.p50 !== null && <Tile name={t('平均')} value={exact(run.average)} note={before && before.p50 !== null ? was(exact(before.average), speedChange(before.average, run.average)) : t('一半在{time}以內', exact(run.p50))} />}
        {run.p95 !== null && <Tile name={t('慢的時候')} value={exact(run.p95)} note={before && before.p95 !== null ? t('原本{value}', exact(before.p95)) : t('每 20 次有 1 次比這個慢')} />}
        <Tile name={t('出錯')} value={percent(failed, run.sent)} note={before ? t('原本{value}', percent(failedOf(before), before.sent)) : t('{n}次', failed)} />
      </dl>
      <dl className="facts">
        {facts
          .filter(([, value]) => value)
          .map(([name, value]) => (
            <div key={name}>
              <dt>{name}</dt>
              <dd>{value}</dd>
            </div>
          ))}
      </dl>
      {run.buckets.length > 0 && (
        <section>
          <div className="chart-head">
            <h2>{t('花多久')}</h2>
          </div>
          <Columns
            label={t('每一段花費有幾次')}
            series={[{ key: 'usual', name: t('次數') }]}
            columns={most.map((n) => [n])}
            names={run.buckets.map(bucketName)}
            format={grouped}
            whole
            tip={(i) => (
              <>
                <b>{bucketName(run.buckets[i]!)}</b>
                <span>{t('{n}次', most[i]!)}</span>
              </>
            )}
            say={(i) => `${bucketName(run.buckets[i]!)}${t('，')}${t('{n}次', most[i]!)}`}
          />
        </section>
      )}
    </>
  )
}

function Runs({ runs, shown, several, onPick, onRemoved }: { runs: BenchResult[]; shown: string; several: boolean; onPick: (id: string) => void; onRemoved: () => void }) {
  const { run, isBusy } = useApp()
  const remove = async (id: string) => {
    if (await run(`bench-${id}`, () => api.removeBench(id), { done: t('已刪除') })) onRemoved()
  }
  return (
    <section>
      <h2>{t('最近量過的')}</h2>
      <div className="scroll">
        <table className="log">
          <thead>
            <tr>
              <th>{t('時間')}</th>
              <th>{t('路徑')}</th>
              <th>{t('怎麼量')}</th>
              <th className="num">{t('每秒幾次')}</th>
              <th className="num">{t('平均')}</th>
              <th className="num">{t('慢的時候')}</th>
              <th className="num">{t('出錯')}</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {runs.map((r) => (
              <tr key={r.id} data-now={r.id === shown || undefined} onClick={() => onPick(r.id)}>
                <td>
                  <button type="button" className="row-open" aria-pressed={r.id === shown}>
                    {dateTime(r.at)}
                  </button>
                </td>
                <td className="url">
                  {r.method !== 'GET' && <small>{r.method} </small>}
                  {several && <b>{r.host}</b>}
                  {r.path}
                </td>
                <td>{planText(r)}</td>
                <td className="num">{perSecond(r.perSecond)}</td>
                <td className="num">{r.p50 === null ? '—' : exact(r.average)}</td>
                <td className="num">{r.p95 === null ? '—' : exact(r.p95)}</td>
                <td className="num" data-tone={failedOf(r) > 0 ? 'bad' : undefined}>
                  {grouped(failedOf(r))}
                </td>
                <td>
                  <IconButton label={t('刪除{name}', dateTime(r.at))} disabled={isBusy(`bench-${r.id}`)} onClick={(e) => (e.stopPropagation(), void remove(r.id))}>
                    <Trash2 />
                  </IconButton>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </section>
  )
}

/** 看的是哪一次、跟哪一次比。沒有選過就看最新的，跟上一次同樣量法的比。 */
export function pair(runs: BenchResult[], picked: string, against: string | null): { run?: BenchResult; before?: BenchResult } {
  const run = runs.find((r) => r.id === picked) ?? runs[0]
  if (!run) return {}
  const others = runs.filter((r) => r.id !== run.id)
  return { run, before: against === null ? others.find((r) => r.at < run.at && isAlike(r, run)) : others.find((r) => r.id === against) }
}

/** 「量速度」分頁。只能量自己的網域，一次只能量一個。 */
export function Bench({ scope }: { scope: Scope }) {
  const app = useApp()
  const { view, error, reload } = useBench()
  const [picked, setPicked] = useState('')
  const [against, setAgainst] = useState<string | null>(null)
  const hosts = hostsOf(scope, allOf(app)).map((h) => h.replace(/^\*\./, 'www.'))
  if (!view) return error ? <p className="error">{error}</p> : <Loading />
  const runs = view.runs.filter((r) => hosts.includes(r.host))
  const { run, before } = pair(runs, picked, against)
  const pick = (id: string) => (setPicked(id), setAgainst(null))
  const stop = async () => {
    if (await app.run('stop-bench', api.stopBench)) reload()
  }
  return (
    <div className="stats">
      {view.running && <Running now={view.running} onStop={() => void stop()} />}
      {/* 一直留著，量完之後填過的還在 */}
      <div hidden={view.running !== null}>
        <BenchForm hosts={hosts} start={againOf(view.runs, hosts)} onStarted={() => (pick(''), reload())} />
      </div>
      {(error || view.error) && <p className="error">{error || view.error}</p>}
      {run && (
        <>
          <div className="toolbar">
            <h2>{t('{when}量的{path}', dateTime(run.at), pathText(run))}</h2>
            <span className="grow" />
            {runs.length > 1 && (
              <Select
                aria-label={t('跟哪一次比')}
                value={before?.id ?? ''}
                options={[['', t('不比')], ...runs.filter((r) => r.id !== run.id).map((r) => [r.id, t('跟{when}比', pathText(r) === pathText(run) ? dateTime(r.at) : `${dateTime(r.at)} ${pathText(r)}`)] as const)]}
                onChange={setAgainst}
              />
            )}
          </div>
          <Result run={run} before={before} />
          <Runs runs={runs} shown={run.id} several={hosts.length > 1} onPick={pick} onRemoved={reload} />
        </>
      )}
    </div>
  )
}
