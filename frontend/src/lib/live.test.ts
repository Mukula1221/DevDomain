import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import type { LogPage } from './api'
import { Live } from './live'
import { poll } from './poll'

let page: EventTarget
beforeEach(() => {
  page = Object.assign(new EventTarget(), { hidden: false })
  vi.stubGlobal('document', page)
  vi.stubGlobal('window', globalThis)
})
afterEach(() => vi.unstubAllGlobals())
const settled = () => new Promise((r) => setTimeout(r, 10))

it('不用再做之後，切回這個分頁也不會再做', async () => {
  let times = 0
  const stop = poll(async () => (times++, null))
  await settled()
  page.dispatchEvent(new Event('visibilitychange'))
  await settled()
  expect(times).toBe(1)
  stop()
})

it('還在讀的時候換分頁，同一段不會加兩次', async () => {
  const waiting: ((p: LogPage<{ n: number }>) => void)[] = []
  const live = new Live<{ n: number }>(() => new Promise((r) => waiting.push(r)))
  live.subscribe(() => {})()
  const stop = live.subscribe(() => {})
  for (const done of waiting) done({ entries: [{ n: 1 }], matched: 1, next: '1' })
  await settled()
  expect(live.page()).toEqual({ rows: [{ n: 1, id: 1 }], total: 1 })
  stop()
})

it('每次都給整份的，沒有變就留著原本的，只有停止的原因會換', async () => {
  const pages = [{ entries: [{ n: 2 }, { n: 1 }], next: 'a', older: 5, more: true, stopped: '' }, { entries: null, next: 'a', older: 0, more: false, stopped: '磁碟空間不足' }] as unknown as LogPage<{ n: number }>[]
  let answer = () => {}
  const live = new Live<{ n: number }>(() => new Promise((r) => (answer = () => r(pages.shift()!))), { whole: true })
  const stop = live.subscribe(() => {})
  answer()
  await settled()
  expect(live.page()).toEqual({ rows: [{ n: 2, id: 0 }, { n: 1, id: 1 }], total: 2, older: 5, more: true, stopped: '' })
  page.dispatchEvent(new Event('visibilitychange'))
  answer()
  await settled()
  expect(live.page()).toMatchObject({ total: 2, older: 5, more: true, stopped: '磁碟空間不足' })
  stop()
})

it('只留最新的幾列，但是知道總共有幾筆。清除之後從頭算，讀好之前先留著原本的', async () => {
  const pages: LogPage<{ n: number }>[] = [{ entries: [{ n: 8 }, { n: 9 }], matched: 9, next: 'a' }, { entries: [{ n: 10 }], matched: 1, next: 'b' }, { entries: [], matched: 0, next: 'c' }]
  const asked: string[] = []
  let answer = () => {}
  const live = new Live<{ n: number }>((cursor) => new Promise((r) => (asked.push(cursor), (answer = () => r(pages.shift()!)))), { keep: 2 })
  const stop = live.subscribe(() => {})
  answer()
  await settled()
  expect(live.page()).toEqual({ rows: [{ n: 9, id: 2 }, { n: 8, id: 1 }], total: 9 })
  page.dispatchEvent(new Event('visibilitychange')) // 不用等一秒
  answer()
  await settled()
  expect(live.page()).toEqual({ rows: [{ n: 10, id: 3 }, { n: 9, id: 2 }], total: 10 })
  live.restart()
  expect(live.page()?.total).toBe(10)
  answer()
  await settled()
  expect(live.page()).toEqual({ rows: [], total: 0 })
  expect(asked).toEqual(['', 'a', ''])
  stop()
})
