import { describe, expect, it } from 'vitest'
import { api, copy, project, projectGroup, started, supply, waiting, web } from './fixtures'
import { chosenTo, groupState, groupStatus, joined, membersOf, move, needsIn, rowsOf, savedOf, statesOf, type StepRow, stepsOf, summary, suppliesTo, withInside, withNeed } from './project-groups'

const shop = project({ id: 'x', name: 'shop' })
const auth = project({ id: 'y', name: 'auth', servers: [{ ...web, path: '.' }] })
const blog = project({ id: 'z', name: 'blog', servers: [web] })
const all = [shop, auth, blog]
const group = projectGroup('網站', { y: { '.': 1 }, x: { api: 2, web: 3 } })
// 順序的測試只看是誰，稱呼另外測
  const draw = (rows: StepRow[]) => plain(stepsOf(rows).map((step) => step.map((r) => r.title).join('、')).join(' → '))

/** 順序的測試只看是誰，稱呼另外測。 */
const plain = (text: string) => text.replace(/專案（([^（）]*)）/g, '$1')

describe('專案群組', () => {
  it('一行寫出順序，同一步的用頓號分開', () => {
    expect(plain(summary(group, all))).toBe('auth → shop 的 api → shop 的 web')
    expect(plain(summary(projectGroup('後台', { y: { '.': 1 }, z: { web: 1 }, x: { web: 2, api: 2 } }), all))).toBe('auth、blog → shop 的 web、shop 的 api')
  })

  it('之後多出來的伺服器，跟著同一個專案最後的那一步', () => {
    const more = { ...shop, servers: [web, api, { ...api, path: 'worker', label: 'worker' }] }
    expect(plain(summary(group, [more, auth]))).toBe('auth → shop 的 api → shop 的 web、shop 的 worker')
  })

  it('已經不在清單上的專案不列', () => {
    expect(plain(summary(group, [auth]))).toBe('auth')
  })

  it('可以往前、往後移，最後一步再往後會多一步，空的步驟拿掉', () => {
    const rows = rowsOf(group, all)
    const at = (title: string, from = rows) => from.findIndex((r) => r.title === `專案（${title}）`)
    expect(draw(move(rows, at('shop 的 web'), 2))).toBe('auth → shop 的 web、shop 的 api')
    expect(draw(move(rows, at('auth'), 2))).toBe('auth、shop 的 api → shop 的 web')
    expect(draw(move(rows, at('auth'), 4))).toBe('shop 的 api → shop 的 web → auth')
    expect(draw(move(rows, at('auth'), 0))).toBe('auth → shop 的 api → shop 的 web') // 已經在最前面
    const same = rowsOf(projectGroup('', { y: { '.': 1 }, z: { web: 1 } }), all)
    expect(draw(move(same, at('blog', same), 2))).toBe('auth → blog')
    expect(membersOf(move(same, at('blog', same), 2))).toEqual([{ project: 'y', steps: { '.': 1 } }, { project: 'z', steps: { web: 2 } }])
  })

  it('數得出幾個在執行、幾個在等，還有沒有可以啟動的', () => {
    const up = { ...auth, copies: [started(copy('main', {}), '.')] }
    const half = { ...shop, copies: [waiting(started(copy('main', {}), 'api'), 'web', { for: 'api' })] }
    expect(groupState(group, [half, up])).toEqual({ running: 2, waiting: 1, failed: 0, moving: false, missing: false })
    expect(groupState(group, [{ ...shop, missing: ['web', 'api'] }, up])).toEqual({ running: 1, waiting: 0, failed: 0, moving: false, missing: true })
    const starting = { ...shop, copies: [started(copy('main', {}), 'api', 'starting')], missing: ['web'] }
    expect(groupState(group, [starting, auth])).toEqual({ running: 0, waiting: 0, failed: 0, moving: true, missing: true })
  })

  it('一個成功、一個失敗、一個在等，分得出來。有一個失敗，整個群組就是失敗', () => {
    const failure = { job: 'j', copy: 'main', title: '主資料夾', path: 'api', ran: false, code: 1, lines: [], log: true, fix: '' as const }
    const up = { ...auth, copies: [started(copy('main', {}), '.')] }
    const half = { ...shop, now: 'main', failures: [failure], copies: [waiting(copy('main', {}), 'web', { for: 'api', stuck: true })] }
    expect(statesOf(group, [half, up]).map((step) => step.map((m) => [m.title, m.tone, m.text]))).toEqual([[['專案（auth）', 'on', '執行中']], [['專案（shop 的 api）', 'bad', '啟動失敗']], [['專案（shop 的 web）', 'moving', '等待中']]])
    expect(groupStatus({ ...group, open: true }, [half, up])).toEqual({ tone: 'bad', text: '1 個啟動失敗' })
    expect(groupStatus({ ...group, open: true }, [auth, up])).toEqual({ tone: 'on', text: '執行中' })
    expect(groupStatus(group, all)).toEqual({ tone: 'off', text: '未執行' })
    const old = { ...shop, now: 'fix-cart', failures: [failure] }
    expect(statesOf(group, [old, up]).flat().filter((m) => m.failure)).toEqual([]) // 別的分支失敗的不算
  })

  it('勾選的加到最後一步，取消的整個拿掉', () => {
    const rows = rowsOf(group, all)
    expect(draw(chosenTo(rows, ['x', 'y', 'z'], all))).toBe('auth → shop 的 api → shop 的 web、blog')
    expect(draw(chosenTo(rows, ['x'], all))).toBe('shop 的 api → shop 的 web')
    expect(draw(chosenTo([], ['y', 'z'], all))).toBe('auth、blog')
    expect(joined(group, blog, all)).toEqual({ id: 'g', name: '網站', note: '', members: [{ project: 'y', steps: { '.': 1 } }, { project: 'x', steps: { web: 3, api: 2 } }, { project: 'z', steps: { web: 3 } }], containers: [] })
  })

  const file = '/work/infra/compose.yaml'
  const infra = supply('', 'running', 1, { file, project: 'infra', title: 'infra' })
  const db = supply('infra-db', 'running', 1, { file, project: 'infra', service: 'db' })
  const cache = supply('cache', 'stopped', 1)
  const mixed = { ...projectGroup('網站', { y: { '.': 2 }, x: { api: 2, web: 3 } }), containers: [infra] }

  it('container 跟專案一起排，存回去的只有要存的欄位', () => {
    const rows = rowsOf(mixed, all)
    expect(draw(rows)).toBe('Container（infra） → auth、shop 的 api → shop 的 web')
    expect(summary({ ...mixed, containers: [{ ...infra, engine: 'docker@Ubuntu' }] }, all)).toContain('Container（infra · WSL Ubuntu）')
    expect(savedOf(move(rows, 0, 4)).containers).toEqual([{ engine: 'docker', name: '', file, project: 'infra', service: '', step: 3 }])
    expect(joined(mixed, blog, all).containers).toHaveLength(1)
  })

  it('勾選的 container 排在最前面自己一步，後來勾選的專案不會跟它擠在同一步', () => {
    const rows = rowsOf(group, all)
    const one = suppliesTo(rows, [cache])
    expect(draw(one)).toBe('Container（cache） → auth → shop 的 api → shop 的 web')
    expect(draw(suppliesTo(one, [cache, infra]))).toBe('Container（cache）、Container（infra） → auth → shop 的 api → shop 的 web')
    expect(draw(suppliesTo(one, []))).toBe('auth → shop 的 api → shop 的 web')
    expect(draw(chosenTo(suppliesTo([], [cache]), ['z'], all))).toBe('Container（cache） → blog')
    expect(draw(chosenTo(one, [], all))).toBe('Container（cache）')
  })

  it('專案和 container 常常同名，要寫出是哪一種', () => {
    expect(rowsOf(mixed, all).map((r) => r.title)).toEqual(['Container（infra）', '專案（auth）', '專案（shop 的 web）', '專案（shop 的 api）'])
  })

  it('在 compose 裡面勾選：拿掉一個變成選其他的，勾到全滿變成選整個', () => {
    const web = { ...db, name: 'infra-web', service: 'web' }
    const names = (list: { name: string }[]) => list.map((n) => n.name)
    expect(names(withInside([infra], infra, [db, web], db, false))).toEqual(['infra-web'])
    expect(names(withInside([], infra, [db, web], db, true))).toEqual(['infra-db'])
    expect(names(withInside([db], infra, [db, web], web, true))).toEqual([''])
    expect(names(withInside([db, cache], infra, [db, web], db, false))).toEqual(['cache'])
    expect(names(withInside([], infra, [db], db, true))).toEqual(['']) // 只有一個也一樣
  })

  it('整個 compose 和裡面的其中一個不能同時選', () => {
    expect(withNeed([infra], db, true)).toEqual([db])
    expect(withNeed([db, cache], infra, true)).toEqual([cache, infra])
    expect(withNeed([infra, cache], infra, false)).toEqual([cache])
    expect(needsIn(rowsOf(mixed, all)).map((n) => n.project)).toEqual(['infra'])
  })

  it('container 的狀態也算在群組裡', () => {
    const only = (over: object) => ({ ...projectGroup('資料庫', {}), containers: [{ ...infra, ...over }], open: true })
    const see = (over: object) => {
      const [[one]] = statesOf(only(over), all) as unknown as [[{ tone: string; text: string }]]
      const { waiting: queued, failed, moving, missing } = groupState(only(over), all)
      return [one.tone, one.text, groupStatus(only(over), all).text, queued, failed, moving, missing]
    }
    expect(see({})).toEqual(['on', '執行中', '執行中', 0, 0, false, false])
    expect(see({ state: 'stopped' })).toEqual(['off', '未執行', '執行中', 0, 0, false, true])
    expect(see({ state: 'stopped', waiting: true })).toEqual(['moving', '啟動中', '啟動中', 0, 0, true, false])
    expect(see({ state: 'stopped', waiting: true, for: 'auth' })).toEqual(['moving', '等待中', '啟動中', 1, 0, false, false])
    expect(see({ state: 'missing', wrong: 'port is already allocated' })).toEqual(['bad', '啟動失敗', '1 個啟動失敗', 0, 1, false, true])
  })
})
