import { expect, it } from 'vitest'
import type { Item } from './items'
import { addressesOf, canShare, durations, shareKey, sharesOf, usualOf } from './share'
import type { AppState } from './types'

const item = (over: object) => over as unknown as Item

it('網域和專案各用自己的編號', () => {
  expect(shareKey(item({ site: { id: 's1' }, project: { id: 'p1' } }))).toBe('site:s1')
  expect(shareKey(item({ project: { id: 'p1' } }))).toBe('project:p1')
  expect(shareKey(item({ container: { domain: 'web.shop.localhost' } }))).toBe('container:web.shop.localhost')
})

it('找出正在分享的，背景程式是舊版時當作沒有', () => {
  const state = (shares?: { of: string }[]) => ({ host: { state: { shares } } }) as unknown as AppState
  expect(sharesOf(state([{ of: 'site:s1' }, { of: 'project:p1' }]), ['project:p1'])).toEqual([{ of: 'project:p1' }])
  expect(sharesOf(state(), ['project:p1'])).toEqual([])
  expect(sharesOf(null, ['project:p1'])).toEqual([])
})

it('只有萬用網域的不能分享', () => {
  expect(canShare(item({ site: { domains: ['*.shop.test'] } }))).toBe(false)
  expect(canShare(item({ site: { domains: ['*.shop.test', 'shop.test'] } }))).toBe(true)
  expect(canShare(item({ project: {} }))).toBe(true)
})

it('多久關掉的選項包含設定裡填的', () => {
  expect(durations('60m')).toEqual(['15m', '1h', '4h', '24h'])
  expect(usualOf('60m')).toBe('1h')
  expect(durations('2h')).toEqual(['15m', '1h', '2h', '4h', '24h'])
  expect(usualOf('2h')).toBe('2h')
})

it('設定裡指定的位址排最前面，不重複', () => {
  const wifi = { ip: '192.168.1.5', name: 'Wi-Fi' }
  expect(addressesOf([wifi], '')).toEqual([wifi])
  expect(addressesOf([wifi], '192.168.1.5')).toEqual([wifi])
  expect(addressesOf([wifi], '10.0.0.2')).toEqual([{ ip: '10.0.0.2', name: '' }, wifi])
})