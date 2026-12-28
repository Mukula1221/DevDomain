import { ArrowDown, ArrowLeftRight, ArrowUp, BookmarkPlus, Copy, CopyPlus, Ellipsis, FolderOpen, RotateCw, Settings, Trash2, Undo2 } from 'lucide-react'
import { useState } from 'react'
import { useCopy } from '../hooks'
import { api } from '../lib/api'
import type { Item } from '../lib/items'
import { tabPath } from '../lib/places'
import { before, currentCopy, hostOf, mainServer, ours, serverTitle } from '../lib/projects'
import type { Project, Site } from '../lib/types'
import { navigate } from '../router'
import { useApp } from '../state'
import { Confirm, Menu, type MenuItem } from '../ui/overlay'
import { usePower } from './power'

/** 把自動接上的專案存成自己新增的。接的是專案不是 port，所以啟動、切換分支照舊，欄位都用預設的。 */
export function useKeep(project: Project | undefined) {
  const { state, run } = useApp()
  return async () => {
    if (!project) return
    const site: Site = { ...structuredClone(state!.defaults.site), domains: [`${project.name}.localhost`], type: 'project', project: project.id, server: mainServer(project)?.path ?? '', paused: project.off }
    let id = ''
    const undo = () => void run(`project:${project.id}`, () => api.deleteSite(id))
    await run(`project:${project.id}`, async () => void (id = (await api.createSite({ site })).id), { done: '已存成自己新增的', action: { label: '復原', run: undo } })
  }
}

/** 自己新增的網域可以做的事。 */
function useSiteItems(item: Item): MenuItem[][] {
  const { own, run } = useApp()
  const { site, whole } = item
  if (!site) return []
  const at = own.findIndex((i) => i.site?.id === site.id)
  const move = (step: number) => {
    const ids = own.map((i) => i.site!.id)
    ids.splice(at + step, 0, ...ids.splice(at, 1))
    void run('order', () => api.reorder(ids))
  }
  const remove = async () => {
    const done = whole ? `${item.domain} 回到自動接上的` : `已刪除 ${item.domain}`
    const undo = () => void run('undo', () => api.createSite({ site, position: at }), { done: `已復原 ${item.domain}` })
    const work = async () => {
      await api.deleteSite(site.id)
      if (!whole) navigate('/', { replace: true })
    }
    await run(`site:${site.id}`, work, { done, action: { label: '復原', run: undo } })
  }
  return [
    [
      ...(whole ? [] : [{ label: '複製一份', icon: <CopyPlus />, run: () => navigate(`/new?from=${site.id}`) }]),
      ...(at > 0 ? [{ label: '往上移', icon: <ArrowUp />, run: () => move(-1) }] : []),
      ...(at < own.length - 1 ? [{ label: '往下移', icon: <ArrowDown />, run: () => move(1) }] : []),
    ],
    [whole ? { label: '放回自動接上的', icon: <Undo2 />, run: () => void remove() } : { label: '刪除', icon: <Trash2 />, danger: true, run: () => void remove() }],
  ]
}

/** 從清單移除專案，要先問。 */
export function Forget({ project, onClose }: { project: Project; onClose: () => void }) {
  const { run } = useApp()
  const forget = async () => {
    const done = await run(`project:${project.id}`, () => api.host.forget(project.id), { done: `已移除 ${project.name}` })
    if (done) navigate('/', { replace: true })
    return done
  }
  return (
    <Confirm title={`要從清單移除 ${project.name} 嗎？`} confirm="移除" busyKey={`project:${project.id}`} onClose={onClose} onConfirm={forget}>
      <p>改過的設定和 log 會一起刪掉，不能復原。專案本身不會動到，再開 server 就會重新出現。</p>
    </Confirm>
  )
}

interface ItemMenuProps {
  item: Item
  /** 同一頁有好幾個時，唸出是哪一個的。 */
  name?: string
  /** 旁邊沒有「設定」可以按時，放進選單裡。 */
  settings?: boolean
}

/** 「更多操作」。網域的標題旁邊和總覽的每一列都有。 */
export function ItemMenu({ item, name, settings }: ItemMenuProps) {
  const { run, isBusy } = useApp()
  const [forgetting, setForgetting] = useState(false)
  const copy = useCopy()
  const { site, project } = item
  const siteItems = useSiteItems(item)
  const now = project && currentCopy(project)
  const key = `project:${project?.id}`
  const keep = useKeep(project)
  const away = (project?.servers ?? [])
    .filter((s) => s.remote)
    .map((s) => {
      const which = project!.servers.length > 1 ? serverTitle(project!, s) : ''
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
          project && !site ? [{ label: '存成自己新增的', icon: <BookmarkPlus />, run: () => void keep() }] : [],
          ...siteItems,
          // 還在跑的移除之後馬上又會出現，所以不給
          project && !site && !now ? [{ label: '從清單移除', icon: <Trash2 />, danger: true, run: () => setForgetting(true) }] : [],
        ]}
      >
        <Ellipsis />
      </Menu>
      {forgetting && <Forget project={project!} onClose={() => setForgetting(false)} />}
    </>
  )
}

/** 沒有接到專案時，讓 hook 照樣可以呼叫。 */
const nobody = { id: '', now: 'main', servers: [], copies: [], missing: [] } as unknown as Project
