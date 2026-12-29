import { t } from './lang'
/** 一種 AI 工具要怎麼接上 DevDomain。有 text 的是要複製的，有 link 的按一下就好。 */
export interface Connection {
  tool: string
  text?: string
  link?: string
  note?: string
}

export function connections(uiPort: number): Connection[] {
  // 不用 localhost。用 WSL 的電腦連 IPv6 的 localhost 可能要等 21 秒逾時，.NET 寫的工具每次都會等
  const url = `http://127.0.0.1:${uiPort}/mcp`
  return [
    { tool: 'Claude Code', text: `claude mcp add --transport http --scope user devdomain ${url}` },
    { tool: 'Codex', text: `codex mcp add devdomain --url ${url}` },
    { tool: 'VS Code', link: `vscode:mcp/install?${encodeURIComponent(JSON.stringify({ name: 'devdomain', type: 'http', url }))}` },
    { tool: t('其他工具'), text: url, note: t('新增 HTTP 的 MCP server，網址填：') },
  ]
}
