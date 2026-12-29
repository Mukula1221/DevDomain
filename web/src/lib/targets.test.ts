import { describe, expect, it } from 'vitest'
import { action, app, rule, site } from './fixtures'
import { activeTargets, isSplit, retarget, ruleName, splits, targetStats, targetStatus, withShare } from './targets'
import type { StatsRow } from './types'

const two = action({ targets: ['localhost:1', 'localhost:2'], shares: { 'localhost:1': { weight: 3, off: false } } })

describe('好幾個目標', () => {
  it('只算填了的，先不用的不送請求', () => {
    expect([isSplit(two), isSplit(action({ targets: ['localhost:1', ' '] })), isSplit(action({ ...two, type: 'files' }))]).toEqual([true, false, false])
    expect(activeTargets(action({ ...two, shares: { 'localhost:2': { weight: 1, off: true } } }))).toEqual(['localhost:1'])
    expect(splits(site('a', { rules: [rule('/x'), rule('/y', { targets: ['a:1', 'b:1'] })] })).map((s) => s.rule)).toEqual([1])
  })

  it('改回平常的樣子就不用留著，改位址時比重跟著走', () => {
    expect(withShare(two, 'localhost:1', { weight: 1 })).toEqual({})
    expect(withShare(two, 'localhost:2', { off: true })).toEqual({ 'localhost:1': { weight: 3, off: false }, 'localhost:2': { weight: 1, off: true } })
    expect(retarget(two, 0, 'localhost:9')).toEqual({ targets: ['localhost:9', 'localhost:2'], shares: { 'localhost:9': { weight: 3, off: false } } })
    expect(retarget(action({ targets: [] }), 0, '5')).toEqual({ targets: ['5'], shares: {} })
  })

  it('先不用、沒有在跑、壞掉先跳過是不同的狀態', () => {
    const state = app([], [], { reach: { 'localhost:1': 'ok', 'localhost:2': 'refused' }, targets: { x: { 'localhost:1': { active: 0, fails: 1, skipped: true } } } })
    const say = (id: string, target: string, over = {}) => targetStatus(state, id, { ...two, ...over }, target).text
    expect([say('x', 'localhost:1'), say('y', 'localhost:1'), say('x', 'localhost:2'), say('x', 'localhost:3')]).toEqual(['壞掉，先跳過', '正常', '沒有在跑', '檢查中'])
    expect(say('x', 'localhost:1', { shares: { 'localhost:1': { weight: 1, off: true } } })).toBe('先不用')
  })
})

it('好幾個網域接到同一個目標時，次數加起來，速度看最常打開的', () => {
  const row = (host: string, target: string, count: number, failed: number, p50: number | null): StatsRow => ({ host, target, count, failed, codes: [count, 0, 0, 0, 0], out: 0, in: 0, p50, p95: null, p99: null })
  const report = { targets: [row('a.localhost', 'localhost:1', 3, 1, 90), row('b.localhost', 'localhost:1', 20, 2, 12), row('a.localhost', 'localhost:2', 5, 0, null)] }
  expect(targetStats(report, 'localhost:1')).toEqual({ count: 23, failed: 3, p50: 12 })
  expect(targetStats(report, 'localhost:2')).toEqual({ count: 5, failed: 0, p50: null })
  expect(targetStats(undefined, 'localhost:2')).toEqual({ count: 0, failed: 0, p50: null })
})

it('規則的稱呼看得出路徑和條件', () => {
  expect(ruleName(rule('/api'))).toBe('/api')
  expect(ruleName(rule('/', { exact: true }))).toBe('/')
  expect(ruleName(rule('', { when: [{ kind: 'cookie', name: 'beta', op: 'exists', value: '' }] }))).toBe('整個網域（cookie beta 有）')
  expect(ruleName(rule('/api', { when: [{ kind: 'method', name: '', op: 'not', value: 'GET' }, { kind: 'header', name: 'X-A', op: 'is', value: '2' }] }))).toBe('/api（方法 不等於 GET、標頭 X-A 等於 2）')
})
