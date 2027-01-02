import { expect, it } from 'vitest'
import { bundlesOf, bundlesWith, groupsWith } from './bundles'
import { crate, projectGroup, stack, supply } from './fixtures'
import { argsOf, filled, freeName, needOfStack, openersOf, toSave } from './stacks'
import type { StackRead } from './types'

const compose: StackRead = {
  name: 'shop',
  services: [{ name: 'db', image: 'postgres:18', builds: false, profiles: [] }, { name: 'web', image: '', builds: true, profiles: [] }, { name: 'seed', image: 'x', builds: false, profiles: ['tools'] }],
  variables: [{ name: 'DB_PASSWORD', default: '', required: true, set: false }],
}
const dockerfile: StackRead = { name: 'shop-web', envFile: true, dockerfile: { ports: [80, 443], keep: ['/data', '/logs'], stages: ['build', 'prod'], args: [{ name: 'API_URL', default: '', required: false, set: false }] } }

it('從檔案看得出來的先填好，有 profile 的平常不啟動', () => {
  expect(filled('/work/compose.yaml', 'docker', compose)).toMatchObject({ name: 'shop', dockerfile: false, services: ['db', 'web'], ports: '', envFile: false })
  expect(filled('/work/Dockerfile', 'podman', dockerfile)).toMatchObject({ name: 'shop-web', engine: 'podman', dockerfile: true, ports: '80, 443', keep: '/data\n/logs', envFile: true })
  expect([argsOf(compose), argsOf(dockerfile)].map((all) => all.map((a) => a.name))).toEqual([['DB_PASSWORD'], ['API_URL']])
})

it('選的跟平常一樣時不寫，之後檔案多了服務才會一起啟動', () => {
  const now = filled('/work/compose.yaml', 'docker', compose)
  expect(toSave({ ...now, services: ['web', 'db'] }, compose).services).toEqual([])
  expect(toSave({ ...now, services: ['db'] }, compose).services).toEqual(['db'])
})

it('同一個檔案要另外新增一組時，先取一個沒有人用的名稱', () => {
  const taken = { stacks: [stack('shop'), stack('shop-2', { engine: 'docker@Debian' })], containers: [crate('x', { project: 'shop-3' }), crate('blog')] }
  const name = (first: string, engine = 'docker') => freeName(first, engine, taken)
  expect([name('shop'), name('shop-3'), name('auth'), name('blog'), name('shop-2', 'docker@Debian')]).toEqual(['shop-2', 'shop-3-2', 'auth', 'blog-2', 'shop-2-2'])
})

it('docker 和 podman 都有時只列第一個，WSL 裡的另外列', () => {
  expect(openersOf(['docker', 'podman', 'docker@Ubuntu', 'podman@Ubuntu', 'podman@Debian'])).toEqual(['docker', 'docker@Ubuntu', 'podman@Debian'])
})

it('還沒建立的也有一塊，建立過的跟 container 合成同一塊，寫的是使用者選的檔案', () => {
  const [web, api] = [stack('shop-web'), stack('shop-api')]
  const all = bundlesOf([crate('shop-web', { file: web.file, project: 'shop-web', service: 'app' }), crate('redis')], [web, api])
  expect(all.map((b) => [b.title, b.file, b.crates.length, b.stack?.id])).toEqual([
    ['shop-api', '/work/shop-api/Dockerfile', 0, 't-shop-api'],
    ['shop-web', '/work/shop-web/Dockerfile', 1, 't-shop-web'],
    ['單獨的 container', '', 1, undefined],
  ])
  const names = (query: string, only: 'all' | 'on' | 'off') => bundlesWith(all, query, only).map((b) => b.title)
  expect([names('', 'on'), names('', 'off'), names('api', 'all')]).toEqual([['shop-web', '單獨的 container'], ['shop-api'], ['shop-api']])
  expect(groupsWith(all[1]!.whole!, [projectGroup('網站', {}, { containers: [{ ...supply('', 'running', 1), ...needOfStack(web) }] })])).toHaveLength(1)
})
