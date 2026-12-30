import { needOf } from './bundles'
import { splitEngine, whereIs } from './crates'
import { t } from './lang'
import type { Containers, Need, Stack, StackArg, StackRead, StackState } from './types'

/** 正在做什麼。 */
export const doingText = (doing: StackState['doing']): string => (doing === '' ? '' : { create: t('建立中'), apply: t('套用中'), build: t('建置中'), pull: t('下載中'), renew: t('重新建立中') }[doing])

/** 正在下載 image。第一次建立時，沒有的 image 也會先下載。 */
export const isPulling = ({ doing, pulls }: StackState): boolean => doing === 'pull' || (doing !== 'renew' && pulls.some((p) => !p.ended))

/** 跟 container 標籤上寫的一樣，用來找是哪一塊。 */
export const needOfStack = ({ engine, file, name }: StackState): Need => needOf({ engine, name: '', file, project: name, service: '' })

/** 可以用哪幾個開。同一個地方 docker 和 podman 都有時只列 docker，兩邊看到的常常一樣。 */
export const openersOf = (engines: string[]): string[] =>
  engines.filter((e, i) => (whereIs(e) ? e.startsWith('docker') || !engines.includes(e.replace('podman', 'docker')) : i === 0))

/** 電腦上有好幾個可以選時，寫出是哪一個。 */
export const engineTitle = (engine: string): string => whereIs(engine) || splitEngine(engine)[0]

export const blankStack: Stack = { id: '', name: '', engine: '', file: '', dockerfile: false, values: {}, services: [], context: '', target: '', ports: '', env: '', envFile: false, keep: '' }

/** 沒有寫 profile 的平常就會啟動。 */
export const usual = (read: StackRead): string[] => (read.services ?? []).filter((s) => s.profiles.length === 0).map((s) => s.name)

/** 從檔案看得出來的先填好。 */
export function filled(file: string, engine: string, read: StackRead): Stack {
  const { dockerfile } = read
  return {
    ...blankStack, name: read.name, engine, file, dockerfile: dockerfile !== undefined, services: usual(read),
    ports: dockerfile?.ports.join(', ') ?? '', keep: dockerfile?.keep.join('\n') ?? '', envFile: read.envFile ?? false,
  }
}

/** 沒有人用的名稱。已經有 shop 時是 shop-2。 */
export function freeName(name: string, engine: string, { stacks, containers }: Pick<Containers, 'stacks' | 'containers'>): string {
  const taken = [...stacks.map((s) => [s.engine, s.name]), ...containers.flatMap((c) => [[c.engine, c.project], [c.engine, c.name]])].filter(([where]) => where === engine).map(([, used]) => used)
  let free = name
  for (let n = 2; taken.includes(free); n++) free = `${name}-${n}`
  return free
}

/** 要存的。選的跟平常會啟動的一樣時不寫，之後檔案裡多了服務才會一起啟動。 */
export function toSave(stack: Stack, read: StackRead | undefined): Stack {
  const same = read && [...stack.services].sort().join() === usual(read).sort().join()
  return { ...stack, services: same ? [] : stack.services }
}

/** .env、電腦的環境變數或檔案裡已經有值的，不填也可以啟動。 */
export const hasValue = (a: StackArg): boolean => a.set || a.default !== ''

/** 要填的變數，或 Dockerfile 的建置參數。 */
export const argsOf = (read: StackRead): StackArg[] => read.variables ?? read.dockerfile?.args ?? []
