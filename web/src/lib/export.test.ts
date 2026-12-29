import { expect, it } from 'vitest'
import { exportUrl, noteFormats, requestFormats } from './export'

const plain = { format: 'csv', hosts: [], time: '', since: '', until: '', status: '', search: '', hide: true } as const

it('沒選的條件不寫，全部都要', () => {
  expect(exportUrl(plain)).toBe('/api/logs/export?format=csv')
})

it('網域可以好幾個，特殊的字要編碼，不遮才寫 raw', () => {
  const url = new URL(exportUrl({ ...plain, format: 'har', hosts: ['shop.localhost', '*.shop.localhost'], time: '1h', status: '4xx', search: ' a&b=c ', hide: false }), 'http://x')
  expect(url.searchParams.getAll('host')).toEqual(['shop.localhost', '*.shop.localhost'])
  expect(Object.fromEntries([...url.searchParams].filter(([name]) => name !== 'host'))).toEqual({ format: 'har', since: '1h', status: '4xx', search: 'a&b=c', raw: '1' })
})

it('自己選的時間換成 UTC，清空或看不懂的那一邊不限制', () => {
  const url = new URL(exportUrl({ ...plain, time: 'custom', since: '2026-12-29T14:00', until: '' }), 'http://x')
  expect(url.searchParams.get('since')).toBe(new Date('2026-12-29T14:00').toISOString())
  expect(url.searchParams.has('until')).toBe(false)
  expect(exportUrl({ ...plain, time: '', since: '2026-12-29T14:00' })).toBe('/api/logs/export?format=csv') // 又改回全部
})

it('每種格式都說給誰用，代碼跟後端一樣', () => {
  expect(requestFormats().map(([code]) => code)).toEqual(['csv', 'combined', 'common', 'vcombined', 'w3c', 'jsonl', 'har', 'ecs', 'otlp'])
  expect(noteFormats().map(([code]) => code)).toEqual(['csv', 'jsonl', 'syslog'])
  expect([...requestFormats(), ...noteFormats()].every(([, name, about]) => name && about)).toBe(true)
})
