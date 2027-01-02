import { expect, it } from 'vitest'
import { curl, curlCmd, type Copied, fetchCode, powerShell } from './copy-as'

const request = (over: Partial<Copied> = {}): Copied => ({ method: 'GET', url: 'https://shop.localhost/api?a=1', headers: [], body: '', ...over })
const headers = [
  ['Host', 'shop.localhost'], ['Content-Length', '3'], ['X-Forwarded-For', '1.2.3.4'], ['Connection', 'keep-alive'], ['Accept-Encoding', 'gzip'], ['Accept', '*/*'], ['X-Empty', ''],
].map(([name, value]) => ({ name: name!, value: value! }))

it('只放需要的標頭，伺服器會看到跟原本一樣的', () => {
  expect(curl(request({ headers }))).toBe("curl 'https://shop.localhost/api?a=1' \\\n  -k \\\n  --compressed \\\n  -H 'Accept: */*' \\\n  -H 'X-Empty;'")
  expect(curlCmd(request({ headers }))).toBe('curl ^"https://shop.localhost/api?a=1^" ^\n  --ssl-no-revoke ^\n  --compressed ^\n  -H ^"Accept: */*^" ^\n  -H ^"X-Empty;^"')
})

it('方法跟 curl 會自己猜的不一樣時才寫', () => {
  const start = (over: Partial<Copied>) => /-X '\w+'|-I/.exec(curl(request(over)))?.[0] ?? ''
  expect([start({}), start({ method: 'POST', body: 'a' }), start({ method: 'POST' }), start({ method: 'PUT', body: 'a' }), start({ method: 'HEAD' }), start({ body: 'a' })]).toEqual(['', '', "-X 'POST'", "-X 'PUT'", '-I', "-X 'GET'"])
})

it('fetch 不放瀏覽器不給改的標頭，有 cookie 時才帶 cookie', () => {
  const all = [...headers, { name: 'Cookie', value: 'sid=1' }, { name: 'Sec-Fetch-Mode', value: 'cors' }, { name: 'Origin', value: 'https://a.localhost' }, { name: 'X-A', value: '"1"' }]
  expect(fetchCode(request({ method: 'POST', body: '{"a":"b"}', headers: all }))).toBe('await fetch("https://shop.localhost/api?a=1", {\n  "method": "POST",\n  "headers": {\n    "Accept": "*/*",\n    "X-Empty": "",\n    "X-A": "\\"1\\""\n  },\n  "body": "{\\"a\\":\\"b\\"}",\n  "credentials": "include"\n})')
})

it('PowerShell 的單引號要寫兩次，彎的也算。有中文時照 UTF-8 送', () => {
  const all = [{ name: 'Cookie', value: 'sid=1; b=2' }, { name: 'X-A', value: "it's $x `n" }]
  expect(powerShell(request({ method: 'POST', body: "it’s 中文\n'q'", headers: all }))).toBe(
    ["Invoke-WebRequest -SkipHeaderValidation -Uri 'https://shop.localhost/api?a=1' `", "  -Method 'POST' `", '  -Headers @{', "    'Cookie' = 'sid=1; b=2'", "    'X-A' = 'it''s $x `n'", '  } `', "  -Body ([Text.Encoding]::UTF8.GetBytes('it’’s 中文\n''q'''))"].join('\n'),
  )
  expect(powerShell(request({ method: 'POST', body: 'a=1' }))).toBe("Invoke-WebRequest -SkipHeaderValidation -Uri 'https://shop.localhost/api?a=1' `\n  -Method 'POST' `\n  -Body 'a=1'")
})

it('有中文的內容從 stdin 送給 curl，cmd 的反斜線只有在引號前面才多寫一次', () => {
  expect(curl(request({ method: 'POST', body: "蘋果's" }))).toBe("printf '%s' '蘋果'\\''s' | curl 'https://shop.localhost/api?a=1' \\\n  -k \\\n  --data-binary @-")
  expect(curlCmd(request({ method: 'POST', body: 'C:\\a "b\\" \\' }))).toContain('--data-raw ^"C:^\\a ^\\^"b^\\^\\^\\^" ^\\^\\^"')
  expect(curl(request({ body: 'a\r\nb!' }))).toContain("--data-raw $'a\\x0d\\nb\\x21'") // 直接貼上的話，\r 會變成按 Enter
})
