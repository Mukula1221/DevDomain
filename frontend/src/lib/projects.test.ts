import { describe, expect, it } from 'vitest'
import { catchUp, fresh } from './draft'
import { api, project, web } from './fixtures'
import { editable, followProject } from './projects'
import type { ProjectServer } from './types'

const remote = { ...web, remote: 'https://test.example.com' }

/** 改到一半，存好的內容變成 after 之後，草稿剩下什麼。 */
function typing(edit: Partial<ReturnType<typeof editable>>, after: ProjectServer[]) {
  const saved = editable(project({ servers: [remote, api] }))
  const busy = { ...fresh(saved), draft: { ...saved, ...edit } }
  return catchUp(busy, { ...saved, servers: after }, followProject).draft
}

describe('專案的設定改到一半', () => {
  const away = { ...remote, away: true }

  it('從「更多操作」改用別台主機，儲存時不會改回去', () => {
    const draft = typing({ name: 'store' }, [away, api])
    expect([draft.name, draft.servers[0]!.away]).toEqual(['store', true])
  })

  it('正在改的是同一個伺服器時，填到一半的指令留著', () => {
    const [first] = typing({ servers: [{ ...remote, command: 'npm start' }, api] }, [away, api]).servers
    expect([first!.command, first!.away]).toEqual(['npm start', true])
  })

  it('別的地方移除或新增伺服器時，草稿也跟著', () => {
    const edit = { servers: [{ ...remote, command: 'npm start' }, api] }
    expect(typing(edit, [remote]).servers.map((s) => [s.path, s.command])).toEqual([['web', 'npm start']])
    expect(typing(edit, [remote, api, { ...api, path: 'jobs' }]).servers.map((s) => s.path)).toEqual(['web', 'api', 'jobs'])
  })
})
