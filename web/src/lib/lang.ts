import { createElement, Fragment, isValidElement, type ReactNode, useSyncExternalStore } from 'react'
import known from '../../../lang/languages.json'

/** 語言的代碼，例如 de。auto 是跟著瀏覽器。 */
export type Lang = string
export const auto = 'auto'

interface Language {
  code: Lang
  /** 用它自己的寫法。 */
  name: string
  /** 寫在網頁的 lang 屬性。 */
  tag: string
}

const byBase = known as Record<string, Language>
export const languages: Language[] = Object.values(byBase)

const source = 'zh-TW' // 程式裡寫的
const english = 'en'

/** 選第一個有支援的。只看代碼的第一段，pt-PT 和 pt-BR 都是 pt。都沒有就用英文。規則跟後端一樣。 */
export const pick = (wanted: readonly string[]): Lang => wanted.map((tag) => byBase[tag.toLowerCase().split('-')[0]!]?.code).find(Boolean) ?? english

/** 使用者選的，auto 就看瀏覽器。 */
export const resolve = (choice: Lang): Lang => (languages.some((l) => l.code === choice) ? choice : pick(navigator.languages))

/** 一句翻譯。有數量的句子，單數和複數各有一種說法。 */
type Forms = string | Partial<Record<Intl.LDMLPluralRule, string>>
export type Words = Record<string, Forms>

const files = import.meta.glob<{ default: Words }>('../../../lang/web/*.json')

interface Current {
  code: Lang
  words: Words
  plural: Intl.PluralRules
}
// 瀏覽器不認得閩南語，不換掉會變成照電腦的語言分單複數
const make = (code: Lang, words: Words): Current => ({ code, words, plural: new Intl.PluralRules(code === 'nan-TW' ? source : code) })

let now = make(source, {})
const watchers = new Set<() => void>()

export const current = () => now.code
export const tagOf = (code: Lang) => languages.find((l) => l.code === code)!.tag
export const isRightToLeft = (code: Lang) => code === 'ar'

/** 直接給翻譯，測試用。 */
export function use(code: Lang, words: Words) {
  now = make(code, words)
  if (typeof document !== 'undefined') {
    document.documentElement.lang = tagOf(code)
    document.documentElement.dir = isRightToLeft(code) ? 'rtl' : 'ltr'
  }
  for (const fn of watchers) fn()
}

let wanted: Lang = source

/** 換語言。翻譯要先下載，馬上又換了一種就不用管前一種。 */
export async function change(code: Lang) {
  wanted = code
  const words = code === source ? {} : (await files[`../../../lang/web/${code}.json`]!()).default
  if (wanted === code && now.code !== code) use(code, words)
}

const subscribe = (fn: () => void) => {
  watchers.add(fn)
  return () => void watchers.delete(fn)
}

/** 換語言時整個畫面重畫一次。放在最外層的元件，裡面的就會跟著重畫。 */
export const useLang = () => useSyncExternalStore(subscribe, current, current)

type Slots<S extends string, Seen extends string[] = []> = S extends `${string}{${infer Name}}${infer Rest}` ? Slots<Rest, Name extends Seen[number] ? Seen : [...Seen, Name]> : Seen
type Values<Names extends string[]> = { [I in keyof Names]: string | number }
type Fill<S extends string> = Values<Slots<S>>

const slot = /\{([a-z]+)\}/g
const wide = /[\p{Script=Han}\p{Script=Hiragana}\p{Script=Katakana}]/u
const word = /[!-~]/
/** 中文、日文跟英文、數字之間要空一格。 */
const spaced = () => now.code === source || now.code === 'nan-TW' || now.code === 'ja'

function find(text: string, n: number): string {
  const found = now.code === source ? undefined : now.words[text]
  if (found === undefined) return text.replace(/｜.*$/s, '') // 後面是給翻譯的人看的說明
  return typeof found === 'string' ? found : (found[now.plural.select(n)] ?? found.other ?? text)
}

type Part = ReactNode | ((inside: string) => ReactNode)

/** 元件最前面或最後面的那個字，決定要不要空一格。 */
function edge(node: ReactNode, from: 0 | -1): string {
  if (Array.isArray(node)) return edge((node as ReactNode[]).filter((x) => x !== false && x != null && x !== '').at(from), from)
  if (isValidElement<{ children?: ReactNode }>(node)) return edge(node.props.children, from)
  return node == null || typeof node === 'boolean' ? '' : (`${node as string | number}`.at(from) ?? '')
}

/** 阿拉伯文裡的網址和名稱是從左寫到右，包起來旁邊的標點才不會跑到另一邊。 */
const isolate = (value: ReactNode): ReactNode => (isRightToLeft(now.code) && typeof value === 'string' && value ? `\u2068${value}\u2069` : value)

/** 數字和單位是從左寫到右的。阿拉伯文裡不包起來，12 ms 會變成 ms 12。 */
export const leftToRight = (text: string) => (isRightToLeft(now.code) ? `\u2066${text}\u2069` : text)

/** 把一句話切成字和要填的內容，中間該空格的補上。 */
function fill(text: string, values: Record<string, Part>, n: number): ReactNode[] {
  const out: ReactNode[] = []
  const put = (next: ReactNode) => {
    if (next === '' || next == null) return
    const [a, b] = [edge(out, -1), edge(next, 0)]
    if (spaced() && ((wide.test(a) && word.test(b)) || (word.test(a) && wide.test(b)))) out.push(' ')
    out.push(next)
  }
  for (const piece of find(text, n).split(/(\{[a-z]+\}|<a>.*?<\/a>)/)) {
    const name = /^\{([a-z]+)\}$/.exec(piece)?.[1]
    const link = /^<a>(.*)<\/a>$/.exec(piece)?.[1]
    if (link !== undefined) put((values.a as (inside: string) => ReactNode)(link))
    else put(name === undefined ? piece : isolate((values[name] as ReactNode) ?? piece))
  }
  return out
}

/** 用現在的語言說一句話。text 是中文原文，{name} 照第一次出現的順序填。有數量的要叫 {n}，才會分單數和複數。 */
export function t<S extends string>(text: S, ...values: Fill<S>): string {
  const named: Record<string, string | number> = {}
  for (const [, name] of text.matchAll(slot)) if (!(name! in named)) named[name!] = (values as (string | number)[])[Object.keys(named).length]!
  return fill(text, named, Number(named.n ?? 0)).join('')
}

/** 句子裡有連結或指令時用的。{name} 換成元件，<a>…</a> 裡的字交給 a 包起來。 */
export const rich = (text: string, parts: Record<string, Part>): ReactNode => createElement(Fragment, null, ...fill(text, parts, Number(parts.n ?? 0)))

/** 並列的幾個名稱。中文用頓號隔開，別的語言用自己的符號。 */
export const list = (names: readonly (string | number)[]) => names.join(t('、'))

/** 好幾句接在一起。中文和日文直接接，別的語言中間要空一格。 */
export const sentences = (...all: (string | false | null | undefined)[]) => all.filter(Boolean).join(spaced() ? '' : ' ')

/** 日期的寫法。閩南語用台灣的，數字一律用 0 到 9。 */
export const dateTag = () => `${now.code === 'nan-TW' ? source : now.code}-u-nu-latn`
