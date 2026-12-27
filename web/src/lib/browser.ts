export type OS = 'windows' | 'mac' | 'linux'

export function currentOS(ua = navigator.userAgent): OS {
  if (/Mac/.test(ua)) return 'mac'
  if (/Windows/.test(ua)) return 'windows'
  return 'linux'
}

/** 瀏覽器信任根憑證時才連得上。內容讀不到沒關係，只看連不連得上。 */
export async function browserTrusts(trustUrl: string): Promise<boolean> {
  try {
    await fetch(trustUrl, { mode: 'no-cors', cache: 'no-store', credentials: 'omit', signal: AbortSignal.timeout(5000) })
    return true
  } catch {
    return false
  }
}

export async function copyText(text: string): Promise<boolean> {
  try {
    await navigator.clipboard.writeText(text)
    return true
  } catch {
    return false
  }
}
