import { Container, FolderGit2, Globe, Layers } from 'lucide-react'
import { t } from '../lib/lang'

const icons = { project: FolderGit2, domain: Globe, container: Container, group: Layers }

/** 標題前面寫現在看的是哪一種。專案和網域的名稱常常一樣。 */
export function Kind({ of }: { of: keyof typeof icons }) {
  const Icon = icons[of]
  return (
    <span className="kind">
      <Icon />
      {{ project: t('專案'), domain: t('網域'), container: t('container｜標題'), group: t('群組｜一個') }[of]}
    </span>
  )
}
