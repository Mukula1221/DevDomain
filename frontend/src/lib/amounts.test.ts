import { expect, it } from 'vitest'
import { amountOf, bytesOf, inUnit, millisOf, type Unit, unitName } from './amounts'

it('看得懂設定裡的大小和時間', () => {
  expect(['5GB', '1.5 gb', '500MB', '1MiB', '0', '', '很大'].map(bytesOf)).toEqual([5e9, 1.5e9, 5e8, 1048576, 0, 0, 0])
  expect(['1h30m', '500ms', '2d', '', '很久'].map(millisOf)).toEqual([5_400_000, 500, 172_800_000, 0, 0])
})

it('拆成數字和單位，不能選的單位換成除得盡的', () => {
  const split = (value: string, units: Unit[]) => Object.values(amountOf(value, units))
  expect(split('30s', ['ms', 's'])).toEqual([30, 's'])
  expect(split('562.5ms', ['ms', 's'])).toEqual([562.5, 'ms'])
  expect(split('1h30m', ['m', 'h'])).toEqual([90, 'm'])
  expect(split('2m', ['ms', 's'])).toEqual([120, 's'])
  expect(split('1500ms', ['s', 'm'])).toEqual([1.5, 's']) // 都除不盡
  expect(split('1MiB', ['KB', 'MB'])).toEqual([1048.576, 'KB'])
  expect(split('2000000', ['KB', 'MB'])).toEqual([2, 'MB']) // 以前沒寫單位的是 byte
  expect(split('MB', ['KB', 'MB'])).toEqual([NaN, 'MB']) // 數字刪掉了
  expect(split('', ['KB'])).toEqual([NaN, ''])
})

it('換成別的單位', () => {
  expect([inUnit('3s', 'ms'), inUnit('1GB', 'MB'), inUnit('90s', 'm')]).toEqual([3000, 1000, 1.5])
  expect([unitName('ms'), unitName('d'), unitName('KB')]).toEqual(['毫秒', '天', 'KB'])
})
