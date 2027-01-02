import type { ReactNode } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it, vi } from 'vitest'
import type { Row } from './lib/live'
import type { EventEntry, LogEntry, StatsReport, StatsRow } from './lib/types'
import { EventTable, whoOf } from './pages/events'
import { StatsBody } from './pages/stats'
import { RequestDetail } from './site/request-detail'
import { RequestTable } from './site/requests'

// 這些畫面一載入就會用到瀏覽器，要在載入之前準備好
vi.hoisted(() => {
  vi.stubGlobal('window', Object.assign(new EventTarget(), { matchMedia: () => ({ matches: true }) }))
  vi.stubGlobal('location', { pathname: '/', search: '' })
  vi.stubGlobal('history', { state: null, replaceState: () => {} })
})
vi.mock('./state', () => ({
  useApp: () => ({ notify: () => {}, isBusy: () => false, own: [{ path: '/site/s-nas', site: { id: 's-nas', domains: [] } }], auto: [], groups: [{ item: { path: '/project/x', project: { id: 'x' } } }], state: { config: { forwards: [{ id: 'db' }] } } }),
}))

/** 畫面上看得到的字，一段一行。 */
function words(node: ReactNode): string[] {
  const html = renderToStaticMarkup(<>{node}</>)
  return html.replaceAll(/<svg.*?<\/svg>/g, '').split(/<[^>]*>/).map((s) => s.replaceAll('&#x27;', "'").replaceAll('&amp;', '&').trim()).filter(Boolean)
}

const request = (over: Partial<LogEntry> = {}) => ({
  id: 1, time: '2026-12-29T14:03:05', host: 'shop.localhost', method: 'GET', uri: '/api/orders/42?page=1', status: 500, millis: 182, size: 12_600, uuid: 'x', wait: 170, target: 'localhost:53211', branch: 'fix-cart',
  proto: 'HTTP/2.0', tls: 'tls1.3', ip: '10.88.0.1', agent: 'curl/8.24.0', referer: 'https://shop.localhost/orders', type: 'application/json', ...over,
})

describe('一筆連線', () => {
  it('表格的每一列用鍵盤也打得開，看得到接到哪個目標和分支', () => {
    const table = <RequestTable rows={[request(), request({ millis: 0 })]} />
    expect(renderToStaticMarkup(table).match(/<button[^>]*aria-label="14:03:05，檢視詳細資料"/g)).toHaveLength(2)
    const text = words(table)
    for (const word of ['localhost:53211', 'fix-cart', '182 ms', '—']) expect(text).toContain(word)
  })

  it('詳細寫出全部，花費分成開始回應和傳完', () => {
    const text = words(<RequestDetail request={request()} onOpen={() => {}} onClose={() => {}} />).join('\n')
    for (const word of ['GET /api/orders/42', 'https://shop.localhost/api/orders/42?page=1', '伺服器錯誤', 'fix-cart', '開始回應 170 ms', '傳輸完成 12 ms', '13 KB', 'HTTP/2　TLS 1.3', '10.88.0.1', 'curl 8.24.0', 'https://shop.localhost/orders']) expect(text).toContain(word)
  })

  it('舊的記錄只有幾項，沒有的不寫', () => {
    const { id, time, host, method, uri, status, millis, size } = request({ status: 200 })
    const text = words(<RequestDetail request={{ id, time, host, method, uri, status, millis, size }} onOpen={() => {}} onClose={() => {}} />)
    expect(text.filter((w) => ['狀態', '錯誤原因', '目的地', '回應時間', '大小', '內容類型', '通訊協定', '來源 IP', '帳號', '瀏覽器', '來源頁', '時間'].includes(w))).toEqual(['狀態', '回應時間', '大小', '時間'])
  })

  it('傳到一半斷線的不寫花多久，會說明原因', () => {
    const text = words(<RequestDetail request={request({ status: 200, millis: 0, wait: undefined, target: undefined })} onOpen={() => {}} onClose={() => {}} />)
    expect(text).not.toContain('回應時間')
    expect(text).not.toContain('目的地') // 這時候記錄裡沒有，不是真的沒有接到
    expect(text.join('')).toContain('傳輸中斷')
  })

  it('DevDomain 自己回答的會說明', () => {
    expect(words(<RequestDetail request={request({ status: 200, target: undefined, branch: undefined })} onOpen={() => {}} onClose={() => {}} />)).toContain('由 DevDomain 回應，未送到伺服器')
  })
})

