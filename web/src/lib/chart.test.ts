import { expect, it } from 'vitest'
import { ceiling, stack, ticksOf } from './chart'

it('座標軸最上面是好讀的數字，剛好蓋過最大的', () => {
  expect([0, 1, 3, 7, 12, 60, 61, 100, 350, 4500].map(ceiling)).toEqual([1, 1, 4, 8, 20, 60, 80, 100, 400, 6000])
  expect(ticksOf(400)).toEqual([0, 200, 400])
  expect(ticksOf(1, true)).toEqual([0, 1]) // 次數沒有半次
  expect(ticksOf(2, true)).toEqual([0, 1, 2])
})

it('長條由下往上疊，只有一筆的也看得到', () => {
  expect(stack([50, 0, 50], 100, 100)).toEqual([{ index: 0, y: 50, height: 50 }, { index: 2, y: 0, height: 50 }])
  const [many, one] = stack([999, 1], 1000, 100)
  expect(many!.height).toBeCloseTo(99.9)
  expect(one!.height).toBe(3)
  expect(stack([0, 0], 1, 100)).toEqual([])
})
