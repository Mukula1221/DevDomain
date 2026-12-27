import { describe, expect, it } from 'vitest'
import { changes } from './diff'
import { action, settings, site } from './fixtures'
import type { Config, Site } from './types'

const config = (sites: Site[], over: Partial<Config> = {}): Config => ({ schema: 1, paused: false, settings, sites, ...over })
const rule = (path: string, target: string) => ({ ...action({ targets: [target] }), path, stripPrefix: false })

describe('還原會變什麼', () => {
  it('都一樣時是空的', () => expect(changes(config([site('a')]), config([site('a')]))).toEqual([]))

  it('多的、少的、改過的分開列', () => {
    const list = changes(config([site('a'), site('gone')]), config([site('a', { targets: ['localhost:9000'], paused: true }), site('back', { name: '後台' })]))
    expect(list).toEqual([
      { kind: 'add', title: '後台', details: [] },
      { kind: 'change', title: 'a.localhost', details: ['會暫停', '目標：localhost:5173 → localhost:9000'] },
      { kind: 'remove', title: 'gone.localhost', details: [] },
    ])
  })

  it('換類型時只寫有在用的欄位', () => {
    const [found] = changes(config([site('a')]), config([site('a', { type: 'files', folder: 'docs' })]))
    expect(found!.details).toEqual(['類型：開發 server → 資料夾網站', '資料夾：沒有填 → docs'])
  })

  it('路徑規則用路徑對應', () => {
    const [found] = changes(config([site('a', { rules: [rule('/api', '1'), rule('/old', '2')] })]), config([site('a', { rules: [rule('/api', '3'), rule('/new', '4')] })]))
    expect(found!.details).toEqual(['/api 的目標：1 → 3', '多了路徑規則 /new', '少了路徑規則 /old'])
  })

  it('密碼和自訂指令只說不一樣，不顯示內容', () => {
    const [found] = changes(config([site('a', {}, { passwordHash: 'secret-1', custom: 'x' })]), config([site('a', {}, { passwordHash: 'secret-2', custom: 'y' })]))
    expect(found!.details).toEqual(['密碼：內容不一樣', 'Caddyfile 指令：內容不一樣'])
  })

  it('標頭只寫名稱，內容可能是 token', () => {
    const header = (value: string) => [{ op: 'set' as const, name: 'Authorization', value }]
    const [found] = changes(config([site('a', {}, { requestHeaders: header('Bearer 1') })]), config([site('a', {}, { requestHeaders: header('Bearer 2') })]))
    expect(found!.details).toEqual(['送給目標的標頭：內容不一樣'])
  })

  it('設定和順序', () => {
    const [a, b] = [site('a'), site('b')]
    expect(changes(config([a, b]), config([b, a], { paused: true, settings: { ...settings, logKeep: 9, logLevel: 'DEBUG' } }))).toEqual([
      { kind: 'change', title: '設定', details: ['全部網域會暫停', '記多細：一般 → 全部細節', '舊檔案保留幾份：3 → 9'] },
      { kind: 'change', title: '順序', details: [] },
    ])
  })
})
