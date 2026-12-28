const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b)

/** 正在改的內容。draft 跟 base 不一樣，就是有修改還沒存。 */
export interface Draft<T> {
  draft: T
  base: T
  /** 上次看到的、存好的內容。 */
  seen: T
}

export const fresh = <T>(saved: T): Draft<T> => ({ draft: saved, base: saved, seen: saved })
export const isDirty = <T>({ draft, base }: Draft<T>) => !same(draft, base)

/** 別的地方改了：這裡沒在編輯就跟著更新，正在編輯就先不動。follow 是正在編輯時，要把哪些新的內容併進草稿。 */
export function catchUp<T>(d: Draft<T>, saved: T, follow: (draft: T, before: T, after: T) => T = (draft) => draft): Draft<T> {
  if (same(saved, d.seen)) return d
  return isDirty(d) ? { draft: follow(d.draft, d.seen, saved), base: saved, seen: saved } : fresh(saved)
}

/** 別的地方改過、這裡沒動過的欄位換成新的，正在改的留著。不然儲存時會把別的地方改的蓋回去。 */
export function rebase<T extends object>(draft: T, before: T, after: T): T {
  const keys = Object.keys(after) as (keyof T)[]
  return Object.fromEntries(keys.map((k) => [k, same(draft[k], before[k]) ? after[k] : draft[k]])) as T
}

/** 送出的已經存好了，等讀到最新的內容。 */
export const sent = <T>(d: Draft<T>): Draft<T> => ({ ...d, base: d.draft })

/** 讀到最新的了，換成後端整理過的。等回應的時候畫面可能已經先更新過，草稿卻還是舊的版本，不換的話下一次會存不進去。 */
export const land = <T>(d: Draft<T>, saved: T): Draft<T> => (isDirty(d) ? d : fresh(saved))
