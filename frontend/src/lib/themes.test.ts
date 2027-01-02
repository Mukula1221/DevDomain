import { describe, expect, it } from 'vitest'
import css from '../styles/themes.css?raw'
import { colors } from './themes'

/** 某個色系的全部變數，還沒換算。 */
function variables(color: string): Record<string, string> {
  const out: Record<string, string> = {}
  for (const [, selector, body] of css.replace(/\/\*[\s\S]*?\*\//g, '').matchAll(/([^{}]+)\{([^}]*)\}/g)) {
    if (!selector!.split(',').some((s) => s.trim() === ':root' || s.trim() === `[data-color='${color}']`)) continue
    for (const [, name, value] of body!.matchAll(/--([\w-]+):\s*([^;]+);/g)) out[name!] = value!
  }
  return out
}

/** 換成線性的 RGB，超出螢幕能顯示的範圍就截掉，跟瀏覽器差不多。 */
function linear(value: string, vars: Record<string, string>): number[] {
  const hex = /^#(\w\w)(\w\w)(\w\w)$/.exec(value)
  if (hex) return hex.slice(1).map((h) => parseInt(h, 16) / 255).map((c) => (c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4))
  const found = /^oklch\(([\d.]+) (?:calc\(([\d.]+) \* var\(--tint\)\)|([\d.]+)) (?:var\(--hue\)|([\d.]+))\)$/.exec(value)
  if (!found) throw new Error(`看不懂 ${value}`)
  const L = Number(found[1])
  const C = found[2] ? Number(found[2]) * Number(vars.tint) : Number(found[3])
  const h = (Number(found[4] ?? vars.hue) * Math.PI) / 180
  const [a, b] = [C * Math.cos(h), C * Math.sin(h)]
  const [l, m, s] = [L + 0.3963377774 * a + 0.2158037573 * b, L - 0.1055613458 * a - 0.0638541728 * b, L - 0.0894841775 * a - 1.291485548 * b].map((x) => x ** 3) as [number, number, number]
  return [4.0767416621 * l - 3.3077115913 * m + 0.2309699292 * s, -1.2684380046 * l + 2.6097574011 * m - 0.3413193965 * s, -0.0041960863 * l - 0.7034186147 * m + 1.707614701 * s].map((x) => Math.min(1, Math.max(0, x)))
}

type RGB = [number, number, number]

function shown(name: string, vars: Record<string, string>, dark: boolean): RGB {
  const value = vars[name]!
  const pair = /^light-dark\((.+), ((?:#|oklch).+)\)$/.exec(value)
  return linear(pair ? pair[dark ? 2 : 1]! : value, vars) as RGB
}

function contrast(front: string, back: string, vars: Record<string, string>, dark: boolean): number {
  const [x, y] = [front, back].map((name) => {
    const [r, g, b] = shown(name, vars, dark)
    return 0.2126 * r + 0.7152 * g + 0.0722 * b + 0.05
  }) as [number, number]
  return Math.max(x, y) / Math.min(x, y)
}

// 看得到全部顏色的人，和兩種看不出紅綠的人各看到什麼。數字是 Machado 等人 2009 年的
const eyes: Record<string, RGB[]> = {
  一般: [[1, 0, 0], [0, 1, 0], [0, 0, 1]],
  紅色弱: [[0.152286, 1.052583, -0.204868], [0.114503, 0.786281, 0.099216], [-0.003882, -0.048116, 1.051998]],
  綠色弱: [[0.367322, 0.860646, -0.227968], [0.280085, 0.672501, 0.047413], [-0.01182, 0.04294, 0.968881]],
}

/** 兩個顏色差多少（OKLab），越大越好分。 */
function apart(a: RGB, b: RGB, eye: RGB[]): number {
  const [x, y] = [a, b].map((color) => {
    const [r, g, b] = eye.map((row) => Math.min(1, Math.max(0, row.reduce((sum, n, i) => sum + n * color[i]!, 0)))) as RGB
    const [l, m, s] = [0.4122214708 * r + 0.5363325363 * g + 0.0514459929 * b, 0.2119034982 * r + 0.6806995451 * g + 0.1073969566 * b, 0.0883024619 * r + 0.2817188376 * g + 0.6299787005 * b].map(Math.cbrt) as RGB
    return [0.2104542553 * l + 0.793617785 * m - 0.0040720468 * s, 1.9779984951 * l - 2.428592205 * m + 0.4505937099 * s, 0.0259040371 * l + 0.7827717662 * m - 0.808675766 * s]
  }) as [RGB, RGB]
  return 100 * Math.hypot(x[0] - y[0], x[1] - y[1], x[2] - y[2])
}

describe('色系', () => {
  const cases = colors().flatMap((c) => [false, true].map((dark) => [c.title, dark ? '深色' : '淺色', c.value, dark] as const))
  it.each(cases)('%s在%s下，文字都看得清楚', (_title, _mode, color, dark) => {
    const vars = variables(color)
    const low = [
      ...['side', 'ground', 'pick', 'lift', 'raised', 'zone', 'zone-strong'].flatMap((back) => [['ink', back], ['ink-soft', back]]),
      ...['side', 'ground', 'raised', 'zone'].map((back) => ['brand', back]),
      ...['ok', 'warn', 'bad'].flatMap((front) => [[front, 'ground'], [front, 'zone']]),
      ['on-fill', 'brand-fill'], ['on-fill', 'brand-fill-hover'], ['ground', 'ink'],
    ].map(([front, back]) => [`${front} 在 ${back} 上`, contrast(front!, back!, vars, dark)] as const).filter(([, ratio]) => ratio < 4.5)
    expect(low).toEqual([])
  })

  it.each(cases)('%s在%s下，圖上的長條看得清楚', (_title, _mode, color, dark) => {
    const vars = variables(color)
    // 3xx 刻意淡一點，滑過去和表格裡都有數字
    expect(['chart-ok', 'chart-refused', 'chart-broken', 'chart-gone', 'brand'].filter((mark) => contrast(mark, 'ground', vars, dark) < 2.95)).toEqual([])
  })

  it.each([['淺色', false], ['深色', true]])('圖上的狀態碼在%s下，看不出紅綠的人也分得開', (_mode, dark) => {
    const names = ['chart-ok', 'chart-moved', 'chart-refused', 'chart-broken', 'chart-gone']
    const marks = names.map((name) => shown(name, variables('blue'), dark))
    const close = Object.entries(eyes).flatMap(([who, eye]) => marks.flatMap((a, i) => marks.slice(i + 1).flatMap((b, j) => (apart(a, b, eye) < (who === '中位數' ? 15 : 8) ? [`${who}：${names[i]} 和 ${names[i + 1 + j]}`] : []))))
    expect(close).toEqual([])
  })

  it('每一種都有自己的主色', () => {
    expect(new Set(colors().map((c) => variables(c.value)['brand-fill'])).size).toBe(colors().length)
  })
})
