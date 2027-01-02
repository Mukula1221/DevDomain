import { expect, it } from 'vitest'
import { crate } from './fixtures'
import { addUsages, curve, percent, totalOf } from './usage'

const used = (name: string, cpu: number, memory: number) => ({ engine: 'docker', name, cpu, memory, limit: 16e9 })

it('每次的結果接在後面，已經停掉的不留', () => {
  const first = addUsages({ now: {}, past: {} }, [used('db', 1, 10), used('web', 2, 20)])
  const second = addUsages(first, [used('db', 3, 30)])
  expect(second.past['docker db']!.map((u) => u.cpu)).toEqual([1, 3])
  expect([Object.keys(second.now), second.past['docker web']]).toEqual([['docker db'], undefined])
  let many = first
  for (let i = 0; i < 100; i++) many = addUsages(many, [used('db', i, i)])
  expect(many.past['docker db']).toHaveLength(60)
})

it('加起來只算問得到的，一個都沒有就不寫', () => {
  const { now } = addUsages({ now: {}, past: {} }, [used('db', 1.5, 10), used('web', 2, 20)])
  expect(totalOf([crate('db'), crate('web'), crate('off')], now)).toEqual({ cpu: 3.5, memory: 30 })
  expect(totalOf([crate('off')], now)).toBeUndefined()
  expect([percent(0.02), percent(3.456), percent(112.4)]).toEqual(['0.0%', '3.5%', '112%'])
})

it('線圖最高的上面留一點空間，全部是 0 就貼著底', () => {
  expect(curve([0, 5, 10]).map(([x, y]) => [x, Number(y.toFixed(2))])).toEqual([[0, 1], [50, 0.65], [100, 0.3]])
  expect(curve([0, 0])).toEqual([[0, 1], [100, 1]])
})
