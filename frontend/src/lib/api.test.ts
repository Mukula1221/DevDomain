import { afterEach, expect, it, vi } from 'vitest'
import { api, ApiError, OfflineError } from './api'

afterEach(() => vi.unstubAllGlobals())

const answers = (make: (signal?: AbortSignal) => Promise<Response> | Response) => vi.stubGlobal('fetch', async (_: string, { signal }: RequestInit) => make(signal ?? undefined))
const got = () => api.file('/api/logs/export?format=csv', new AbortController().signal)

it('下載時用後端取的檔名，內容一個字都不變', async () => {
  answers(() => new Response('\ufefftime\r\n', { headers: { 'Content-Disposition': 'attachment; filename="devdomain-requests-20261230-1524.csv"' } }))
  const { name, body } = await got()
  expect(name).toBe('devdomain-requests-20261230-1524.csv')
  expect(new Uint8Array(await body.arrayBuffer())).toEqual(new TextEncoder().encode('\ufefftime\r\n'))
})

it('下載失敗時說得出原因：後端不給、連不到、傳到一半斷掉', async () => {
  answers(() => new Response('{"code":"failed","message":"沒有這個格式"}', { status: 400 }))
  await expect(got()).rejects.toBeInstanceOf(ApiError)
  answers(() => Promise.reject(new TypeError('Failed to fetch')))
  await expect(got()).rejects.toBeInstanceOf(OfflineError)
  answers(() => new Response(new ReadableStream({ start: (c) => (c.enqueue(new Uint8Array(3)), c.error(new TypeError('network error'))) })))
  await expect(got()).rejects.toThrow('下載中斷，請再試一次')
})

it('按「取消」之後不會再等後端', async () => {
  const stop = new AbortController()
  answers((signal) => new Promise((_, fail) => signal!.addEventListener('abort', () => fail(signal!.reason))))
  const waiting = api.file('/api/logs/export', stop.signal)
  stop.abort()
  await expect(waiting).rejects.toThrow()
})

it('後端卡住不回答時，讀狀態不會一直等，當成連不到', async () => {
  const late = new AbortController()
  const limit = vi.spyOn(AbortSignal, 'timeout').mockReturnValue(late.signal)
  answers((signal) => new Promise((_, fail) => signal!.addEventListener('abort', () => fail(signal!.reason))))
  const waiting = api.state()
  late.abort()
  await expect(waiting).rejects.toBeInstanceOf(OfflineError)
  expect(limit).toHaveBeenCalled()
  limit.mockRestore()
})
