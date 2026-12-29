import { api, type LogPage } from './api'
import { poll } from './poll'

const KEEP = 1000
const EVERY = 1000

/** 每一列有固定的編號，越新的越大。前面加了新的，舊的列才不會整個重做，正在選取的文字也不會不見。 */
export type Row<T> = T & { id: number }

/** 持續接著往下讀的記錄，新的在前面。整個畫面共用一份，有人在看的時候才問。 */
export class Live<T> {
  #rows: Row<T>[] | null = null
  #cursor = ''
  #nextId = 1
  #watchers = new Set<() => void>()
  #stop = () => {}
  #turn = 0 // 換了一輪之後，上一輪還在讀的就不算，不然同一段會加兩次
  #read: (cursor: string) => Promise<LogPage<T>>
  #whole: boolean

  /** whole 是每次都給整份的，因為舊的也會變。 */
  constructor(read: (cursor: string) => Promise<LogPage<T>>, whole = false) {
    this.#read = read
    this.#whole = whole
  }

  /** 還沒讀到之前是 null。 */
  get = () => this.#rows

  subscribe = (fn: () => void) => {
    this.#watchers.add(fn)
    if (this.#watchers.size === 1) {
      this.#turn++
      this.#stop = poll(this.#next)
    }
    return () => {
      this.#watchers.delete(fn)
      if (this.#watchers.size === 0) this.#stop()
    }
  }

  /** 記錄檔清空之後重新讀。 */
  restart() {
    this.#turn++
    this.#cursor = ''
    this.#show([])
  }

  #next = async () => {
    const turn = this.#turn
    try {
      const page = await this.#read(this.#cursor)
      if (turn !== this.#turn) return 0
      this.#cursor = page.next
      if (this.#whole) {
        if (page.entries) this.#show(page.entries.map((e, id) => ({ ...e, id })))
      } else if (page.entries.length > 0 || !this.#rows) this.#show([...page.entries.map((e) => ({ ...e, id: this.#nextId++ })).toReversed(), ...(this.#rows ?? [])].slice(0, KEEP))
    } catch {
      // 斷線時畫面上方會說明，這裡繼續試就好
    }
    return EVERY
  }

  #show(rows: Row<T>[]) {
    this.#rows = rows
    for (const fn of this.#watchers) fn()
  }
}

export const requests = new Live(api.logs)
export const messages = new Live(api.messages)
export const events = new Live(api.events)
export const captures = new Live(api.captures, true)
