import { expect, it } from 'vitest'
import { app, settings } from './fixtures'
import { sendable } from './settings'
import { keptText, settingPath, lowDisk, onComputer } from './storage'
import type { AppState, Disk } from './types'

const state = (here: Disk, computer?: Disk, diskWarn = '5GB') => {
  const base = app([])
  return { ...base, disk: here, host: { ...base.host, state: { ...base.host.state!, disk: computer } }, config: { ...base.config!, settings: { ...settings, diskWarn } } } as AppState
}
const disk = (free: number, name = '') => ({ name, free, total: 500e9 })

it('留多久點了會到那個設定', () => {
  expect((['logs', 'messages', 'servers', 'mail'] as const).map(settingPath)).toEqual(['/settings/advanced?setting=logKeep', '/settings/advanced?setting=logKeep', '/settings/advanced?setting=logRuns', '/mail/settings?setting=mailKeep'])
})

it('先說這台電腦的磁碟快滿，問不到的和設定不提醒的不說', () => {
  expect(lowDisk(state(disk(6e9), disk(6e9, 'C:')))).toBeUndefined()
  expect(lowDisk(state(disk(1e9), disk(3e9, 'C:')))).toEqual({ disk: disk(3e9, 'C:'), computer: true })
  expect(lowDisk(state(disk(1e9)))?.computer).toBe(false)
  expect(lowDisk(state({ name: '', free: 0, total: 0 }))).toBeUndefined()
  expect(lowDisk(state(disk(1e9), disk(1e9), '0'))).toBeUndefined()
})

it('每一種寫出現在留多久，不限制的寫不刪除', () => {
  expect([keptText('logs', settings, 5), keptText('servers', settings, 5), keptText('captures', { ...settings, inspectHold: '7d' }, 5), keptText('stats', settings, 5)]).toEqual(['保留 3 份舊檔案', '各保留 5 次', '保留 7 天', '保留 30 天'])
  const all = { ...settings, logKeep: 0, eventKeep: 0, historyKeep: 0, benchKeep: 0, mailKeep: 0, inspectHold: '' }
  for (const kind of ['captures', 'logs', 'messages', 'servers', 'mail', 'events', 'history', 'bench'] as const) expect(keptText(kind, all, -1)).toBe('不刪除')
})

it('信件放在執行收信的那一邊', () => {
  const base = state(disk(1))
  const by = (by: 'host' | 'here') => onComputer('mail', { ...base, edge: { ...base.edge, by } } as AppState)
  expect([by('host'), by('here'), onComputer('servers', base), onComputer('logs', base)]).toEqual([true, false, true, false])
})

it('清空的數字不會變成不刪除', () => {
  expect(sendable({ logKeep: NaN, historyKeep: 0, benchKeep: 10, inspectHold: '' })).toEqual({ logKeep: -1, historyKeep: 0, benchKeep: 10, inspectHold: '' })
})
