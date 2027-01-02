import { crateKey, dotted, splitEngine, whereIs } from './crates'
import type { Item, Items, Status } from './items'
import { t } from './lang'
import { localPorts } from './sites'
import type { Crate, Need, ProjectGroup, StackState } from './types'

/** 用同一個 compose 檔開的 container。 */
export interface Bundle {
  key: string
  /** 記住有沒有收合用的，短一點，裡面沒有逗號。 */
  id: string
  /** 網址裡怎麼寫是這一塊，不屬於 compose 的是空白。 */
  find: string
  title: string
  /** compose 檔的位置，不屬於 compose 的是空白。 */
  file: string
  /** 整組操作要用的。不知道檔案在哪裡時不能整組操作。 */
  whole?: Need
  crates: Crate[]
  /** 從檔案建立的。container 刪掉之後還在，可以再建立一次。 */
  stack?: StackState
}

/** 不屬於 compose 的放在最後一塊。 */
export function bundlesOf(crates: Crate[], stacks: StackState[] = []): Bundle[] {
  const found = new Map<string, Bundle>()
  for (const c of crates.toSorted((a, b) => a.name.localeCompare(b.name))) {
    const { engine, file, project } = c
    const key = project ? [engine, project, firstFile(c)].join('\n') : engine
    const bundle = found.get(key) ?? { key, id: [engine, project].join(':'), find: project && crateKey({ engine, name: '', file, project }), title: dotted(project || t('單獨的 container'), whereIs(engine)), file, crates: [], ...(project && file && { whole: { engine, name: '', file, project, service: '' } }) }
    bundle.crates.push(c)
    if (c.own) delete bundle.whole // 裡面有 DevDomain 自己，不能整組操作
    found.set(key, bundle)
  }
  for (const stack of stacks) {
    const { engine, name, file, source } = stack
    const whole: Need = { engine, name: '', file, project: name, service: '' }
    const old = [...found.values()].find((b) => b.whole && sameNeed(b.whole, whole))
    if (old) Object.assign(old, { stack, file: source })
    else found.set(`stack ${stack.id}`, { key: `stack ${stack.id}`, id: [engine, name].join(':'), find: crateKey(whole), title: dotted(name, whereIs(engine)), file: source, whole, crates: [], stack })
  }
  const loose = (b: Bundle) => Number(!b.whole && !b.crates[0]?.project)
  return [...found.values()].toSorted((a, b) => loose(a) - loose(b) || a.title.localeCompare(b.title))
}

/** 網址說的是哪一個。0.27.0 以前的事件，整個 compose 的後面沒有斜線。 */
export function locate(all: Bundle[], find: string): { bundle: Bundle; crate?: Crate } | undefined {
  const whole = (key: string) => all.find((b) => b.find === key)
  const inside = () => {
    for (const bundle of all) {
      const crate = bundle.crates.find((c) => crateKey(c) === find)
      if (crate) return { bundle, crate }
    }
    return undefined
  }
  const exact = whole(find)
  if (exact) return { bundle: exact }
  const old = whole(`${find}/`)
  return inside() ?? (old && { bundle: old })
}

/** 使用者寫的說明。 */
export const noteFor = (notes: (Need & { note: string })[] = [], need: Need | undefined): string => (need && notes.find((n) => sameNeed(n, need))?.note) ?? ''

export type CrateFilter = 'all' | 'on' | 'off'

const has = (words: string, c: Crate) => [c.name, c.image, c.project, c.service, ...c.ports.map((p) => `:${p}`)].join(' ').toLowerCase().includes(words)

/** 只留符合的 container，一個都沒有的整塊不列。 */
export function bundlesWith(all: Bundle[], query: string, only: CrateFilter): Bundle[] {
  const words = query.trim().toLowerCase()
  return all
    .map((b) => ({ ...b, crates: b.crates.filter((c) => has(words, c) && (only === 'all' || (only === 'off') === (c.state === 'stopped'))) }))
    .filter((b, i) => b.crates.length > 0 || (all[i]!.crates.length === 0 && b.title.toLowerCase().includes(words) && only !== 'on'))
}

