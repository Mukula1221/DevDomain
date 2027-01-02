// 檢查翻譯：有沒有漏翻、要填的內容對不對、單複數齊不齊、程式裡有沒有忘了包起來的中文。
// 執行 node tools/check.mjs 時會一起檢查。只看某個語言還少哪些：node tools/lang.mjs de
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

export const SOURCE = 'zh-TW'
/** 只有英文的。 */
const ENGLISH_ONLY = ['cli']
/** 也用漢字和頓號的。 */
const LIKE_CHINESE = ['nan-TW', 'ja']
const PARTS = ['web', 'app', 'page', 'cli']

// 指令的輸出和給 AI 看的。同一句別的地方也有用到時，算在 app
const FOR_CLI = /^backend\/(cmd|internal\/(cli|app|assistant|mcp|term)|internal\/host\/(command|advise|background|host|listen|upgrade\/log)\b)/

const cjk = /[\u3400-\u9fff]/
const marks = /[，。、：；（）「」？！　]/ // 全形標點也是中文，別的語言有自己的
const quoted = `'((?:[^'\\\\\\n]|\\\\.)*)'|"((?:[^"\\\\\\n]|\\\\.)*)"|\`([^\`]*)\``
const unescape = (text) => text.replace(/\\(.)/g, (_, c) => ({ n: '\n', t: '\t' })[c] ?? c)
const lineOf = (text, at) => text.slice(0, at).split('\n').length

/** 去掉註解，字串留著。換行照舊，行號才會對。 */
function code(text) {
  let out = ''
  for (let i = 0; i < text.length; ) {
    const two = text.slice(i, i + 2)
    if (two === '//' && text[i - 1] !== ':') {
      const end = text.indexOf('\n', i)
      i = end < 0 ? text.length : end
    } else if (two === '/*') {
      const end = text.indexOf('*/', i) + 2
      out += text.slice(i, end).replace(/[^\n]/g, '')
      i = end
    } else if ('"\'`'.includes(text[i])) {
      const [start, mark] = [i, text[i]]
      for (i++; i < text.length && text[i] !== mark; i++) {
        if (text[i] === '\\' && mark !== '`') i++
        if (text[i] === '\n' && mark !== '`') break // JSX 裡的撇號，不是字串
      }
      i++
      out += text.slice(start, i)
    } else out += text[i++]
  }
  return out
}

/** 呼叫的參數有幾個。from 是左括號的位置。 */
function countArguments(text, from) {
  let [depth, count, empty] = [0, 1, true]
  for (let i = from; i < text.length; i++) {
    const c = text[i]
    if ('"\'`'.includes(c)) {
      for (i++; text[i] !== c; i++) if (text[i] === '\\' && c !== '`') i++
      empty = false
    } else if ('([{'.includes(c)) depth++
    else if (')]}'.includes(c)) {
      if (--depth === 0) return empty ? count - 1 : count
    } else if (c === ',' && depth === 1) {
      count++
      empty = true
      continue
    }
    if (i > from && /\S/.test(c)) empty = false
  }
  return count
}

const slots = (text) => [...new Set([...text.matchAll(/\{([a-z]+)\}/g)].map((m) => m[1]))]
const tags = (text) => (text.match(/<\/?a>/g) ?? []).join('')

