import { ArrowDown, ArrowLeftRight, ArrowUp, Copy, CopyPlus, Ellipsis, FolderOpen, RotateCw, Settings, Trash2 } from 'lucide-react'
import { useCopy } from '../hooks'
import { api } from '../lib/api'
import { moved, orderOf } from '../lib/groups'
import type { Item } from '../lib/items'
import { tabPath } from '../lib/places'
import { before, hostOf, ours, serverTitle } from '../lib/projects'
import type { Project } from '../lib/types'
import { navigate } from '../router'
import { useApp } from '../state'
import { Menu, type MenuItem } from '../ui/overlay'
import { usePower } from './power'
import { useRemove } from './remove'

/** 整個專案和沒有專案的網域可以調整順序。專案底下的網域跟著專案走。 */
function useMoves(item: Item): MenuItem[] {
  const { groups, loose, run } = useApp()
  const order = orderOf({ groups, loose })
  const group = groups.find((g) => g.item.key === item.key)
  if (!group && item.project) return []
  const id = group ? group.domains.find((d) => d.site)?.site!.id : item.site?.id
  const at = order.findIndex((ids) => ids.includes(id ?? ''))
  if (at < 0) return []
  const first = order.length - loose.length // 前面是專案，後面是沒有專案的網域，各排各的
  const [start, end] = at < first ? [0, first] : [first, order.length]
  const move = (to: number) => void run('order', () => api.reorder(moved(order, at, to)))
  return [
    ...(at > start ? [{ label: '往上移', icon: <ArrowUp />, run: () => move(at - 1) }] : []),
    ...(at < end - 1 ? [{ label: '往下移', icon: <ArrowDown />, run: () => move(at + 1) }] : []),
  ]
}

interface ItemMenuProps {
  /** 一個網域，或整個專案。 */
  item: Item
  /** 同一頁有好幾個時，唸出是哪一個的。 */
  name?: string
  /** 旁邊沒有「設定」可以按時，放進選單裡。 */
  settings?: boolean
}

/** 「更多操作」。網域和專案的標題旁邊，還有總覽和「專案」頁的每一個都有。 */
export function ItemMenu({ item, name, settings }: ItemMenuProps) {
  const { run, isBusy } = useApp()
  const copy = useCopy()
  const { site, project } = item
  const moves = useMoves(item)
  const { ask, dialog } = useRemove(item)
  const key = `project:${project?.id}`
  const away = (project?.servers ?? [])
    .filter((s) => s.remote)
    .map((s) => {
      const which = project!.servers.length > 1 ? before(serverTitle(project!, s)) : ''
      const flip = () => api.host.save({ ...project!, servers: project!.servers.map((x) => (x.path === s.path ? { ...x, away: !x.away } : x)) })
      return { label: s.away ? `${which}改回這台電腦` : `${which}改用 ${hostOf(s.remote)}`, icon: <ArrowLeftRight />, run: () => void run(key, flip) }
    })
  const power = usePower(project ?? nobody)
  return (
    <>
      <Menu
        label={name ? `${before(name)}的更多操作` : '更多操作'}
        disabled={isBusy(key)}
        items={[
          [
            ...(settings ? [{ label: '設定', icon: <Settings />, run: () => navigate(tabPath(item, 'settings')) }] : []),
            { label: '複製網址', icon: <Copy />, run: () => void copy(item.url, '已複製網址') },
            ...(project?.folders.length ? [{ label: '打開資料夾', icon: <FolderOpen />, run: () => void run('open', () => api.host.open(project.id, project.now)) }] : []),
            ...(project && ours(project).length > 0 ? [{ label: '重新啟動', icon: <RotateCw />, run: () => void power.restart() }] : []),
            ...away,
          ],
          [...(site ? [{ label: '複製一份', icon: <CopyPlus />, run: () => navigate(`/new?from=${site.id}`) }] : []), ...moves],
          [{ label: '刪除', icon: <Trash2 />, danger: true, run: ask }],
        ]}
      >
        <Ellipsis />
      </Menu>
      {dialog}
    </>
  )
}

/** 沒有接到專案時，讓 hook 照樣可以呼叫。 */
const nobody = { id: '', now: 'main', servers: [], copies: [], missing: [] } as unknown as Project
