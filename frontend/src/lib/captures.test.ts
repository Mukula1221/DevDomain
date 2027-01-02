import { describe, expect, it } from 'vitest'
import { activeFilters, homeOf, indent, jwtOf, keysOf, look, merge, mockFrom, spoken, unreadable } from './captures'
import { api, app, forward, options, project, settings, site } from './fixtures'
import { itemsOf } from './items'
import type { Capture, CaptureDetail, LogEntry } from './types'

const bytes = (text: string) => new TextEncoder().encode(text)
const never = '0001-01-01T00:00:00Z'
const capture = (uuid: string, over: Partial<Capture> = {}): Capture => ({
  uuid, of: 'site:s-shop', time: '2026-12-29T04:00:01.5Z', started: '2026-12-29T04:00:00Z', ended: '2026-12-29T04:00:01.5Z', method: 'GET', host: 'shop.localhost', port: 8443, uri: `/${uuid}`,
  status: 200, millis: 1500, wait: 20, size: 10, type: 'text/plain', target: 'localhost:5173', broken: '', replay: false, messages: 0, ...over,
})
const line = (id: number, uuid: string | undefined, time: string): LogEntry & { id: number } => ({ id, uuid, time, host: 'shop.localhost', method: 'GET', uri: `/${id}`, status: 200, millis: 3, size: 1 })

describe('合併連線記錄和記下的內容', () => {
  it('同一個請求只有一列，進行中的在最上面，只有記下的照時間插進去', () => {
    const rows = [line(3, undefined, '2026-12-29T04:00:03.123456Z'), line(2, 'b', '2026-12-29T04:00:02Z'), line(1, undefined, '2026-12-29T04:00:01Z')]
    const got = merge(rows, [capture('run', { time: '2026-12-29T04:00:00Z', ended: never, status: 0 }), capture('again', { replay: true }), capture('b')])
    expect(got.map((r) => [r.uuid ?? r.id, r.capture?.uuid, r.running ?? false])).toEqual([['run', 'run', true], [3, undefined, false], ['b', 'b', false], ['again', 'again', false], [1, undefined, false]])
    expect(got[0]).toMatchObject({ host: 'shop.localhost', uri: '/run', time: '2026-12-29T04:00:00Z' })
    expect(got[3]).toMatchObject({ time: '2026-12-29T04:00:01.5Z', millis: 1500, status: 200 })
    expect(got[2]!.millis).toBe(3) // 連線記錄寫的為準
  })
  it('傳到一半斷線的，Caddy 來不及寫花多久和接到哪裡，用記下的補上', () => {
    const [got] = merge([{ ...line(1, 'a', '2026-12-29T04:00:02Z'), millis: 0 }], [capture('a')])
    expect(got).toMatchObject({ id: 1, time: '2026-12-29T04:00:02Z', size: 1, millis: 1500, wait: 20, target: 'localhost:5173', type: 'text/plain' })
    expect(got!.running).toBeUndefined()
  })
  it('沒有記下任何內容時，原本的列不會變', () => {
    const rows = [line(1, 'x', '2026-12-29T04:00:03Z')]
    expect(merge(rows, [])).toBe(rows)
  })
})

it('在專案打開就記整個專案，只看一個網域時不會多記別的', () => {
  const state = app([site('mine', { type: 'project', project: 'x', server: 'web' }), site('api2', { type: 'project', project: 'x', server: 'api' }), site('blog')], [project()])
  const { own } = itemsOf(state)
  expect(keysOf(own.slice(0, 2))).toEqual(['site:s-mine', 'project:x', 'site:s-api2'])
  expect(keysOf([own[1]!])).toEqual(['site:s-api2'])
  expect(keysOf([own[2]!])).toEqual(['site:s-blog'])
  expect(keysOf(itemsOf(app([], [project()])).auto)).toEqual(['project:x'])
})

