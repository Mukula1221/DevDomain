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

function contrast(front: string, back: string, vars: Record<string, string>, dark: boolean): number {
  const [x, y] = [front, back].map((name) => {
    const value = vars[name]!
    const pair = /^light-dark\((.+), ((?:#|oklch).+)\)$/.exec(value)
    const [r, g, b] = linear(pair ? pair[dark ? 2 : 1]! : value, vars) as [number, number, number]
    return 0.2126 * r + 0.7152 * g + 0.0722 * b + 0.05
  }) as [number, number]
  return Math.max(x, y) / Math.min(x, y)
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

  it('每一種都有自己的主色', () => {
    expect(new Set(colors().map((c) => variables(c.value)['brand-fill'])).size).toBe(colors().length)
  })
})
