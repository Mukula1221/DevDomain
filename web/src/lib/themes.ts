import type { Preferences } from './types'

/** 順序就是畫面上的順序，名稱要跟後端的 colors 一樣。 */
export const colors: { value: Preferences['color']; title: string }[] = [
  { value: 'blue', title: '藍' },
  { value: 'violet', title: '紫羅蘭' },
  { value: 'amber', title: '琥珀' },
  { value: 'teal', title: '青綠' },
  { value: 'rose', title: '玫瑰' },
  { value: 'graphite', title: '石墨' },
]

export const modes: { value: Preferences['mode']; title: string }[] = [
  { value: 'auto', title: '跟著系統' },
  { value: 'light', title: '淺色' },
  { value: 'dark', title: '深色' },
]
