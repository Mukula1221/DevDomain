import { ArrowDown, ArrowLeftRight, ArrowUp, Copy, CopyPlus, Ellipsis, FolderOpen, Play, RotateCw, Smartphone, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { useCopy } from '../hooks'
import { api } from '../lib/api'
import { moved, orderOf } from '../lib/groups'
import type { Item } from '../lib/items'
import { t } from '../lib/lang'
import { hostOf, ours, serverTitle } from '../lib/projects'
import { canShare } from '../lib/share'
import type { Project } from '../lib/types'
import { navigate } from '../router'
import { useApp } from '../state'
import { PauseIcon } from '../ui/controls'
import { Menu, type MenuItem } from '../ui/overlay'
import { useAway, usePower, useSwitch } from './power'
import { useRemove } from './remove'
import { ShareDialog } from './share'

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
    ...(at > start ? [{ label: t('往上移'), icon: <ArrowUp />, run: () => move(at - 1) }] : []),
    ...(at < end - 1 ? [{ label: t('往下移'), icon: <ArrowDown />, run: () => move(at + 1) }] : []),
  ]
}

/** 整個專案才有的：啟動和資料夾的事都不在網域頁。 */
function useProjectItems(project: Project | undefined, url: string): { common: MenuItem[]; folders: MenuItem[] } {
  const { run } = useApp()
  const copy = useCopy()
  const power = usePower(project ?? nobody)
  const flip = useAway(project)
  if (!project) return { common: [], folders: [] }
  const several = project.folders.length > 1
  return {
    common: [
      { label: t('複製網址'), icon: <Copy />, run: () => void copy(url, t('已複製網址')) },
      ...(ours(project).length > 0 ? [{ label: t('重新啟動'), icon: <RotateCw />, run: () => void power.restart() }] : []),
      // 改用之後，那一列旁邊就有「改回這台電腦」
      ...project.servers
        .filter((s) => s.remote && !s.away)
        .map((s) => ({ label: project.servers.length > 1 ? t('{server}改用{host}', serverTitle(project, s), hostOf(s.remote)) : t('改用{host}', hostOf(s.remote)), icon: <ArrowLeftRight />, run: () => flip(s) })),
    ],
    folders: project.folders.map((f) => ({
      label: !several ? t('打開資料夾') : f.key === 'main' ? t('打開主資料夾') : t('打開{title}的資料夾', f.title),
      icon: <FolderOpen />,
      run: () => void run('open', () => api.host.open(project.id, f.key)),
    })),
  }
}

interface ItemMenuProps {
  /** 一個網域，或整個專案。 */
  item: Item
  name?: string
}

/** 標題旁邊的「更多操作」，不是每天會按的都在這裡。 */
export function ItemMenu({ item, name }: ItemMenuProps) {
  const { state, groups, isBusy } = useApp()
  const { site } = item
  const group = groups.find((g) => g.item.key === item.key)
  const project = group?.item.project
  const { common, folders } = useProjectItems(project, item.url)
  const moves = useMoves(item)
  const flip = useSwitch()
  const { ask, dialog } = useRemove(item)
  const [sharing, setSharing] = useState(false)
  const off = item.tone === 'paused'
  const sites = group?.domains.flatMap((d) => d.site ?? [])
  return (
    <>
      <Menu
        label={name ? t('{name}的更多操作', name) : t('更多操作')}
        disabled={isBusy(`project:${item.project?.id}`)}
        items={[
          [
            // 全部暫停時，只恢復一個沒有用
            ...(state?.config?.paused ? [] : [{ label: off ? t('恢復網域') : t('暫停網域'), icon: off ? <Play /> : <PauseIcon />, run: () => void flip(item, off, sites) }]),
            ...common,
            ...(canShare(item) ? [{ label: t('用手機看'), icon: <Smartphone />, run: () => setSharing(true) }] : []),
            ...(site && !project ? [{ label: t('複製一份'), icon: <CopyPlus />, run: () => navigate(`/new?from=${site.id}`) }] : []),
          ],
          folders,
          moves,
          [{ label: t('刪除'), icon: <Trash2 />, danger: true, run: ask }],
        ]}
      >
        <Ellipsis />
      </Menu>
      {dialog}
      {sharing && <ShareDialog item={item} onClose={() => setSharing(false)} />}
    </>
  )
}

/** 不是整個專案時，讓 hook 照樣可以呼叫。 */
const nobody = { id: '', now: 'main', servers: [], copies: [], missing: [] } as unknown as Project