const calls = {
  web: { files: /^frontend\/src\/.*\.tsx?$/, skip: /\.test\.tsx?$|fixtures|lib\/lang\.ts$/, find: new RegExp(`(?<![\\w.])(t|rich)\\((?:${quoted})`, 'g') },
  go: { files: /^backend\/(cmd|internal)\/.*\.go$/, skip: /_test\.go$|testkit|^backend\/internal\/mask\//, find: new RegExp(`(?:\\blang\\.(T)|\\b\\w+\\.(say|print|t)|\\b(logf))\\((?:${quoted})`, 'g') },
  own: { files: /^backend\/lang\/.*\.go$/, skip: /_test\.go$/, find: new RegExp(`\\b(T)\\((?:${quoted})`, 'g') }, // 語言套件裡面不用寫 lang.
  page: { files: /^backend\/pages\/.*\.html$/, skip: /$^/, find: /(?:template "t" \(list|index) \$words "([^"]*)"/g },
}

/** 每一句原文，和它用在哪裡。 */
export function collect(files, read) {
  const found = new Map() // 原文 → { part, at }
  const problems = []
  const add = (part, text, at) => {
    const old = found.get(`${part === 'cli' ? 'app' : part}|${text}`)
    if (old) {
      if (part === 'app') old.part = 'app'
      return
    }
    found.set(`${part === 'cli' ? 'app' : part}|${text}`, { part, text, at })
  }
  for (const [kind, { files: which, skip, find }] of Object.entries(calls)) {
    const wanted = files.filter((f) => which.test(f) && !skip.test(f))
    if (wanted.length === 0) problems.push(`tools/lang.mjs 找不到符合 ${which} 的檔案，資料夾搬過的話這裡也要改`)
    for (const file of wanted) {
      const text = kind === 'page' ? read(file) : code(read(file))
      let left = text
      for (const m of text.matchAll(find)) {
        const raw = kind === 'page' ? m[1] : (m.slice(kind === 'go' ? 4 : 2).find((x) => x !== undefined) ?? '')
        const said = m[0].endsWith('`') || kind === 'page' ? raw : unescape(raw)
        const at = `${file}:${lineOf(text, m.index)}`
        left = left.replace(m[0], m[0].replace(/[^\n]/g, ' '))
        if (!said) continue
        if (cjk.test(said) || marks.test(said)) add(kind === 'web' ? 'web' : kind === 'page' ? 'page' : FOR_CLI.test(file) ? 'cli' : 'app', said, at)
        if (kind !== 'page' && m[1] !== 'rich') {
          const given = countArguments(text, m.index + m[0].indexOf('(')) - 1
          const spread = /^[^)]*\.\.\./.test(text.slice(m.index + m[0].length))
          if (!spread && given !== slots(said).length) problems.push(`${at} 「${said}」要填 ${slots(said).length} 個，寫了 ${given} 個`)
        }
      }
      if (kind === 'page') continue
      // 正規表示式裡的是拿來比對的，不是畫面上的字。真的不用翻的，在那一行寫 i18n-ignore
      const original = read(file).split('\n')
      left.replace(/\/(?:\\.|[^/\n\\])+\/[gimsuy]*/g, ' ').split('\n').forEach((line, i) => {
        if ((cjk.test(line) || marks.test(line)) && !original[i].includes('i18n-ignore')) problems.push(`${file}:${i + 1} 還有沒包起來的中文：${line.trim().slice(0, 60)}`)
      })
    }
  }
  return { sentences: [...found.values()], problems }
}

const folders = { web: 'frontend/lang', page: 'backend/pages/lang', app: 'backend/lang/app', cli: 'backend/lang/cli' }
const fileOf = (part, code) => `${folders[part]}/${code}.json`
const load = (read, part, code) => JSON.parse(read(fileOf(part, code)))
export const codesOf = (read) => Object.values(JSON.parse(read('backend/lang/languages.json'))).map((l) => l.code).filter((c) => c !== SOURCE)

// 每種語言的整數會用到哪幾種說法。百萬才會用到的不算
const formsOf = (code) => {
  const rules = new Intl.PluralRules(code === 'nan-TW' ? SOURCE : code) // 閩南語不在清單裡，不換掉會變成照電腦的語言
  return [...new Set(Array.from({ length: 200 }, (_, n) => rules.select(n)))]
}

