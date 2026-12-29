import { isValidElement, type ReactElement, type ReactNode } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it, vi } from 'vitest'
import { againOf, bucketName, exact, failedOf, planText, rateChange, speedChange } from './lib/bench'
import { settings } from './lib/fixtures'
import type { BenchResult } from './lib/types'
import { BenchForm, pair, Result } from './site/bench'

const fake = vi.hoisted(() => {
  vi.stubGlobal('window', Object.assign(new EventTarget(), { matchMedia: () => ({ matches: true }), setTimeout: () => 0, clearTimeout: () => {} }))
  vi.stubGlobal('location', { pathname: '/', search: '' })
  vi.stubGlobal('history', { state: null, replaceState: () => {} })
  return { sent: [] as unknown[] }
})
vi.mock('./state', () => ({ useApp: () => ({ state: { config: { settings } }, isBusy: () => false }) }))
vi.mock('./lib/api', async (load) => {
  const real = await load<typeof import('./lib/api')>()
  return { ...real, api: { ...real.api, startBench: async (plan: unknown) => void fake.sent.push(plan) } }
})

const result = (over: Partial<BenchResult> = {}): BenchResult => ({
  id: 'a', at: '2026-12-30T10:00:00Z', url: 'https://shop.localhost/orders', host: 'shop.localhost', path: '/orders', method: 'GET', clients: 10, seconds: 10, count: 0, rate: 0, body: 0,
  target: 'localhost:5000', ended: '', took: 10, sent: 4000, perSecond: 400, codes: { 200: 3998, 500: 2 }, errors: {}, late: 0, average: 25, fastest: 4.2, slowest: 210, p50: 22, p95: 48, p99: 90,
  buckets: [{ over: 20, to: 30, count: 3900 }, { over: 30, to: 50, count: 100 }], ...over,
})

function open(screen: ReactElement) {
  const parts: ReactElement<any>[] = []
  let text = ''
  const walk = (node: ReactNode): void => {
    if (typeof node === 'string') text += node
    else if (Array.isArray(node)) node.forEach(walk)
    else if (isValidElement(node)) {
      const part = node as ReactElement<any>
      if (typeof part.type === 'function') return walk((part.type as (props: unknown) => ReactNode)(part.props))
      parts.push(part)
      walk(part.props.children)
    }
  }
  const Screen = () => (walk(screen), null)
  renderToStaticMarkup(<Screen />)
  return { parts, text }
}

describe('數字怎麼寫', () => {
  it('很快的多寫一位，差不到一成算差不多', () => {
    expect([exact(0.42), exact(9.96), exact(25.4), exact(1500)].map((s) => s.replace(/[\u2066-\u2069]/g, ''))).toEqual(['0.4 ms', '10.0 ms', '25 ms', '1.5 s'])
    expect([rateChange(400, 520), rateChange(400, 300), rateChange(400, 430), rateChange(0, 5)]).toEqual(['多了 30%', '少了 25%', '差不多', ''])
    expect([speedChange(20, 10), speedChange(20, 30)]).toEqual(['快了 50%', '慢了 50%'])
  })
  it('沒有回應的也算出錯', () => {
    expect(failedOf(result({ codes: { 200: 5, 404: 2, 503: 1 }, errors: { timeout: 3, closed: 4 } }))).toBe(10)
  })
  it('怎麼量和花費的範圍', () => {
    expect(planText(result({ rate: 100 }))).toBe('10 個人、10 秒、每秒 100 次')
    expect(planText(result({ count: 200 }))).toBe('10 個人、200 次')
    expect(bucketName({ over: 60_000, to: 0, count: 1 })).toContain('超過')
  })
})

describe('接著上一次量', () => {
  const hosts = ['shop.localhost', 'api.shop.localhost']
  it('用同樣的量法', () => {
    expect(againOf([result({ host: 'blog.localhost' }), result({ host: 'api.shop.localhost', clients: 3, count: 50, rate: 9 })], hosts)).toEqual({ host: 'api.shop.localhost', path: '/orders', method: 'GET', clients: 3, time: '', count: 50, rate: 9, body: '' })
    expect(againOf([result({ seconds: 0.5 })], hosts).time).toBe('0.5s')
  })
  it('看不到原本內容的不能接著用', () => {
    for (const old of [result({ method: 'POST', body: 20 }), result({ path: '/a?token=<已遮蔽:密鑰>' })]) expect(againOf([old], hosts)).toMatchObject({ host: 'shop.localhost', path: '/', method: 'GET', clients: 10, time: '10s' })
    expect(againOf([], hosts).host).toBe('shop.localhost')
  })
})

it('沒有選就看最新的，跟之前同樣量法的比', () => {
  const runs = [result({ id: 'c', at: '2026-12-30T12:00:00Z' }), result({ id: 'b', at: '2026-12-30T11:00:00Z', clients: 50 }), result({ id: 'a' })]
  const ids = (...args: [string, string | null]) => {
    const { run, before } = pair(runs, ...args)
    return [run?.id, before?.id]
  }
  expect(ids('', null)).toEqual(['c', 'a'])
  expect(ids('b', null)).toEqual(['b', undefined])
  expect(ids('a', null)).toEqual(['a', undefined]) // 後來才量的不會自己拿來比
  expect(ids('a', 'c')).toEqual(['a', 'c'])
  expect(ids('c', '')).toEqual(['c', undefined])
  expect(ids('gone', null)).toEqual(['c', 'a'])
  expect(pair([], '', null)).toEqual({})
})

it('結果寫得出快了多少、有沒有錯、為什麼提早停', () => {
  const { text } = open(<Result run={result({ ended: 'silent', late: 7, errors: { timeout: 3 } })} before={result({ perSecond: 200, average: 50, p95: 78 })} />)
  for (const words of ['伺服器一直沒有回應', '多了 100%', '快了 50%', '原本 78 ms', '200 × 3,998', '等太久沒有回應 × 3', 'localhost:5000', '7 次']) expect(text).toContain(words)
  const none = open(<Result run={result({ codes: {}, errors: { closed: 100 }, p50: null, p95: null, p99: null, buckets: [], sent: 100 })} />)
  expect(none.text).toContain('斷線 × 100')
  expect(none.text).not.toContain('平均')
})

it('按「量速度」送出去的內容', async () => {
  const start = { host: 'shop.localhost', path: '/a', method: 'GET', clients: NaN, time: '5s', count: NaN, rate: 0, body: 'left over' }
  const { parts, text } = open(<BenchForm hosts={['shop.localhost']} start={start} onStarted={() => {}} />)
  expect(text).toContain('最多 50 個')
  expect(parts.some((p) => p.props['aria-label'] === '網域')).toBe(false)
  parts.find((p) => p.type === 'form')!.props.onSubmit({ preventDefault: () => {} })
  await Promise.resolve()
  expect(fake.sent).toEqual([{ ...start, clients: 0, count: 0, body: '' }])
  expect(open(<BenchForm hosts={['a.localhost', 'b.localhost']} start={{ ...start, method: 'POST' }} onStarted={() => {}} />).text).toMatch(/網域.*會真的送出去.*送出的內容/)
})
