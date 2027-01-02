/** 看得到的範圍。自己會捲的那一塊，超出去的看不到。 */
export function seen(el: Element): { top: number; bottom: number } {
  const page = el.closest('main, dialog, [data-scrolls]')?.getBoundingClientRect()
  return { top: Math.max(0, page?.top ?? 0), bottom: Math.min(window.innerHeight, page?.bottom ?? Infinity) }
}

/** 要捲多少才看得到，已經看得到是 0。比看得到的範圍還高時，先看到上面。 */
export function toSee(box: { top: number; bottom: number }, { top, bottom }: { top: number; bottom: number }): number {
  if (box.top < top) return box.top - top
  return Math.max(0, Math.min(box.bottom - bottom, box.top - top))
}

/** 放游標。不讓瀏覽器自己捲，它會照 scroll-padding 在下面留空間，明明看得到也把頁面捲走。
 * whole 是要整個看得到的，有一部分看不到時，只捲到看得到為止。 */
export function focusStill(at: HTMLElement | null | undefined, whole: Element | null | undefined = at) {
  at?.focus({ preventScroll: true })
  if (!whole) return
  const more = () => toSee(whole.getBoundingClientRect(), seen(whole))
  const hidden = () => Math.abs(more()) >= 1 // 位置有小數，差不到 1px 的不算
  const inside = whole.closest('[data-scrolls]')
  if (inside && hidden()) inside.scrollTop += more() // 先只捲那一塊，用 scrollIntoView 會連外面的頁面一起捲
  if (hidden()) whole.scrollIntoView({ block: 'nearest' })
}
