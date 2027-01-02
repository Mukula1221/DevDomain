import { describe, expect, it } from 'vitest'
import { changes } from './diff'
import { rule as anyRule, forward, settings, site } from './fixtures'
import type { Config, Site } from './types'

const config = (sites: Site[], over: Partial<Config> = {}): Config => ({ schema: 1, paused: false, settings, sites, forwards: [], ...over })
const rule = (path: string, target: string) => anyRule(path, { targets: [target] })

describe('還原會變什麼', () => {
  it('都一樣時是空的', () => expect(changes(config([site('a')]), config([site('a')]))).toEqual([]))

  it('多的、少的、改過的分開列', () => {
    const list = changes(config([site('a'), site('gone')]), config([site('a', { targets: ['localhost:9000'], paused: true }), site('back', { name: '後台' })]))
    expect(list).toEqual([
      { kind: 'add', title: '後台', details: [] },
      { kind: 'change', title: 'a.localhost', details: ['將暫停', '目標：localhost:5173 → localhost:9000'] },
      { kind: 'remove', title: 'gone.localhost', details: [] },
    ])
  })

  it('換類型時只寫有在用的欄位', () => {
    const [found] = changes(config([site('a')]), config([site('a', { type: 'files', folder: 'docs' })]))
    expect(found!.details).toEqual(['類型：伺服器 → 資料夾', '資料夾：未填寫 → docs'])
  })

  it('路徑規則用路徑對應', () => {
    const [found] = changes(config([site('a', { rules: [rule('/api', '1'), rule('/old', '2')] })]), config([site('a', { rules: [rule('/api', '3'), rule('/new', '4')] })]))
    expect(found!.details).toEqual(['/api 的目標：1 → 3', '新增路徑規則 /new', '移除路徑規則 /old'])
  })

  it('同一段路徑有好幾條時用條件分，比重和送出的路徑也說得出來', () => {
    const when = [{ kind: 'header', name: 'X-A', op: 'is', value: '2' }] as const
    const before = site('a', { shares: { '1': { weight: 3, off: false } }, rules: [rule('/api', '1'), anyRule('/api', { targets: ['2'], when: [...when], stripPrefix: true })] })
    const after = site('a', { shares: { '1': { weight: 1, off: true } }, rules: [rule('/api', '1'), anyRule('/api', { targets: ['2'], when: [...when], rewrite: '/v2' })] })
    const [found] = changes(config([before]), config([after]))
    expect(found!.details).toEqual(['比重和停用：1 3 → 1 停用', '/api（標頭 X-A 等於 2）的送出的路徑：移除 /api → 改為 /v2'])
  })

  it('密碼和自訂指令只說不一樣，不顯示內容', () => {
    const [found] = changes(config([site('a', {}, { passwordHash: 'secret-1', custom: 'x' })]), config([site('a', {}, { passwordHash: 'secret-2', custom: 'y' })]))
    expect(found!.details).toEqual(['密碼：內容不同', 'Caddyfile 指令：內容不同'])
  })

  it('標頭只寫名稱，內容可能是 token', () => {
    const header = (value: string) => [{ op: 'set' as const, name: 'Authorization', value }]
    const [found] = changes(config([site('a', {}, { requestHeaders: header('Bearer 1') })]), config([site('a', {}, { requestHeaders: header('Bearer 2') })]))
    expect(found!.details).toEqual(['請求標頭：內容不同'])
  })

  it('port 轉送', () => {
    const [db, cache] = [forward({ id: 'db', name: '測試資料庫' }), forward({ id: 'cache', port: 6380 })]
    const next = { ...db, rev: 2, paused: true, port: 5434, options: { ...db.options, tls: 'on' as const, maxConns: 5 } }
    expect(changes(config([], { forwards: [db, cache] }), config([], { forwards: [next, forward({ id: 'new', name: '佇列' })] }))).toEqual([
      { kind: 'add', title: '佇列', details: [] },
      { kind: 'change', title: '測試資料庫', details: ['將暫停', '本機 port：5433 → 5434', '連線數上限：1000 → 5', '接收 TLS 連線：關閉 → 開啟'] },
      { kind: 'remove', title: 'localhost:6380', details: [] },
    ])
    const old = config([])
    delete (old as Partial<Config>).forwards // 舊版匯出的檔案沒有這一項
    expect(changes(old, config([], { forwards: [db] }))).toEqual([{ kind: 'add', title: '測試資料庫', details: [] }])
  })

  it('假回應用方法和路徑稱呼，取代文字用要換掉的字', () => {
    const mock = { off: false, method: 'GET', path: '/api/a', status: 200, headers: [], body: '1', base64: false, delay: '' }
    const [found] = changes(config([site('a', {}, { mocks: [mock] })]), config([site('a', {}, { mocks: [{ ...mock, method: '' }], replace: [{ off: false, from: 'Shop', to: 'Store', regex: false }], networkFailStatus: 503, limitBy: 'all' })]))
    expect(found!.details).toEqual(['假回應：GET /api/a → /api/a', '失敗時的回應：中斷連線 → 回應 503', '計算方式：依來源 IP → 全部合併計算', '取代文字：無 → Shop'])
    const [body] = changes(config([site('a', {}, { mocks: [mock] })]), config([site('a', {}, { mocks: [{ ...mock, body: '2' }] })]))
    expect(body!.details).toEqual(['假回應：內容不同'])
  })
  it('設定和順序', () => {
    const [a, b] = [site('a'), site('b')]
    expect(changes(config([a, b]), config([b, a], { paused: true, settings: { ...settings, logKeep: 9, logLevel: 'DEBUG' } }))).toEqual([
      { kind: 'change', title: '設定', details: ['全部網域將暫停', '記錄等級：資訊 → 偵錯', '連線記錄舊檔案保留份數：3 → 9'] },
      { kind: 'change', title: '順序', details: [] },
    ])
  })
})
