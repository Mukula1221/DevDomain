import { describe, expect, it } from 'vitest'
import { catchUp, fresh, isDirty, land, rebase, sent } from './draft'

const v = (rev: number, name: string) => ({ rev, name })
const typed = (name: string, from = v(1, 'shop')) => ({ ...fresh(from), draft: { ...from, name } })

describe('草稿', () => {
  it('沒在編輯時跟著更新，正在編輯時先不動', () => {
    expect(catchUp(fresh(v(1, 'shop')), v(2, 'store')).draft).toEqual(v(2, 'store'))
    const busy = catchUp(typed('填到一半'), v(2, 'store'))
    expect([busy.draft, isDirty(busy)]).toEqual([v(1, '填到一半'), true])
    expect(catchUp(typed('填到一半'), v(2, 'shop'), (draft, _, after) => ({ ...draft, rev: after.rev })).draft).toEqual(v(2, '填到一半'))
    const same = fresh(v(1, 'shop'))
    expect(catchUp(same, v(1, 'shop'))).toBe(same) // 沒有變就不用重畫
  })

  it('存好之後換成後端整理過的內容', () => {
    const after = land(catchUp(sent(typed('Shop')), v(2, 'shop')), v(2, 'shop'))
    expect([after.draft, isDirty(after)]).toEqual([v(2, 'shop'), false])
  })

  it('等回應的時候畫面先更新過，存好之後也不能留著舊的版本', () => {
    const early = catchUp(typed('store'), v(2, 'store')) // 還沒收到回應，就先讀到存好的
    const after = land(sent(early), v(2, 'store'))
    expect(after.draft.rev).toBe(2)
  })

  it('改到一半時，別的地方改過的欄位跟著換，正在改的留著', () => {
    const before = { name: 'shop', port: 3000, with: ['a'] }
    expect(rebase({ ...before, name: '填到一半' }, before, { name: 'store', port: 4000, with: ['a', 'b'] })).toEqual({ name: '填到一半', port: 4000, with: ['a', 'b'] })
  })

  it('等的時候又改了別的，不能蓋掉', () => {
    const d = { ...sent(typed('store')), draft: v(1, 'store 2') }
    expect(land(d, v(2, 'store')).draft.name).toBe('store 2')
  })
})
