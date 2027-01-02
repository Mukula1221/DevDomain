import { t } from './lang'
import type { Preferences } from './types'

/** 順序就是畫面上的順序，名稱要跟後端的 colors 一樣。 */
export const colors = (): { value: Preferences['color']; title: string }[] => [
  { value: 'blue', title: t('藍') },
  { value: 'violet', title: t('紫羅蘭') },
  { value: 'amber', title: t('琥珀') },
  { value: 'teal', title: t('青綠') },
  { value: 'rose', title: t('玫瑰') },
  { value: 'graphite', title: t('石墨') },
]

export const modes = (): { value: Preferences['mode']; title: string }[] => [
  { value: 'auto', title: t('依系統設定') },
  { value: 'light', title: t('淺色') },
  { value: 'dark', title: t('深色') },
]
