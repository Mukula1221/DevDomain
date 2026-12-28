// 訊息和說明用「」寫的按鈕、頁面名稱，畫面上一定要有。
// 這些訊息很多寫在 Go、提示頁和腳本裡，網頁改名時很容易漏改，使用者就會照著找不存在的按鈕。
import path from 'node:path'

// 不是 DevDomain 畫面上的字：Windows、瀏覽器和 GitHub 的，跟 AI 說的話，寫法的例子
const elsewhere = new Set([
  '是', '否', '不安全', '設定 → 個人化 → 工作列', 'Security', 'Report a vulnerability',
  '列出 DevDomain 的專案', '幫我啟動伺服器', '啟動伺服器', '把網站開起來', '還在啟動',
  'container 名稱:port', '名稱=內容',
])

// 去掉註解，換行要留著，行號才會對
const code = (text) => text.replace(/\/\*[\s\S]*?\*\//g, (all) => all.replace(/[^\n]/g, '')).replace(/(^|[ \t])\/\/.*$/gm, '$1')
const script = (text) => text.replace(/(^|[ \t])#.*$/gm, '$1')
const plain = (text) => text
const clean = { go: code, js: code, ts: code, tsx: code, ps1: script, sh: script, html: plain, md: plain, txt: plain }

/** 畫面上有的字，和每一頁、每個分頁的標題。 */
function shown(files, read) {
  const labels = new Set()
  const titles = new Set()
  for (const file of files.filter((f) => /^web\/src\/.*\.tsx?$|^pages\//.test(f))) {
    const text = code(read(file))
    const found = [...text.matchAll(/[>}]([^<>{}]+)(?=[<{])/g), ...text.matchAll(/'((?:[^'\\\n]|\\.)*)'/g), ...text.matchAll(/"([^"\n]*)"/g)]
    for (const [, words] of found) for (const one of [words, ...words.split('。')]) labels.add(one.trim())
    for (const [, title] of text.matchAll(/<Head\s+title="([^"]+)"/g)) titles.add(title)
    for (const [, all] of text.matchAll(/const titles: Record<\w+, string> = \{([^}]*)\}/g)) for (const [, title] of all.matchAll(/'([^']+)'/g)) titles.add(title)
  }
  return { labels, titles }
}

// 改過名稱或已經拿掉的，後面是現在的說法
const retired = { 開發伺服器: '伺服器', 資料夾網站: '資料夾', 的開關: '「恢復」這個按鈕', 打開開關: '「恢復」這個按鈕' }

/** 寫到了、但是畫面上沒有的名稱，和不再用的說法。 */
export function missingNames(all, read) {
  const files = all.filter((f) => !/_test\.go$|\.test\.tsx?$|fixtures/.test(f))
  const { labels, titles } = shown(files, read)
  const out = []
  for (const file of files.filter((f) => /^(internal|cmd|pages|scripts|sites|web\/src)\/|^(README|SECURITY)\.md$|^devdomain\.sh$/.test(f))) {
    const text = clean[path.extname(file).slice(1)]?.(read(file))
    const report = (m, what) => out.push(`${file}:${text.slice(0, m.index).split('\n').length} ${what}`)
    for (const m of text?.matchAll(new RegExp(Object.keys(retired).join('|'), 'g')) ?? []) report(m, `還寫著「${m[0]}」，現在是${retired[m[0]]}`)
    for (const m of text?.matchAll(/「([^」]+)」(頁|分頁)?/g) ?? []) {
      const [, name, page = ''] = m
      if (/[%{$<"]/.test(name) || elsewhere.has(name)) continue // 執行時才知道是什麼字
      if (page ? titles.has(name) : name.split(' → ').every((one) => labels.has(one))) continue
      report(m, `寫到「${name}」${page}，畫面上沒有這個名稱`)
    }
  }
  return out
}