describe('假回應存在哪個網域', () => {
  const state = (sites: ReturnType<typeof site>[]) => ({ ...app(sites, [project({ servers: [{ ...api, label: '', front: true, path: 'web' }, api] })]), defaults: { site: { ...site(''), id: '' }, settings, forward: forward() } })
  it('存過的網域就是它自己', () => expect(homeOf('mine.localhost', state([site('mine')]))?.id).toBe('s-mine'))
  it('專案自動的會存成一個新的，接到原本那個伺服器', () => {
    expect(homeOf('api.shop.localhost', state([]))).toMatchObject({ id: '', domains: ['api.shop.localhost'], type: 'project', project: 'x', server: 'api' })
  })
  it('固定接到某個分支的不能存', () => expect(homeOf('shop-fix-cart.localhost', state([]))).toBeUndefined())
  it('不認得的網域不能存', () => expect(homeOf('gone.localhost', state([]))).toBeUndefined())
})

describe('判斷內容', () => {
  it.each([
    ['{"a":1}', 'application/json; charset=utf-8', { kind: 'json', text: '{\n  "a": 1\n}' }],
    ['{"a":1}', '', { kind: 'json', text: '{\n  "a": 1\n}' }],
    ['{"a":', 'application/json', { kind: 'text', text: '{"a":' }],
    ['<p>嗨</p>', 'text/html', { kind: 'text', text: '<p>嗨</p>' }],
    ['a=1&b=%E5%97%A8+x&a=2', 'application/x-www-form-urlencoded', { kind: 'fields', fields: [{ name: 'a', value: '1' }, { name: 'b', value: '嗨 x' }, { name: 'a', value: '2' }] }],
    ['', 'text/plain', { kind: 'empty' }],
    ['plain', '', { kind: 'text', text: 'plain' }],
    ['12', 'text/plain', { kind: 'text', text: '12' }],
  ])('%s（%s）', (text, type, want) => expect(look(bytes(text), type)).toEqual(want))
  it('不是 UTF-8 的照標頭或網頁裡寫的編碼', () => {
    const big5 = new Uint8Array([0xa4, 0xa4, 0xa4, 0xe5])
    expect(look(big5, 'text/plain; charset=big5')).toEqual({ kind: 'text', text: '中文' })
    const page = new Uint8Array([...bytes('<meta charset="big5">'), ...big5])
    expect(look(page, 'text/html')).toEqual({ kind: 'text', text: '<meta charset="big5">中文' })
  })
  it('只留到一半的字不會變成亂碼', () => expect(look(bytes('中文').slice(0, 4), 'text/plain')).toEqual({ kind: 'text', text: '中' }))
  it('圖片和檔案', () => {
    const png = new Uint8Array([0x89, 0x50, 0x4e, 0x47, 0, 1])
    expect(look(png, 'image/png').kind).toBe('image')
    expect(look(png, 'image/tiff').kind).toBe('binary')
    expect(look(png, '').kind).toBe('binary')
    expect(look(bytes('hello'), 'application/octet-stream').kind).toBe('text')
  })
  it('上傳檔案的表單拆成一個個欄位', () => {
    const form = new Uint8Array([...bytes('--XX\r\nContent-Disposition: form-data; name="名稱"\r\n\r\n蘋果\r\n--XX\r\nContent-Disposition: form-data; name="photo"; filename="a \\"b\\".png"\r\nContent-Type: image/png\r\n\r\n'), 0x89, 0, 0xff, ...bytes('\r\n--XX--\r\n')])
    expect(look(form, 'multipart/form-data; boundary=XX')).toEqual({ kind: 'fields', fields: [{ name: '名稱', value: '蘋果' }, { name: 'photo', file: 'a "b".png', type: 'image/png', size: 3 }] })
  })
  it('解不開的壓縮說得出是哪一種', () => {
    expect([unreadable('br'), unreadable('gzip'), unreadable('gzip, zstd'), unreadable('')]).toEqual(['br', '', 'zstd', ''])
  })
})

