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
  for (const done of waiting) done({ entries: [{ n: 1 }], next: '1' })
  await settled()
  expect(live.get()?.length).toBe(1)
  stop()
})
