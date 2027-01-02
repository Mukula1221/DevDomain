import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

/** 假的瀏覽器：記得走過哪幾頁。跟真的一樣，go 會先換網址，晚一點才通知。 */
function fakeBrowser(start: string) {
  const pages: { url: string; state: unknown }[] = [{ url: start, state: null }]
  let i = 0
  let tops = 0 // 捲回最上面幾次
  const window = Object.assign(new EventTarget(), { scrollTo: () => tops++ })
  const url = () => new URL(pages[i]!.url, 'http://localhost')
  const history = {
    get state() {
      return pages[i]!.state
    },
    pushState: (state: unknown, _: string, to: string) => {
      pages.splice(++i, Infinity, { url: to, state })
    },
    replaceState: (state: unknown, _: string, to?: string) => {
      pages[i] = { url: to ?? pages[i]!.url, state }
    },
    go: (n: number) =>
      setTimeout(() => {
        i += n
        window.dispatchEvent(new Event('popstate'))
      }),
  }
  const location = {
    get pathname() {
      return url().pathname
    },
    get search() {
      return url().search
    },
  }
  vi.stubGlobal('window', window)
  vi.stubGlobal('history', history)
  vi.stubGlobal('location', location)
  return { back: () => history.go(-1), address: () => pages[i]!.url, tops: () => tops }
}

const settled = () => new Promise((r) => setTimeout(r, 20))

describe('有還沒存的修改時，離開之前先問', () => {
  let browser: ReturnType<typeof fakeBrowser>
  let route: typeof import('./route')
  let leave: (() => void) | null

  beforeEach(async () => {
    vi.resetModules()
    browser = fakeBrowser('/')
    route = await import('./route')
    leave = null
    route.onAsk((go) => (leave = go))
    route.navigate('/settings')
  })
  afterEach(() => vi.unstubAllGlobals())

  it('換頁會捲到最上面，只是換成新的網址就不會', () => {
    const before = browser.tops()
    route.navigate('/project/x/settings')
    expect(browser.tops()).toBe(before + 1)
    route.navigate('/site/a/settings', { replace: true, same: true }) // 畫面可能已經捲到要填的那一格
    expect([route.current().path, browser.tops()]).toEqual(['/site/a/settings', before + 1])
  })

  it('沒有修改就直接走', async () => {
    route.navigate('/help')
    expect([route.current().path, browser.address()]).toEqual(['/help', '/help'])
    browser.back()
    await settled()
    expect([route.current().path, leave]).toEqual(['/settings', null])
  })

  it('點選單：答應了才換頁', () => {
    route.hold()
    route.navigate('/help')
    expect([route.current().path, browser.address()]).toEqual(['/settings', '/settings'])
    leave!()
    expect([route.current().path, browser.address()]).toEqual(['/help', '/help'])
  })

  it('按上一頁：網址退回來，答應了才換頁', async () => {
    route.hold()
    browser.back()
    await settled()
    expect([route.current().path, browser.address()]).toEqual(['/settings', '/settings'])
    leave!()
    await settled()
    expect([route.current().path, browser.address()]).toEqual(['/', '/'])
  })

  it('不走的話，之後還是會再問', async () => {
    route.hold()
    for (let i = 0; i < 2; i++) {
      leave = null
      browser.back()
      await settled()
      expect([route.current().path, browser.address(), leave !== null]).toEqual(['/settings', '/settings', true])
    }
  })

  it('兩個地方都有修改時，都存好了才不用問', async () => {
    const [first, second] = [route.hold(), route.hold()]
    first()
    route.navigate('/help')
    expect(leave).not.toBeNull()
    leave = null
    second()
    route.navigate('/help')
    expect([route.current().path, leave]).toEqual(['/help', null])
  })

  it('共用同一份草稿的頁面之間不用問', async () => {
    route.hold('/settings')
    route.navigate('/settings/cert')
    browser.back()
    await settled()
    expect([route.current().path, leave]).toEqual(['/settings', null])
    route.navigate('/help')
    expect([route.current().path, leave !== null]).toEqual(['/settings', true])
  })

  it('已經問過的不再問一次，例如刪掉正在改的那一個', () => {
    expect(route.hasUnsaved()).toBe(false)
    route.hold()
    expect(route.hasUnsaved()).toBe(true)
    route.navigate('/overview', { replace: true, discard: true })
    expect([route.current().path, browser.address(), leave]).toEqual(['/overview', '/overview', null])
  })

  it('退回來之後，上一頁和下一頁還是照順序', async () => {
    const release = route.hold()
    browser.back()
    await settled()
    release()
    browser.back()
    await settled()
    expect(route.current().path).toBe('/')
  })
})