/** 按了某一塊的收合或打開之後，收著的有哪些。已經不在的順便拿掉，記的東西才不會越來越多。 */
export const afterFold = (all: Bundle[], folded: string[], id: string, on: boolean): string[] => all.filter((b) => (b.id === id ? on : folded.includes(b.id))).map((b) => b.id)

/** 整塊合起來怎麼說。up 是有開著的可以停，down 是有停著的可以開。 */
export function bundleState(crates: Crate[]): Status & { up: boolean; down: boolean } {
  const on = crates.filter((c) => c.state !== 'stopped')
  const off = crates.filter((c) => c.state === 'stopped' && !(c.finished && on.length > 0)) // 跑完就結束的，其他的開著時不算沒開
  const flags = { up: on.length > 0, down: off.length > 0 }
  if (on.some((c) => c.state === 'starting')) return { tone: 'moving', text: t('啟動中'), ...flags }
  if (on.some((c) => c.state === 'unhealthy')) return { tone: 'bad', text: t('健康檢查未通過'), ...flags }
  if (on.length === 0) return { tone: 'off', text: t('未執行'), ...flags }
  return { tone: 'on', text: off.length > 0 ? t('{n}個在執行', on.length) : t('執行中'), ...flags }
}

/** 同一個位置的寫法換成一樣的，只用來比對。C:\work 在 WSL 裡是 /mnt/c/work，\\wsl.localhost\Ubuntu\home 是 /home。 */
function plain(engine: string, path: string): string {
  const [, distro] = splitEngine(engine)
  const slashed = path.replaceAll('\\', '/').toLowerCase()
  if (!distro) return slashed
  return slashed.replace(/^\/\/wsl(\.localhost|\$)\/[^/]+/, '').replace(/^([a-z]):\//, '/mnt/$1/')
}

/** 開很多個檔案時只看第一個，compose 也是用它的資料夾。有沒有一起讀 override 檔，都是同一個專案。 */
const firstFile = ({ engine, file }: Pick<Need, 'engine' | 'file'>) => plain(engine, file.split(',')[0]!)

/** 是不是同一項。整個 compose 檔時比檔案，專案名稱可能沒有寫。 */
export const sameNeed = (a: Need, b: Need): boolean =>
  a.engine === b.engine && a.name === b.name && (a.name !== '' || (firstFile(a) === firstFile(b) && (a.project === '' || b.project === '' || a.project === b.project)))

/** 是同一項，或一個是整個 compose、另一個在裡面。 */
export function overlaps(a: Need, b: Need): boolean {
  const [whole, one] = a.name === '' ? [a, b] : [b, a]
  return sameNeed(a, b) || (whole.name === '' && one.file !== '' && sameNeed(whole, { ...one, name: '' }))
}

/** 有選這一項的群組。 */
export const groupsWith = (need: Need, groups: ProjectGroup[]): ProjectGroup[] => groups.filter((g) => g.containers.some((c) => sameNeed(c, need)))

/** 啟動時會用到這一項的群組，整個 compose 在群組裡也算。 */
export const groupsUsing = (need: Need, groups: ProjectGroup[]): ProjectGroup[] => groups.filter((g) => g.containers.some((c) => overlaps(c, need)))

/** 只留要存的欄位。 */
export const needOf = ({ engine, name, file, project, service }: Need): Need => ({ engine, name, file, project, service })

/** 接到這個 container 的網域，自己新增的在前面。 */
export const domainsOf = (c: Crate, { own, boxes }: Pick<Items, 'own' | 'boxes'>): Item[] => [
  ...own.filter((i) => localPorts(i.site!).some((p) => c.ports.includes(p))),
  ...boxes.filter(({ container }) => container!.domain && container!.name === c.name && container!.engine === c.engine),
]

/** 搜尋得到的。boxes 是左邊的清單上已經有的，不用再列。 */
export const crateMatches = (crates: Crate[], boxes: Item[], words: string): Crate[] =>
  words === '' ? [] : crates.filter((c) => has(words, c) && !boxes.some(({ container }) => container!.name === c.name && container!.engine === c.engine))

/** 幫它建立網域時的名稱，跟自動的一樣。 */
export const domainFor = ({ name, project, service }: Crate): string =>
  [...(project && service ? [service, project] : [name]), 'localhost'].map((part) => part.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '')).join('.')
