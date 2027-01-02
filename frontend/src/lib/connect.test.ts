import { describe, expect, it } from 'vitest'
import { connections } from './connect'

const of = (tool: string, port = 8900) => connections(port).find((c) => c.tool === tool)!

describe('接到 AI 工具', () => {
  it('Claude Code 和 Codex 用指令，所有專案都能用', () => {
    expect(of('Claude Code').text).toBe('claude mcp add --transport http --scope user devdomain http://127.0.0.1:8900/mcp')
    expect(of('Codex').text).toBe('codex mcp add devdomain --url http://127.0.0.1:8900/mcp')
  })

  it('VS Code 用連結', () => {
    const { link } = of('VS Code')
    expect(link).toMatch(/^vscode:mcp\/install\?/)
    expect(JSON.parse(decodeURIComponent(link!.replace(/^.*\?/, '')))).toEqual({ name: 'devdomain', type: 'http', url: 'http://127.0.0.1:8900/mcp' })
  })

  it('換過 port 時，每一種都要跟著變', () => {
    expect(of('其他工具', 9100).text).toBe('http://127.0.0.1:9100/mcp')
    for (const c of connections(9100)) expect(decodeURIComponent(c.text ?? c.link!), c.tool).toContain('http://127.0.0.1:9100/mcp')
  })

  it('有密碼的時候都要帶 token', () => {
    const all = connections(8900, 'dd_x')
    expect(all[0]!.text).toBe('claude mcp add --transport http --scope user devdomain http://127.0.0.1:8900/mcp --header "Authorization: Bearer dd_x"')
    expect(all[1]).toMatchObject({ text: 'codex mcp add devdomain --url http://127.0.0.1:8900/mcp --bearer-token-env-var DEVDOMAIN_TOKEN', note: expect.stringContaining('DEVDOMAIN_TOKEN') })
    expect(JSON.parse(decodeURIComponent(all[2]!.link!.replace(/^.*\?/, '')))).toMatchObject({ headers: { Authorization: 'Bearer dd_x' } })
    expect(all[3]!.text).toContain('Authorization: Bearer dd_x')
  })
})
