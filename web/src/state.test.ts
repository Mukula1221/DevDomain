import { expect, it, vi } from 'vitest'
import { roomIn, type Toast } from './state'

vi.hoisted(() => {
  vi.stubGlobal('window', Object.assign(new EventTarget(), { matchMedia: () => ({ matches: true }) }))
  vi.stubGlobal('location', { pathname: '/', search: '' })
  vi.stubGlobal('history', { state: null, replaceState: () => {} })
})

it('通知太多時先收掉舊的，還在處理的一定留著，才按得到「取消」', () => {
  const tones: Toast['tone'][] = ['busy', 'ok', 'bad', 'ok', 'busy']
  expect(roomIn(tones.map((tone, id) => ({ id, text: '', tone }))).map((x) => x.id)).toEqual([0, 2, 3, 4])
  expect(roomIn([])).toEqual([])
})
