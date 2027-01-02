import { expect, it } from 'vitest'
import { api, project, site, web } from './fixtures'
import { linkOf } from './launch'

it('找得到網域接到哪個專案的哪個伺服器', () => {
  const shop = project()
  const own = site('shop', { type: 'project', project: 'x', server: 'api' })
  expect(linkOf(own, [shop])).toEqual({ project: shop, server: api })
  expect(linkOf(site('nas'), [shop])).toBeUndefined()
  expect(linkOf(own, [project({ servers: [web] })])).toBeUndefined() // 那個伺服器移除了
  expect(linkOf(own, undefined)).toBeUndefined() // 背景程式沒開
})
