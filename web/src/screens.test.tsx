import { isValidElement, type ReactElement, type ReactNode } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { expect, it, vi } from 'vitest'
import { App } from './app'
import { app, options, settings, site } from './lib/fixtures'
import { itemsOf } from './lib/items'
import type { AppState } from './lib/types'
import { Backup } from './pages/backup'
import { Sidebar } from './sidebar'
import { SiteForm } from './site/site-form'
import type { useApp } from './state'

type Shared = ReturnType<typeof useApp>

// 這些畫面一載入就會用到瀏覽器，要在載入之前準備好
const fake = vi.hoisted(() => {
  vi.stubGlobal('window', Object.assign(new EventTarget(), { matchMedia: () => ({ matches: true }) }))
  vi.stubGlobal('location', { pathname: '/', search: '' })
  vi.stubGlobal('history', { state: null, replaceState: () => {} })
  return { path: '/', shared: null as unknown }
})
vi.mock('./state', () => ({ useApp: () => fake.shared }))
// 沒有瀏覽器時，React 不能訂閱網址的變化，直接給
vi.mock('./router', async (load) => ({ ...(await load<typeof import('./router')>()), usePath: () => fake.path, useSearch: () => '' }))

/** 後端說現在是這樣。回傳通知過使用者哪幾種訊息。 */
function given(sites: Parameters<typeof app>[0], over: Partial<AppState> = {}): string[] {
  const told: string[] = []
  const state = app(sites, [], {
    service: { state: 'running', message: '', notice: '', done: 0, total: 0 }, caddy: { current: 'v2.11.9', newer: false }, update: null, error: null, defaults: { site: site(''), settings }, ...over,
  })
  fake.shared = {
    ...itemsOf(state), state, offline: false, trusted: true, toasts: [], isBusy: () => false, notify: (_, tone = 'ok') => told.push(tone),
    refresh: async () => {}, run: async () => true, dismiss: () => {}, watch: () => {},
  } satisfies Shared
  return told
}

/** 把畫面攤開成一個個按鈕和輸入框。沒有真的瀏覽器，但是按下去會執行的就是真的那個函式。 */
function open(screen: ReactElement) {
  const parts: ReactElement<any>[] = []
  let text = ''
  const walk = (node: ReactNode): void => {
    if (typeof node === 'string') text += node
    else if (Array.isArray(node)) node.forEach(walk)
    else if (isValidElement(node)) {
      const part = node as ReactElement<any>
      if (typeof part.type === 'function') return walk((part.type as (props: unknown) => ReactNode)(part.props))
      parts.push(part)
      walk(part.props.children)
    }
  }
  const Screen = () => (walk(screen), null)
  renderToStaticMarkup(<Screen />)
  const find = (name: string, value: string) => parts.find((p) => p.props[name] === value)!.props
  return { find, text }
}

it.each([
  ['Enter', '打開第一個'],
  ['ArrowDown', '移到第一個'],
])('搜尋時按 %s 會%s，但是輸入法正在選字時不會', (key, what) => {
  given([site('shop')])
  const { find } = open(<Sidebar currentPath="/" page="home" problems={0} />)
  const did: string[] = []
  const first = { click: () => did.push('打開第一個'), focus: () => did.push('移到第一個') }
  const box = {}
  find('className', 'side').ref.current = { querySelector: () => first, querySelectorAll: () => [first] }
  find('type', 'search').ref.current = box
  vi.stubGlobal('document', { activeElement: box })
  const press = (isComposing: boolean) => find('type', 'search').onKeyDown({ key, nativeEvent: { isComposing }, preventDefault: () => {} })

  press(true)
  expect(did).toEqual([])
  press(false)
  expect(did).toEqual([what])
})

it('背景程式停掉時，正在看的專案不會說成已經刪除', () => {
  fake.path = '/project/x'
  const saysDeleted = (host: AppState['host']) => {
    given([], { host })
    return open(<App />).text.includes('刪除')
  }
  const { host } = app([])
  expect(saysDeleted({ enabled: true, online: false, state: null })).toBe(false)
  expect(saysDeleted(host)).toBe(true) // 背景程式在跑，清單上沒有，才是真的刪了
})

it.each([
  ['有一筆沒有 domains，說檔案不對', '{"schema":1,"sites":[{}]}', ['bad']],
  ['有一筆是空的，說檔案不對', '{"schema":1,"sites":[null]}', ['bad']],
  ['沒有 sites，說檔案不對', '{"schema":1}', ['bad']],
  ['不是 JSON，說檔案不對', 'hello', ['bad']],
  ['是匯出的設定，不會說不對', '{"schema":1,"sites":[{"domains":["shop.localhost"]}]}', []],
])('匯入的檔案%s', async (_, text, want) => {
  const told = given([])
  const { find } = open(<Backup config={app([]).config!} />)
  await find('type', 'file').onChange({ target: { files: [new File([text], 'devdomain.json')], value: '' } })
  expect(told).toEqual(want)
})

it('進階設定有改過，才有換回預設值的按鈕', () => {
  given([])
  const hasButton = (changed: Partial<typeof options>) => open(<SiteForm site={site('shop', {}, changed)} />).text.includes('換回預設值')
  expect(hasButton({})).toBe(false)
  expect(hasButton({ dialTimeout: '9s' })).toBe(true)
})
