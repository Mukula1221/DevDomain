import { describe, expect, it } from 'vitest'
import { cellTitle, percent, tickOf } from './stats'

describe('統計的時間', () => {
  it('每一格寫得出是哪一段時間', () => {
    expect(cellTitle('1h', '2026-12-29T14:05:00')).toBe('14:05')
    expect(cellTitle('24h', '2026-12-29T14:45:00')).toBe('14:45–15:00')
    expect(cellTitle('7d', '2026-12-29T21:00:00')).toBe('12/29 21:00–00:00')
    expect(cellTitle('30d', '2026-12-29T00:00:00')).toBe('12/29')
  })

  it('橫軸只寫整點這種好讀的', () => {
    expect(['14:00', '14:05', '14:10'].map((time) => tickOf('1h', `2026-12-29T${time}:00`))).toEqual(['14:00', undefined, '14:10'])
    expect(['14:00', '15:00', '15:15'].map((time) => tickOf('24h', `2026-12-29T${time}:00`))).toEqual([undefined, '15:00', undefined])
    expect(['00:00', '03:00'].map((time) => tickOf('7d', `2026-12-29T${time}:00`))).toEqual(['12/29', undefined])
    expect(tickOf('30d', '2026-12-29T00:00:00')).toBe('12/29')
  })
})

it('出錯的比例，有錯就不能寫 0%', () => {
  expect([percent(0, 0), percent(0, 10), percent(1, 3), percent(1, 9999), percent(9999, 10000), percent(5, 5)]).toEqual(['0%', '0%', '33%', '0.1%', '99.9%', '100%'])
  expect(percent(32, 1000)).toBe('3.2%')
})
