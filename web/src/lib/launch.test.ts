import { describe, expect, it } from 'vitest'
import { api, project, site, web } from './fixtures'
import { editLaunch, followUp, launchOf, linkOf, noLaunch } from './launch'

const shop = project({ folder: 'C:\\work\\shop', servers: [{ ...web, command: 'npm run dev:fast', env: 'A=1' }, api] })
const own = site('shop', { type: 'project', project: 'x', server: 'web' })
const home = launchOf(linkOf(own, [shop]))

describe('從 DevDomain 啟動', () => {
  it('接到專案的，填的就是那個伺服器現在的設定', () => {
    expect(home).toEqual({ folder: 'C:\\work\\shop\\web', command: 'npm run dev:fast', env: 'A=1', port: 3000 })
    expect(launchOf(linkOf(site('nas'), [shop]))).toEqual(noLaunch)
    expect(launchOf(linkOf(own, undefined))).toEqual(noLaunch) // 背景程式沒開
  })

  it('換成別的資料夾，原本的指令不會帶過去，改回來就恢復', () => {
    const other = editLaunch(home, { folder: 'C:\\work\\shop\\api' }, home)
    expect(other).toEqual({ ...noLaunch, folder: 'C:\\work\\shop\\api' })
    const typed = editLaunch(editLaunch(other, { command: 'dotnet watch' }, home), { folder: 'C:\\work\\shop\\api2' }, home)
    expect([typed.command, typed.folder]).toEqual(['dotnet watch', 'C:\\work\\shop\\api2'])
    expect(editLaunch(typed, { folder: home.folder }, home)).toEqual(home)
  })

  it('還沒接到專案時，先填指令再填資料夾也不會不見', () => {
    const typed = editLaunch(noLaunch, { command: 'go run .' }, noLaunch)
    expect(editLaunch(typed, { folder: '/work' }, noLaunch)).toEqual({ ...noLaunch, folder: '/work', command: 'go run .' })
  })

  it('填到一半時，別的地方改過的欄位跟著換，正在填的留著', () => {
    const before = { site: own, launch: home }
    const draft = { site: own, launch: { ...home, command: 'npm start' } }
    const after = { site: own, launch: { ...home, port: 4000, env: 'B=2' } }
    expect(followUp(draft, before, after).launch).toEqual({ ...home, command: 'npm start', port: 4000, env: 'B=2' })
    const moved = { ...draft, site: { ...own, server: 'api' } } // 已經改接到別的伺服器，不能混在一起
    expect(followUp(moved, before, after).launch).toEqual(draft.launch)
  })
})
