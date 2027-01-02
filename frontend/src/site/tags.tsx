import { FolderGit2, Globe, Layers } from 'lucide-react'
import type { ReactNode } from 'react'
import { type Item, shortName } from '../lib/items'
import { t } from '../lib/lang'
import { Link } from '../router'

/** 指到另一個專案、群組或網域，點了過去。 */
const Tag = ({ to, icon, children }: { to: string; icon: ReactNode; children: ReactNode }) => (
  <Link className="tag" to={to}>
    {icon}
    {children}
  </Link>
)

export const ProjectTag = ({ id, name }: { id: string; name: string }) => (
  <Tag to={`/project/${id}`} icon={<FolderGit2 />}>
    {t('專案{name}', name)}
  </Tag>
)

export const GroupTag = ({ id, name }: { id: string; name: string }) => (
  <Tag to={`/group/${id}`} icon={<Layers />}>
    {t('群組{name}', name)}
  </Tag>
)

export const DomainTag = ({ item }: { item: Item }) => (
  <Tag to={item.path} icon={<Globe />}>
    {shortName(item.domain)}
  </Tag>
)
