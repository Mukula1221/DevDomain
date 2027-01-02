import { describe, expect, it } from 'vitest'
import { decoded, type EdgeView, type Forward, type ForwardStatus, forwardStatus, forwardTarget, hiddenCopies, keepForward, linkify, mailFields, portText, publishFlag, sshCommand, troubled } from './edge'
import { forward, settings } from './fixtures'

const listening: ForwardStatus = { state: 'listening', why: '', conns: 0, targets: [], ssh: null }
const edge = (status: Partial<ForwardStatus> = {}, over: Partial<EdgeView> = {}): EdgeView => ({ by: 'host', online: true, services: {}, state: { revision: '1', forwards: { a: { ...listening, ...status } }, mail: { state: 'paused', why: '', unread: 0, total: 0 } }, ...over })
const f = (over: Partial<Forward> = {}): Forward => forward({ id: 'a', ...over })
const target = (state: string, why = '') => ({ address: 'db:5432', state, why, conns: 0 })

describe('一筆轉送現在怎樣', () => {
  it.each<[string, Partial<Forward>, EdgeView, string, string]>([
    ['正常', {}, edge(), 'on', '正常'],
    ['暫停', { paused: true }, edge(), 'paused', '已暫停'],
    ['port 被佔住', {}, edge({ state: 'busy', why: '5433 被 postgres 佔用' }), 'bad', '5433 被 postgres 佔用'],
    ['要使用者處理', {}, edge({ state: 'broken', why: '憑證已過期' }), 'bad', '憑證已過期'],
    ['背景程式沒開', {}, edge({}, { online: false, state: null }), 'off', '無法取得狀態'],
    ['剛存好還沒送到', { id: 'new' }, edge(), 'moving', '尚未生效'],
    ['SSH 還在連', { options: { ...f().options, ssh: 'me@bastion' } }, edge({ ssh: { state: 'connecting', why: '' } }), 'moving', '正在連線到 me@bastion'],
    ['SSH 斷線', {}, edge({ ssh: { state: 'retrying', why: 'Connection refused' } }), 'moving', 'SSH 連線中斷，正在重試'],
    ['SSH 要使用者處理', {}, edge({ ssh: { state: 'stopped', why: '不接受金鑰' } }), 'bad', '不接受金鑰'],
    ['目標沒開', {}, edge({ targets: [target('refused', 'db:5432 沒有回應')] }), 'off', 'db:5432 沒有回應'],
    ['好幾個目標都沒開', {}, edge({ targets: [target('refused', 'x'), target('timeout', 'y')] }), 'off', '2 個目標都無法連線'],
    ['有一個能用就好', {}, edge({ targets: [target('refused', 'x'), target('ok')] }), 'on', '正常'],
    ['停用的不算', { shares: { 'db:5432': { weight: 1, off: true } } }, edge({ targets: [target('refused', 'x'), { ...target('refused', '另一個沒有回應'), address: 'db2:5432' }] }), 'off', '另一個沒有回應'],
    ['還不知道目標怎樣', {}, edge({ targets: [target('')] }), 'on', '正常'],
  ])('%s', (_, over, now, tone, text) => {
    expect(forwardStatus(f(over), now)).toEqual({ tone, text })
  })

  it('要處理的才算在左邊的數字裡，暫停和目標沒開不算', () => {
    const all = [f(), f({ id: 'b' }), f({ id: 'c', paused: true }), f({ id: 'd' })]
    const now = edge()
    now.state!.forwards = { a: { ...listening, state: 'busy' }, b: { ...listening, targets: [target('refused')] }, c: { ...listening, state: 'broken' }, d: { ...listening, state: 'broken' } }
    expect(troubled(all, now)).toBe(2)
    expect(troubled(undefined, now)).toBe(0)
  })
})

