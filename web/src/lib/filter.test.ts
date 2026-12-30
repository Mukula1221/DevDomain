import { expect, it } from 'vitest'
import { chipsOf, isFiltered, matches, noFilter, periodOf, queryOf } from './filter'
import type { Capture } from './types'

const now = Date.parse('2026-12-30T10:00:00Z')
const query = (part: object, more: [string, string][] = []) => Object.fromEntries(new URLSearchParams(queryOf({ ...noFilter, ...part }, now, more)))

it('沒設的條件不寫，空的就是全部', () => {
  expect(queryOf(noFilter, now)).toBe('')
  expect(queryOf(noFilter, now, [['host', 'a.localhost'], ['host', '*.b.localhost']])).toBe('host=a.localhost&host=*.b.localhost')
  expect(query({ status: '4xx', method: 'POST', search: ' a&b=c ' })).toEqual({ status: '4xx', method: 'POST', search: 'a&b=c' })
})

it('時間寫成固定的，畫面和匯出的檔案才會一樣', () => {
  expect(query({ time: '1h' })).toEqual({ since: '2026-12-30T09:00:00.000Z' })
  expect(query({ time: 'old:7d' })).toEqual({ until: '2026-12-23T10:00:00.000Z' })
  expect(query({ time: 'custom', since: '2026-12-29T14:00', until: '' })).toEqual({ since: new Date('2026-12-29T14:00').toISOString() })
  expect(periodOf({ ...noFilter, since: '2026-12-29T14:00' }, now)).toEqual({ since: '', until: '' }) // 又改回全部
})

it('不在連線記錄裡的，照跟後端一樣的規則', () => {
  const row = (over: object) => ({ time: '2026-12-30T09:30:00Z', host: 'shop.localhost', method: 'POST', uri: '/Cart?id=3', status: 404, millis: 5, size: 1, agent: 'curl/8', ...over }) as Capture & { running?: true }
  const ok = (part: object, over = {}) => matches(queryOf({ ...noFilter, ...part }, now), row(over))
  expect([ok({}), ok({ status: 'problems' }), ok({ status: '4xx' }), ok({ method: 'post' }), ok({ time: '1h' }), ok({ search: 'POST shop.localhost/cart' }), ok({ search: 'CURL' })]).toEqual(Array(7).fill(true))
  expect([ok({ status: '5xx' }), ok({ method: 'GET' }), ok({ time: 'old:1d' }), ok({ search: 'firefox' }), ok({ status: 'problems' }, { status: 200 })]).toEqual(Array(5).fill(false))
  expect([ok({}, { status: 0, running: true }), ok({ status: 'problems' }, { status: 0, running: true }), ok({ status: 'problems' }, { status: 0 })]).toEqual([true, false, true]) // 還沒回應的不算錯誤
  expect(ok({ status: '2xx' }, { status: 0 })).toBe(false)
})

it('每個條件一個標籤，按了只拿掉那一個。搜尋的字不用再寫一次', () => {
  const filter = { ...noFilter, status: 'problems', method: 'GET', time: '24h', search: 'cart' }
  expect(chipsOf(filter).map((c) => c.text)).toEqual(['只顯示錯誤', 'GET', '最近 24 小時'])
  expect(chipsOf({ ...filter, ...chipsOf(filter)[0]!.off }).map((c) => c.text)).toEqual(['GET', '最近 24 小時'])
  expect([isFiltered(noFilter), isFiltered({ ...noFilter, search: ' ' }), isFiltered({ ...noFilter, search: 'a' })]).toEqual([false, false, true])
})
