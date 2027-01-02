import type { LogPage } from './api'
import { poll } from './poll'

const EVERY = 1000

/** 每一列有固定的編號，越新的越大。前面加了新的，舊的列才不會整個重做，正在選取的文字也不會不見。 */
export type Row<T> = T & { id: number }

export interface Page<T> {
  /** 新的在前面。 */
  rows: Row<T>[]
  /** 符合條件的總共有幾筆，rows 只有新的那些。 */
  total: number
  /** total 沒有算完，實際上更多。 */
  more?: boolean
  /** 這兩項只有記下的內容才有，見 LogPage。 */
  older?: number
  stopped?: string
}

interface LiveOptions {
  /** 最多留幾列。 */
  keep?: number
  /** 每次都給整份的，因為舊的也會變。 */
  whole?: boolean
}

/** 持續接著往下讀的記錄。有人在看的時候才問。 */
export class Live<T> {
  #page: Page<T> | null = null
  #cursor = ''
  #nextId = 1
  #watchers = new Set<() => void>()
  #stop = () => {}
  #turn = 0 // 換了一輪之後，上一輪還在讀的就不算，不然同一段會加兩次
  #read: (cursor: string) => Promise<LogPage<T>>
  #keep: number
  #whole: boolean

  constructor(read: (cursor: string) => Promise<LogPage<T>>, { keep = 500, whole = false }: LiveOptions = {}) {
    this.#read = read
    this.#keep = keep
    this.#whole = whole
  }

  /** 還沒讀到之前是 null。 */
  page = () => this.#page

  subscribe = (fn: () => void) => {
    this.#watchers.add(fn)
    if (this.#watchers.size === 1) this.#start()
    return () => {
      this.#watchers.delete(fn)
      if (this.#watchers.size === 0) this.#stop()
    }
  }

  /** 清除之後從頭再讀一次。讀好之前畫面先留著原本的。 */
  restart() {
    this.#cursor = ''
    if (this.#watchers.size > 0) this.#start()
  }

  #start() {
    this.#stop()
    this.#turn++
    this.#stop = poll(this.#next)
  }

  #next = async () => {
    const turn = this.#turn
    const first = this.#cursor === ''
    try {
      const { entries, matched = 0, next, older, more, stopped } = await this.#read(this.#cursor)
      if (turn !== this.#turn) return 0
      this.#cursor = next
      if (this.#whole) {
        if (entries) this.#show({ rows: entries.map((e, id) => ({ ...e, id })), total: entries.length, older, more, stopped })
        else if (this.#page && this.#page.stopped !== stopped) this.#show({ ...this.#page, stopped })
        return EVERY
      }
      const old = first || !this.#page ? { rows: [], total: 0, more } : this.#page
      if (first || entries.length > 0) this.#show({ rows: [...entries.map((e) => ({ ...e, id: this.#nextId++ })).toReversed(), ...old.rows].slice(0, this.#keep), total: old.total + matched, more: old.more })
    } catch {
      // 斷線時畫面上方會說明，這裡繼續試就好
    }
    return EVERY
  }

  #show(page: Page<T>) {
    this.#page = page
    for (const fn of this.#watchers) fn()
  }
}