it('排 JSON 時不會改到內容，太大的數字和重複的欄位都留著', () => {
  expect(indent('{"id":12345678901234567890,"id":1.0,"s":"a\\"{b}, c:d","list":[1,{"x":[]},{}],"n":null}')).toBe(`{
  "id": 12345678901234567890,
  "id": 1.0,
  "s": "a\\"{b}, c:d",
  "list": [
    1,
    {
      "x": []
    },
    {}
  ],
  "n": null
}`)
  expect(indent('{oops}')).toBeNull()
  expect(indent(`{"a":"${'x'.repeat(600_000)}"}`)).toHaveLength(600_013) // 很長的字串不能讓瀏覽器當掉
})

it('JWT 看得到裡面寫什麼、什麼時候到期，不是的就算了', () => {
  const part = (o: object) => btoa(String.fromCharCode(...bytes(JSON.stringify(o)))).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '')
  const token = `${part({ alg: 'HS256' })}.${part({ name: '測試', exp: 1798235039 })}.c2ln`
  const got = jwtOf(`Bearer ${token}`)!
  expect(got).toMatchObject({ header: { alg: 'HS256' }, payload: { name: '測試', exp: 1798235039 } })
  expect(got.expires?.getTime()).toBe(1798235039000)
  expect(jwtOf(`sid=1; auth=${token}; b=2`)?.payload).toMatchObject({ name: '測試' })
  for (const no of ['Bearer abc', 'eyJhbGciOiJ9.xx.yy', '']) expect(jwtOf(no)).toBeUndefined()
})

const detail = (over: Partial<CaptureDetail> = {}): CaptureDetail => ({
  ...capture('a', { uri: '/api/users/1?x=2', status: 201, type: 'application/json' }), proto: 'HTTP/2.0', ip: '127.0.0.1', requestHeaders: [], trailers: [],
  responseHeaders: ['Content-Type: application/json', 'Set-Cookie: a=1', 'Date: x', 'Content-Length: 2', 'Etag: "1"', 'Cache-Control: max-age=1', 'X-Total: 9', 'Access-Control-Allow-Origin: *', 'Access-Control-Expose-Headers: X-Total', 'Content-Encoding: gzip'].map((l) => ({ name: l.split(': ')[0]!, value: l.split(': ')[1]!, secret: false })),
  request: { type: '', encoding: '', size: 0, kept: 0 }, response: { type: 'application/json', encoding: 'gzip', size: 2, kept: 2 }, origin: null, mock: null, network: null, cache: '', mirror: null, replaced: 0, ...over,
})

it('存成假回應時，路徑不含參數，拿掉 cookie、日期、長度和快取的標頭', () => {
  expect(mockFrom(detail({ method: 'HEAD' }), bytes('{}'))).toEqual({
    off: false, method: 'GET', path: '/api/users/1', status: 201, headers: [{ name: 'Content-Type', value: 'application/json' }, { name: 'X-Total', value: '9' }, { name: 'Access-Control-Expose-Headers', value: 'X-Total' }], body: '{}', base64: false, delay: '',
  })
  expect(mockFrom(detail(), new Uint8Array([0x89, 0xff]))).toMatchObject({ body: 'if8=', base64: true, method: 'GET' })
})


it('開著的才寫在標題下面，關掉的假回應不算', () => {
  const mock = mockFrom(detail(), bytes('1'))
  const rule = { off: false, from: 'a', to: 'b', regex: false }
  expect(activeFilters(options)).toEqual([])
  expect(activeFilters({ ...options, mocks: [{ ...mock, off: true }], replace: [{ ...rule, off: true }] })).toEqual([])
  expect(activeFilters({ ...options, network: true, mocks: [mock, mock, { ...mock, off: true }], cache: true, limit: true, mirror: true, replace: [rule] })).toEqual(['模擬網路中', '2 個假回應', '限制次數', '快取', '複製請求', '取代文字'])
})

it('時間寫成平常說話的樣子', () => {
  expect([spoken('1h'), spoken('30m'), spoken('1h30m'), spoken('90m'), spoken('45s'), spoken('24h'), spoken('7d')]).toEqual(['1 小時', '30 分鐘', '1.5 小時', '1.5 小時', '1 分鐘', '24 小時', '7 天'])
})
