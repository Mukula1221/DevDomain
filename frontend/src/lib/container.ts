import type { OS } from './browser'

// 只用 docker run 開的時候，電腦上沒有 DevDomain 的資料夾，不能叫使用者執行 devdomain 指令。

// 不能寫 localhost。WSL 是 mirrored 網路模式時，PowerShell 會先試 ::1，等 21 秒才改試 127.0.0.1
const page = (uiPort: number) => `http://127.0.0.1:${uiPort}`

/** 把這台電腦接上來。會裝上同一版，沿用原本的設定。 */
export const connectCommand = (os: OS, uiPort: number) => (os === 'windows' ? `irm ${page(uiPort)}/connect.ps1 | iex` : `curl -fsSL ${page(uiPort)}/connect.sh | sh`)

const inLinux = '/usr/local/share/ca-certificates/devdomain-root.crt'

export function trustCommand(os: OS, uiPort: number): string {
  const cert = `${page(uiPort)}/api/cert/root.crt`
  if (os === 'windows') return `irm ${cert} -OutFile "$env:TEMP\\devdomain.crt"; certutil -user -addstore Root "$env:TEMP\\devdomain.crt"`
  if (os === 'mac') return `curl -fsS ${cert} -o /tmp/devdomain.crt && security add-trusted-cert -r trustRoot -k ~/Library/Keychains/login.keychain-db /tmp/devdomain.crt`
  return `curl -fsS ${cert} | sudo tee ${inLinux} >/dev/null && sudo update-ca-certificates`
}

export function untrustCommand(os: OS, sha1: string): string {
  if (os === 'windows') return `certutil -user -delstore Root ${sha1}`
  if (os === 'mac') return `security delete-certificate -Z ${sha1} ~/Library/Keychains/login.keychain-db`
  return `sudo rm ${inLinux} && sudo update-ca-certificates --fresh`
}
