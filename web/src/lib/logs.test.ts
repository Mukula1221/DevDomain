import { expect, it } from 'vitest'
import { viewToShow } from './logs'
import type { AppState } from './types'

const state = (projects: number | null) => ({ host: { state: projects === null ? null : { projects: Array(projects).fill({}) } } }) as unknown as AppState

it('上次看 server log，但是現在一個專案都沒有，就改看連線', () => {
  expect(viewToShow('server', state(0))).toBe('requests')
  expect(viewToShow('server', state(null))).toBe('requests') // 背景程式沒開
  expect(viewToShow('server', state(1))).toBe('server')
  expect(viewToShow('server', null)).toBe('server') // 還沒讀到狀態
  expect(viewToShow('messages', state(0))).toBe('messages')
})
