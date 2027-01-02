import type { Failure } from './types'

/** 看起來像錯誤或警告的行，標出來比較好找。 */
export function toneOf(line: string): 'bad' | 'warn' | 'own' | undefined {
  if (/^\[\d\d\/\d\d \d\d:\d\d:\d\d\] /.test(line)) return 'own' // DevDomain 自己寫的
  if (/\b(error|failed|exception|fatal|unhandled)\b|錯誤|失敗/i.test(line)) return 'bad'
  if (/\bwarn(ing)?\b|警告/i.test(line)) return 'warn'
}

/** 失敗的原因只挑一行：第一個看起來像錯誤的，沒有就用最後一行。.NET 會在最後面加上 [專案檔的路徑]，拿掉比較好讀。 */
export const reasonOf = ({ lines }: Pick<Failure, 'lines'>): string => (lines.find((l) => toneOf(l) === 'bad') ?? lines.at(-1) ?? '').replace(/ \[(?:[A-Za-z]:)?[\\/][^\]]*\]?$/, '')
