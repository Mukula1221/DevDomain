import type { ReactElement, ReactNode } from 'react'
import { isValidElement } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { beforeEach, expect, it, vi } from 'vitest'
import { api, app, copy, project, stack, web } from './lib/fixtures'
import { itemsOf } from './lib/items'
import { isPulling } from './lib/stacks'
import type { Pull, StackState } from './lib/types'
import { cardsOf } from './site/domain-cards'
import { DownloadToast, PullList, useDownloads } from './site/downloads'
import { further, type useApp } from './state'

// 這些檔案一載入就會用到瀏覽器
const fake = vi.hoisted(() => {
  vi.stubGlobal('window', Object.assign(new EventTarget(), { matchMedia: () => ({ matches: true }) }))
  vi.stubGlobal('location', { pathname: '/', search: '' })
  vi.stubGlobal('history', { state: null, replaceState: () => {} })
  return { stacks: [] as unknown[], done: [] as (string | undefined)[], sent: [] as string[] }
})
vi.mock('./state', async (load) => ({
  ...(await load<typeof import('./state')>()),
  useApp: () => ({ state: { host: { state: { stacks: fake.stacks } } }, isBusy: () => false, run: async (_: string, work: () => Promise<unknown>, options?: { done?: string }) => (await work(), fake.done.push(options?.done), true) }) as unknown as ReturnType<typeof useApp>,
}))
vi.mock('./lib/api', async (load) => {
  const real = await load<typeof import('./lib/api')>()
  return { ...real, api: { ...real.api, host: { ...real.api.host, actStack: async (id: string, action: string) => void fake.sent.push(`${id} ${action}`) } } }
})
beforeEach(() => void ((fake.stacks = []), (fake.done = []), (fake.sent = [])))

function open(screen: ReactElement) {
  const parts: ReactElement<any>[] = []
  let text = ''
  const walk = (node: ReactNode): void => {
    if (typeof node === 'string' || typeof node === 'number') text += node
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
  return { text, buttons: parts.filter((p) => p.type === 'button'), bars: parts.filter((p) => p.type === 'progress').map((p) => p.props.value) }
}

const pull = (name: string, over: Partial<Pull> = {}): Pull => ({ name, done: 0, total: 0, part: 0, ended: false, ...over })
const half = pull('postgres:18', { done: 123_000_000, total: 210_000_000, part: 0.6 })

it('下載時寫出是哪一個 image、下載了多少，還不知道大小的沒有數字', () => {
  const { text, bars } = open(<PullList pulls={[half, pull('redis:8'), pull('nginx:1.29', { done: 5, total: 5, part: 1, ended: true })]} />)
  for (const word of ['postgres:18', '123 MB / 210 MB', 'redis:8', '準備中', 'nginx:1.29', '已完成']) expect(text).toContain(word)
  expect(bars).toEqual([0.6, undefined, 1])
})

it('通知放不下全部時，先列還沒下載完的', () => {
  const all = [pull('a', { ended: true }), pull('b', { ended: true }), pull('c'), pull('d'), pull('e')]
  const { text } = open(<PullList pulls={all} most={3} />)
  expect([['a', 'b', 'c', 'd', 'e'].map((name) => text.includes(name)), text.includes('另外 2 個')]).toEqual([[false, false, true, true, true], true])
})

it('第一次建立時也會先下載 image，建置不算', () => {
  const now = (over: Partial<StackState>) => isPulling(stack('shop', over))
  expect([now({ doing: 'pull' }), now({ doing: 'create', pulls: [half] }), now({ doing: 'create', pulls: [{ ...half, ended: true }] }), now({ doing: 'build' }), now({ doing: 'renew' }), now({})]).toEqual([true, true, false, false, false, false])
})

it('右下角的通知可以取消，換 container 時不行，失敗的不在這裡', async () => {
  const Jobs = () => useDownloads().jobs.map((s) => <DownloadToast key={s.id} stack={s} onHide={() => {}} />)
  fake.stacks = [stack('shop', { doing: 'pull', pulls: [half] }), stack('web', { wrong: 'no space left' }), stack('api', { doing: 'build' })]
  const busy = open(<Jobs />)
  expect([busy.text.includes('正在下載 shop 的 image'), busy.text.includes('postgres:18'), busy.text.includes('web'), busy.text.includes('api')]).toEqual([true, true, false, false])
  await busy.buttons[0]!.props.onClick()
  expect([fake.sent, fake.done]).toEqual([['t-shop cancel'], ['已取消下載，shop 維持原本的版本']])
  fake.stacks = [stack('shop', { doing: 'renew' })]
  const swap = open(<Jobs />)
  expect([swap.text.includes('正在重新建立 shop 的 container'), swap.buttons.map((b) => b.props['aria-label'])]).toEqual([true, ['隱藏']])
})

it('匯出讀完之後，進度條留在最後，不會跳回去', () => {
  expect(further(undefined, { done: 0, total: 0 })).toEqual({ done: 0, total: 0 })
  expect(further({ done: 5, total: 10 }, { done: 8, total: 10 })).toEqual({ done: 8, total: 10 })
  expect(further({ done: 8, total: 10 }, { done: 0, total: 0 })).toEqual({ done: 10, total: 10 })
})

it('網域的卡片只看接到的那個伺服器，別的在執行不算', () => {
  const shop = project({ id: 'p1', name: 'shop', servers: [web, api], copies: [copy('main', { api: [5000] })] })
  const { auto } = itemsOf(app([], [shop]))
  expect(auto[0]!.tone).toBe('on') // 清單上整個專案算在執行
  expect(cardsOf(shop, auto).map((c) => [c.domain, c.status.tone])).toEqual([['shop.localhost', 'off'], ['api.shop.localhost', 'on']])
  const off = { ...shop, off: true }
  expect(cardsOf(off, itemsOf(app([], [off])).auto)[0]!.status.tone).toBe('paused')
})