/** 翻譯檔的問題，一行一個。only 是只看某個語言。 */
export function checkWords(files, read, only) {
  const { sentences, problems } = collect(files, read)
  const labels = new Set(sentences.filter((s) => s.part === 'web').map((s) => s.text.replace(/｜.*$/, '')))
  const plurals = /^func plural\([\s\S]*?^}/m.exec(read('backend/lang/lang.go'))[0] // 瀏覽器有內建的規則，後端要自己寫
  for (const code of codesOf(read).filter((c) => !only || c === only)) {
    if (formsOf(code).length > 1 && !plurals.includes(`"${code}"`)) problems.push(`backend/lang/lang.go 的 plural 少了 ${code} 的單複數規則`)
    const buttons = load(read, 'web', code)
    const nameOf = (label) => {
      const found = buttons[label] ?? Object.entries(buttons).find(([text]) => text.startsWith(`${label}｜`))?.[1]
      return typeof found === 'string' ? found : undefined
    }
    for (const part of PARTS) {
      if (ENGLISH_ONLY.includes(part) && code !== 'en') continue
      const file = fileOf(part, code)
      const words = load(read, part, code)
      const wanted = sentences.filter((s) => s.part === part)
      const known = new Set(wanted.map((s) => s.text))
      for (const text of Object.keys(words)) if (!known.has(text)) problems.push(`${file} 的「${text}」程式裡沒有用到`)
      for (const { text, at } of wanted) {
        const got = words[text]
        if (got === undefined) {
          problems.push(`${file} 少了「${text}」（${at}）`)
          continue
        }
        const many = slots(text).includes('n') && formsOf(code).length > 1
        if (many !== (typeof got === 'object')) problems.push(`${file} 的「${text}」${many ? '要分單數和複數' : '不用分單數和複數'}`)
        const all = typeof got === 'object' ? got : { other: got }
        if (many) for (const form of new Set([...formsOf(code), 'other'])) if (!all[form]) problems.push(`${file} 的「${text}」少了 ${form}`)
        for (const [form, said] of Object.entries(all)) {
          const missing = slots(text).filter((s) => !slots(said).includes(s) && !(s === 'n' && ['zero', 'one', 'two'].includes(form)))
          const extra = slots(said).filter((s) => !slots(text).includes(s))
          if (missing.length + extra.length > 0) problems.push(`${file} 的「${text}」要填的內容不一樣：${[...missing.map((s) => `少了 {${s}}`), ...extra.map((s) => `多了 {${s}}`)].join('、')}`)
          if (tags(text) !== tags(said)) problems.push(`${file} 的「${text}」連結的 <a> 不一樣`)
          if (!said.trim() || (said !== said.trim() && text === text.trim() && !/^[、，]$/.test(text))) problems.push(`${file} 的「${text}」前後有多的空白`)
          if (cjk.test(said) && !LIKE_CHINESE.includes(code)) problems.push(`${file} 的「${text}」裡還有中文`)
          if (/^[、，]$/.test(text) && !LIKE_CHINESE.includes(code) && !said.endsWith(' ')) problems.push(`${file} 的「${text}」後面要空一格`)
          // 訊息提到的按鈕，要跟那個語言畫面上寫的一樣
          for (const [, name] of text.matchAll(/「([^」{}]+)」/g)) {
            for (const label of name.split(' → ')) {
              const button = labels.has(label) && nameOf(label)
              if (button && !said.toLowerCase().includes(button.toLowerCase())) problems.push(`${file} 的「${text}」提到「${label}」，畫面上是 ${button}`)
            }
          }
        }
      }
    }
  }
  return problems
}

// 直接執行：列出某個語言還沒翻的，照檔案分
if (process.argv[1] && path.resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  process.chdir(path.dirname(path.dirname(fileURLToPath(import.meta.url))))
  const { execFileSync } = await import('node:child_process')
  const files = execFileSync('git', ['ls-files', '-co', '--exclude-standard'], { encoding: 'utf8' }).trim().split('\n').filter((f) => fs.existsSync(f))
  const read = (file) => fs.readFileSync(file, 'utf8')
  const wanted = process.argv[2] ?? 'en'
  if (!codesOf(read).includes(wanted)) {
    console.error(`沒有「${wanted}」這個語言。可以寫：${codesOf(read).join('、')}`)
    process.exit(2)
  }
  const { sentences } = collect(files, read)
  const left = {}
  for (const { part, text } of sentences) {
    if (ENGLISH_ONLY.includes(part) && wanted !== 'en') continue
    if (load(read, part, wanted)[text] === undefined) (left[part] ??= {})[text] = ''
  }
  console.log(JSON.stringify(left, null, 2))
}
