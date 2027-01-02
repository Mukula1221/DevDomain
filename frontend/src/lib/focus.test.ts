import { expect, it } from 'vitest'
import { focusStill, toSee } from './focus'

const view = { top: 0, bottom: 860 }

it('看得到就不用捲，看不到時只捲到看得到為止', () => {
  expect(toSee({ top: 774, bottom: 824 }, view)).toBe(0) // 在視窗最下面，但是整個看得到
  expect(toSee({ top: 774, bottom: 900 }, view)).toBe(40)
  expect(toSee({ top: -30, bottom: 100 }, view)).toBe(-30)
  expect(toSee({ top: 300, bottom: 1400 }, view)).toBe(300) // 比視窗還高，先看到上面
})

/** 測試沒有真的瀏覽器，只做用得到的那幾項。 */
function fake(box: { top: number; bottom: number }, inside?: { scrollTop: number }) {
  const began = inside?.scrollTop ?? 0
  const said: string[] = []
  const el = {
    focus: (how?: FocusOptions) => said.push(`focus ${how?.preventScroll}`),
    scrollIntoView: () => said.push('捲整頁'),
    getBoundingClientRect: () => ({ top: box.top - (inside?.scrollTop ?? 0) + began, bottom: box.bottom - (inside?.scrollTop ?? 0) + began }),
    closest: (what: string) => (what === '[data-scrolls]' ? (inside ?? null) : null),
  }
  return { el: el as unknown as HTMLElement, said }
}

it('放游標時不讓瀏覽器自己捲，在自己會捲的那一塊裡只捲那一塊', () => {
  const real = globalThis.window
  globalThis.window = { innerHeight: 860 } as Window & typeof globalThis
  try {
    const near = fake({ top: 774, bottom: 824 })
    focusStill(near.el)
    expect(near.said).toEqual(['focus true'])
    const out = fake({ top: 840, bottom: 900 })
    focusStill(out.el)
    expect(out.said).toEqual(['focus true', '捲整頁'])
    const list = { scrollTop: 100 }
    const row = fake({ top: 840, bottom: 900 }, list)
    focusStill(row.el)
    expect([row.said, list.scrollTop]).toEqual([['focus true'], 140])
    const stiff = { get scrollTop() { return 0 }, set scrollTop(_: number) {} } // 手機寬度時那一塊不會捲，是整頁在捲
    const low = fake({ top: 840, bottom: 900 }, stiff)
    focusStill(low.el)
    expect(low.said).toEqual(['focus true', '捲整頁'])
  } finally {
    globalThis.window = real
  }
})
