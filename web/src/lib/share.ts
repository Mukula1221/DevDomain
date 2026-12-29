import { millisOf } from './captures'
import type { Item } from './items'
import type { AppState, PhoneShare, ShareAddress } from './types'

/** 分享用的編號，跟後端的 SiteKey、ProjectKey 和 ContainerKey 一樣。 */
export const shareKey = (item: Item) => (item.site ? `site:${item.site.id}` : item.container ? `container:${item.container.domain}` : `project:${item.project!.id}`)

/** 正在分享的。背景程式剛更新完還是舊版時，沒有這一項。 */
export const sharesOf = (state: AppState | null, keys: string[]): PhoneShare[] => (state?.host.state?.shares ?? []).filter((s) => keys.includes(s.of))

/** 萬用網域不知道要打開哪一個，不能分享。 */
export const canShare = (item: Item) => !item.site || item.site.domains.some((d) => !d.startsWith('*'))

/** 可以選多久。設定裡填的不在裡面時也列出來。 */
export function durations(usual: string): string[] {
  const all = ['15m', '1h', '4h', '24h']
  return all.some((d) => millisOf(d) === millisOf(usual)) ? all : [...all, usual].sort((a, b) => millisOf(a) - millisOf(b))
}

/** 選單裡要預先選哪一個。寫法不一樣、一樣久的算同一個。 */
export const usualOf = (usual: string) => durations(usual).find((d) => millisOf(d) === millisOf(usual))!

/** 可以選的位址。設定裡指定的排最前面。 */
export const addressesOf = (found: ShareAddress[], chosen: string): ShareAddress[] => (chosen && !found.some((a) => a.ip === chosen) ? [{ ip: chosen, name: '' }, ...found] : found)