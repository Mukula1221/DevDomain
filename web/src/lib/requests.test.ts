import { describe, expect, it } from 'vitest'
import { use } from './lang'
import { browserOf, bytes, curlOf, duration, isFailed, reasonOf, statusText, toneOf, urlOf, wordsOf } from './requests'
import type { LogEntry } from './types'

const request = (over: Partial<LogEntry> = {}): LogEntry => ({ time: '2026-12-29T14:03:05+08:00', host: 'shop.localhost', method: 'GET', uri: '/a?b=1', status: 200, millis: 12, size: 10, uuid: 'x', tls: 'tls1.3', ...over })

it('狀態碼說得出意思，沒列到的照第一位數字說', () => {
  expect([200, 404, 499, 101].map(statusText)).toEqual(['成功', '找不到', '用戶端中斷連線', '切換為 WebSocket'])
  expect([207, 399, 418, 599, 0].map(statusText)).toEqual(['成功', '轉址到其他網址', '請求錯誤', '伺服器錯誤', '中斷'])
  expect([200, 304, 404, 500, 0, 499].map(toneOf)).toEqual(['ok', 'ok', 'warn', 'bad', 'bad', 'warn'])
  expect([200, 404, 500, 0, 499].map((status) => isFailed(request({ status })))).toEqual([false, true, true, true, true])
  expect([0, 200, 500].map((status) => isFailed({ status, running: true }))).toEqual([false, false, true]) // 還沒有回應的不是出錯
})

it('花費和大小', () => {
  expect([0.4, 12.4, 999, 1234, 65_000].map(duration)).toEqual(['1 ms', '12 ms', '999 ms', '1.2 s', '65.0 s'])
  expect([0, 512, 1024, 12_600, 3_500_000, 7e9].map(bytes)).toEqual(['0 B', '512 B', '1.0 KB', '13 KB', '3.5 MB', '7.0 GB'])
})

it('阿拉伯文裡，數字和單位照樣從左寫到右', () => {
  use('ar', {})
  expect([duration(12), bytes(512)]).toEqual(['\u206612 ms\u2069', '\u2066512 B\u2069'])
  use('zh-TW', {})
})

it('網址要能直接打開：port 和協定都不能漏', () => {
  expect(urlOf(request())).toBe('https://shop.localhost/a?b=1')
  expect(urlOf(request({ port: 8443 }))).toBe('https://shop.localhost:8443/a?b=1')
  expect(urlOf(request({ tls: undefined }))).toBe('http://shop.localhost/a?b=1')
  expect(urlOf(request({ tls: undefined, uuid: undefined }))).toBe('https://shop.localhost/a?b=1') // 以前的記錄看不出來
})

describe('複製成 curl', () => {
  it('Windows 要指定 curl.exe，也不要檢查憑證有沒有被撤銷', () => {
    expect(curlOf(request(), 'windows')).toBe('curl.exe --ssl-no-revoke "https://shop.localhost/a?b=1"')
    expect(curlOf(request({ tls: undefined }), 'windows')).toBe('curl.exe "http://shop.localhost/a?b=1"')
    expect(curlOf(request({ uri: '/odata?$filter=1' }), 'windows')).toBe("curl.exe --ssl-no-revoke 'https://shop.localhost/odata?$filter=1'") // 雙引號裡的 $ 會被 PowerShell 換掉
  })
  it('其他系統用單引號，方法不是 GET 才寫', () => {
    expect(curlOf(request({ method: 'POST' }), 'mac')).toBe("curl -X POST 'https://shop.localhost/a?b=1'")
    expect(curlOf(request({ method: 'HEAD' }), 'linux')).toBe("curl --head 'https://shop.localhost/a?b=1'")
    expect(curlOf(request({ uri: "/it's" }), 'linux')).toBe("curl 'https://shop.localhost/it%27s'")
    expect(curlOf(request({ method: "GET'; rm -rf ~ #" }), 'linux')).toBe("curl 'https://shop.localhost/a?b=1'") // 方法是對方送的，什麼都有可能
  })
})

it('從 User-Agent 看是什麼瀏覽器', () => {
  const windows = 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Safari/537.36'
  for (const [agent, want] of [
    [windows, 'Chrome 143　Windows'],
    [`${windows} Edg/143.0.0.0`, 'Edge 143　Windows'],
    ['Mozilla/5.0 (X11; Linux x86_64; rv:145.0) Gecko/20100101 Firefox/145.0', 'Firefox 145　Linux'],
    ['Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.1 Safari/605.1.15', 'Safari 26　macOS'],
    ['Mozilla/5.0 (iPhone; CPU iPhone OS 26_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) CriOS/143.0 Mobile/15E148 Safari/604.1', 'Chrome 143　iOS'],
    ['Mozilla/5.0 (Linux; Android 16; Pixel 10) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Mobile Safari/537.36', 'Chrome 143　Android'],
    ['curl/8.24.0', 'curl 8.24.0'],
    ['node', 'node'],
    ['', ''],
  ] as const) expect(browserOf(agent)).toBe(want)
})

it('錯誤原因先看是哪一種提示頁，再來才是 Caddy 說的', () => {
  expect(reasonOf(request({ status: 502, page: 'stopped', error: 'dial tcp' }))).toBe('伺服器未執行')
  expect(reasonOf(request({ status: 502, page: '新的一種', error: 'dial tcp' }))).toBe('dial tcp')
  expect(reasonOf(request({ status: 413, error: 'http: request body too large' }))).toBe('http: request body too large')
  expect(reasonOf(request({ status: 500 }))).toBe('') // 伺服器自己回的錯誤，不知道為什麼
  expect(reasonOf(request({ millis: 0 }))).toContain('傳輸中斷')
})

it('搜尋找得到目標、分支和瀏覽器', () => {
  const words = wordsOf(request({ target: 'localhost:53211', branch: 'fix-cart', agent: 'Mozilla/5.0 Firefox/145.0' }))
  for (const word of ['get', 'shop.localhost/a?b=1', '200', 'localhost:53211', 'fix-cart', 'firefox']) expect(words).toContain(word)
})
