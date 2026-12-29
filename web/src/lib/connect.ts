import { t } from './lang'
/** 一種 AI 工具要怎麼接上 DevDomain。有 text 的是要複製的，有 link 的按一下就好。 */
export interface Connection {
  tool: string
  text?: string
  link?: string
  note?: string
}

/** 管理畫面有設密碼時，要寫 token。 */
export function connections(uiPort: number, token = ''): Connection[] {
  // 不用 localhost。用 WSL 的電腦連 IPv6 的 localhost 可能要等 21 秒逾時，.NET 寫的工具每次都會等
  const url = `http://127.0.0.1:${uiPort}/mcp`
  const Authorization = `Bearer ${token}`
  return [
    { tool: 'Claude Code', text: `claude mcp add --transport http --scope user devdomain ${url}${token && ` --header "Authorization: ${Authorization}"`}` },
    // Codex 只讀環境變數裡的 token
    { tool: 'Codex', text: `codex mcp add devdomain --url ${url}${token && ' --bearer-token-env-var DEVDOMAIN_TOKEN'}`, ...(token && { note: t('先把環境變數 DEVDOMAIN_TOKEN 設成上面的 token。') }) },
    { tool: 'VS Code', link: `vscode:mcp/install?${encodeURIComponent(JSON.stringify({ name: 'devdomain', type: 'http', url, ...(token && { headers: { Authorization } }) }))}` },
    { tool: t('其他工具'), text: token ? `${url}\nAuthorization: ${Authorization}` : url, note: token ? t('新增 HTTP 的 MCP server，填網址和標頭：') : t('新增 HTTP 的 MCP server，網址填：') },
  ]
}