it('每個目標的狀態。UDP 看不出來就不寫', () => {
  const of = (over: Partial<Forward>, ...targets: ForwardStatus['targets']) => targets.map((x) => Object.values(forwardTarget(f(over), x)))
  // 前面已經有位址了，不用再寫一次
  expect(of({}, target('ok'), target('refused', 'db:5432 沒有回應'), target(''))).toEqual([['on', '正常'], ['bad', '無回應'], ['off', '']])
  expect(of({}, target('unresolved', '找不到主機 db'), target('failed', 'db 的憑證不被這台電腦信任'))).toEqual([['bad', '找不到主機 db'], ['bad', 'db 的憑證不被這台電腦信任']])
  expect(of({ shares: { 'db:5432': { weight: 1, off: true } } }, target(''))).toEqual([['paused', '已停用']])
  expect(of({ paused: true }, target('refused'))).toEqual([['off', '']])
})
it('位址的寫法', () => {
  expect(portText(f({ port: 5433 }))).toBe('localhost:5433')
  expect(portText(f({ port: 5353, protocol: 'udp' }))).toBe('localhost:5353/udp')
  expect(publishFlag(5433, 'tcp')).toBe('-p 127.0.0.1:5433:5433')
  expect(publishFlag(5353, 'udp')).toBe('-p 127.0.0.1:5353:5353/udp')
  expect(sshCommand('me@bastion:2222')).toBe('ssh -p 2222 me@bastion')
  expect(sshCommand('bastion')).toBe('ssh bastion')
})

it('填到一半時按了暫停，草稿跟著換版本。內容真的被改過就不換，存的時候才會擋下來', () => {
  const [before, draft] = [f({ rev: 1 }), f({ rev: 1, name: '改到一半' })]
  expect(keepForward(draft, before, { ...before, rev: 2, paused: true })).toEqual({ ...draft, rev: 2, paused: true })
  expect(keepForward(draft, before, { ...before, rev: 2, port: 9 })).toBe(draft)
})

it('存「設定」頁的時候，收信的那幾項用最新的，不能把剛打開的收信關掉', () => {
  const latest = { ...settings, mailOn: true, mailPort: 2525, logKeep: 9 }
  expect(mailFields(latest)).toEqual({ mailOn: true, mailPort: 2525, mailKeep: 200, mailMaxSize: '25MB', mailTLS: false, mailNotify: false })
})

describe('信的內容', () => {
  it('後端解不開的編碼用瀏覽器解', () => {
    const big5 = btoa(String.fromCharCode(0xc5, 0x77, 0xaa, 0xef))
    expect(decoded({ text: '', charset: 'big5', raw: big5 })).toEqual({ text: '歡迎' })
    expect(decoded({ text: 'hi', charset: '' })).toEqual({ text: 'hi' })
    expect(decoded({ text: '', charset: 'x-unknown', raw: big5 })).toEqual({ text: '', unknown: 'x-unknown' })
    expect(decoded({ text: '', charset: 'big5' })).toEqual({ text: '', unknown: 'big5' })
  })

  it('純文字裡的網址點得開，後面的標點不算', () => {
    const links = (text: string) => linkify(text).flatMap((x) => (typeof x === 'string' ? [] : [x.url]))
    expect(links('請點 https://shop.localhost/verify?token=a_b&x=1。謝謝')).toEqual(['https://shop.localhost/verify?token=a_b&x=1'])
    expect(links('(http://a.test/x), <https://b.test/y> "https://c.test/z".')).toEqual(['http://a.test/x', 'https://b.test/y', 'https://c.test/z'])
    expect(links('javascript:alert(1) ftp://x.test mailto:a@b.c')).toEqual([])
    expect(linkify('a http://b.test c').map((x) => (typeof x === 'string' ? x : x.url)).join('')).toBe('a http://b.test c')
  })

  it('收件人裡沒有寫在信上的，是密件副本', () => {
    const headers = [{ name: 'To', value: 'Amy <amy@shop.test>, "Bob, Jr" <BOB@shop.test>' }, { name: 'cc', value: 'carol@shop.test' }]
    expect(hiddenCopies(['amy@shop.test', 'bob@shop.test', 'carol@shop.test', 'boss@shop.test'], headers)).toEqual(['boss@shop.test'])
    expect(hiddenCopies(['amy@shop.test'], [])).toEqual([]) // 信上沒有寫收件人，全部都說是密件副本沒有意義
  })
})
