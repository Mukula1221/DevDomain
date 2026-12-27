/** 現在在哪一頁，還有離開之前要不要先問。不碰 React，測試才不用真的瀏覽器。 */

const here = () => ({ path: location.pathname, search: location.search })

// 每一頁都在瀏覽器的紀錄裡記著是第幾頁。按上一頁時網址會先換掉，要知道退回幾步才回得來
const indexOf = (state: unknown): number | undefined => (state as { at?: number } | null)?.at

let place = here()
let at = indexOf(history.state) ?? 0
history.replaceState({ at }, '')

const listeners = new Set<() => void>()
const unsaved = new Set<symbol>()
let ask: (leave: () => void) => void = (leave) => leave()
let own: 'return' | 'leave' | null = null // 這次換頁是我們自己叫瀏覽器做的

/** 畫面上是哪一頁。使用者還沒答應離開時，跟網址列可能不一樣，不能直接讀 location。 */
export const current = () => place

export function subscribe(fn: () => void) {
  listeners.add(fn)
  return () => void listeners.delete(fn)
}

/** 有還沒存的修改時要怎麼問。使用者答應了就呼叫 leave。 */
export function onAsk(fn: (leave: () => void) => void) {
  ask = fn
}

/** 這裡有還沒存的修改。存好或放棄之後呼叫回傳的函式。 */
export function hold() {
  const me = Symbol()
  unsaved.add(me)
  return () => void unsaved.delete(me)
}

function arrive(next: number) {
  at = next
  place = here()
  for (const fn of listeners) fn()
}

export function navigate(to: string) {
  const go = () => {
    history.pushState({ at: at + 1 }, '', to)
    arrive(at + 1)
    window.scrollTo(0, 0)
  }
  if (unsaved.size > 0) ask(go)
  else go()
}

window.addEventListener('popstate', () => {
  const why = own
  own = null
  if (why === 'return') return
  const known = indexOf(history.state)
  if (location.pathname === place.path && location.search === place.search) {
    // 只是跳到頁面裡的某一段，例如「跳到內容」
    if (known === undefined) history.replaceState({ at: ++at }, '')
    else at = known
    return
  }
  const next = known ?? at - 1
  const steps = next - at
  if (why === 'leave' || unsaved.size === 0 || steps === 0) return arrive(next)
  own = 'return'
  history.go(-steps)
  ask(() => {
    own = 'leave'
    history.go(steps)
  })
})
