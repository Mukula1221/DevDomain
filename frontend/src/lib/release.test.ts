import { expect, it } from 'vitest'
import { notesOf } from './release'

it('版本紀錄整理成標題和條列，符號拿掉', () => {
  expect(notesOf('- 可以用 `devdomain upgrade` 更新。\n- 看[說明](https://x.test)。\n\n### 修正\n\n- 不會斷線。')).toEqual([{ items: ['可以用 devdomain upgrade 更新。', '看說明。'] }, { title: '修正' }, { items: ['不會斷線。'] }])
  expect(notesOf('')).toEqual([])
})
