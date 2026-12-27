export type OS = 'windows' | 'mac' | 'linux'

export function currentOS(ua = navigator.userAgent): OS {
  if (/Mac/.test(ua)) return 'mac'
  if (/Windows/.test(ua)) return 'windows'
  return 'linux'
}

/** 從瀏覽器連一次網址。內容讀不到沒關係，只看連不連得上。 */
async function reachable(url: string, ms: number): Promise<boolean> {
  try {
    await fetch(url, { mode: 'no-cors', cache: 'no-store', credentials: 'omit', signal: AbortSignal.timeout(ms) })
    return true
  } catch {
    return false
  }
}

/** 瀏覽器信任根憑證時才連得上。 */
export const browserTrusts = (trustUrl: string) => reachable(trustUrl, 5000)

/** container 連不到開發 server 時，看瀏覽器連不連得到，就能分辨是沒開還是開在 container 連不到的位址。 */
export const browserReaches = (target: string) => reachable(`http://${target}/`, 3000)

export async function copyText(text: string): Promise<boolean> {
  try {
    await navigator.clipboard.writeText(text)
    return true
  } catch {
    return false
  }
}
