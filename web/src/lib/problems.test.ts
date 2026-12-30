import { expect, it } from 'vitest'
import { worthSaying } from './problems'

it('一打開就有的問題先不標，改了之後變成別的才標', () => {
  const first = { name: '請填寫名稱', port: 'port 必須介於 1 到 65535' }
  expect(worthSaying(first, first)).toEqual({})
  expect(worthSaying({ ...first, name: '名稱已使用' }, first)).toEqual({ name: '名稱已使用' })
  expect(worthSaying({ port: first.port, idle: '最多 24h' }, first)).toEqual({ idle: '最多 24h' })
  expect(worthSaying({}, first)).toEqual({}) // 改好了就消失
})

it('先填好的名稱已經有人用，不用等使用者改', () => {
  const first = { name: '名稱已使用', 'values.DB': '請填寫' }
  expect(worthSaying(first, first, ['name'])).toEqual({ name: '名稱已使用' })
})