describe('統計', () => {
  const row = (codes: StatsRow['codes'], over: Partial<StatsRow> = {}): StatsRow => ({ count: codes.reduce((a, b) => a + b), failed: codes[2] + codes[3] + codes[4], codes, out: 2048, in: 0, p50: 24, p95: 310, p99: 900, ...over })
  const none = row([0, 0, 0, 0, 0], { p50: null, p95: null, p99: null })
  const report = (over: Partial<StatsReport> = {}): StatsReport => ({
    cells: [{ at: '2026-12-29T14:00:00', ...none }, { at: '2026-12-29T14:01:00', ...row([90, 5, 4, 1, 0]) }], total: row([90, 5, 4, 1, 0]), hosts: [], targets: [], most: [], slow: [], failed: [], since: '2026-12-29T09:00:00', ...over,
  })
  const drawn = (r: StatsReport) => <StatsBody report={r} range="1h" onHost={() => {}} />

  it('四個數字，和唸給看不到畫面的人聽的最後一格', () => {
    const text = words(drawn(report()))
    for (const word of ['100', '5.0%', '5 次', '24 ms', '310 ms']) expect(text).toContain(word)
    expect(renderToStaticMarkup(drawn(report()))).toContain('aria-valuetext="14:01，2xx 90，3xx 5，4xx 4，5xx 1，中位數 24 ms，P95 310 ms"')
  })

  it('沒有資料時說怎麼才會有，這段時間沒有的說法不一樣', () => {
    const empty = { cells: [{ at: '2026-12-29T14:00:00', ...none }], total: none }
    expect(words(drawn(report({ ...empty, since: null }))).join('')).toContain('尚無統計資料')
    expect(words(drawn(report(empty))).join('')).toContain('這段時間沒有連線')
  })

  it('不只一個網域時才列每個網域，點了只看那一個', () => {
    const [a, b] = ['shop.localhost', 'api.shop.localhost'].map((host) => row([1, 0, 0, 0, 0], { host })) as [StatsRow, StatsRow]
    expect(words(drawn(report({ hosts: [a] })))).not.toContain('每個網域')
    const both = report({ hosts: [a, b], most: [{ ...b, path: 'POST /cart' }] })
    expect(renderToStaticMarkup(drawn(both))).toContain('<button type="button" class="row-open">api.shop.localhost</button>')
    expect(words(drawn(both)).join('')).toContain('POSTapi.shop.localhost/cart') // 方法在網域前面
  })
})

describe('事件', () => {
  const event = (over: Partial<Row<EventEntry>>) => ({ id: 1, at: '2026-12-29T14:03:05', kind: 'start', text: '啟動 shop 的 web', ...over })

  it('寫出誰做的，AI 工具寫名稱，DevDomain 自己做的不寫', () => {
    expect(['web', 'command', 'tray', 'outside', 'ai:claude-code', undefined].map(whoOf)).toEqual(['網頁', '指令', '系統匣圖示', '其他地方', 'claude-code', ''])
  })

  it('點了到那個專案或網域，已經刪掉的不能點。有問題的不是只有顏色不一樣', () => {
    const html = renderToStaticMarkup(<EventTable rows={[event({ project: 'x', kind: 'crash', bad: true }), event({ id: 2, site: 's-nas', text: '修改 nas.localhost' }), event({ id: 3, project: 'gone', kind: '以後才有的', text: '移除專案 old' }), event({ id: 4, site: 'db', text: '修改 port 轉送' })]} />)
    expect([...html.matchAll(/<a [^>]*href="([^"]+)"[^>]*>([^<]+)/g)].map((m) => [m[1], m[2]])).toEqual([['/project/x/log?at=2026-12-29T14%3A03%3A05', '啟動 shop 的 web'], ['/site/s-nas', '修改 nas.localhost'], ['/ports/db', '修改 port 轉送']])
    expect(html).toContain('移除專案 old')
    expect(html.match(/錯誤/g)).toHaveLength(1)
    expect(html).toContain('12/29 14:03:05')
  })

  it('失敗的到那一次的 log，沒有執行到的和平常的到專案，container 的到那一列', () => {
    const to = (over: Partial<EventEntry>) => renderToStaticMarkup(<EventTable rows={[event({ project: 'x', ...over })]} />).match(/href="([^"]+)"/)?.[1]?.replaceAll('&amp;', '&')
    expect(to({ kind: 'fail', bad: true, server: 'web', run: '20261231-080000.000_main' })).toBe('/project/x/log?server=web&run=20261231-080000.000_main')
    expect(to({ kind: 'fail', bad: true, server: 'web' })).toBe('/project/x')
    expect(to({ kind: 'start' })).toBe('/project/x')
    expect(to({ kind: 'start', project: '', crate: 'docker-shop-db' })).toBe('/containers?find=docker-shop-db')
  })
})
