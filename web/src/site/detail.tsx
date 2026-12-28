import { ArrowDown, ArrowLeftRight, ArrowUp, BookmarkPlus, Copy, CopyPlus, Ellipsis, ExternalLink, FolderOpen, RotateCw, Trash2, Undo2 } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useCopy, useEdit } from '../hooks'
import { api } from '../lib/api'
import { type Item, serverStatus, shortName } from '../lib/items'
import { type Tab, tabPath } from '../lib/places'
import { currentCopy, hostOf, mainServer, ours, serverTitle } from '../lib/projects'
import type { Project, Site } from '../lib/types'
import { navigate } from '../router'
import { useApp } from '../state'
import { Button, IconButton, OpenButton, Segmented, Switch } from '../ui/controls'
import { Confirm, Menu, type MenuItem } from '../ui/overlay'
import { Dot, Head, Tabs } from '../ui/page'
import { ServerLog } from './log'
import { Overview } from './overview'
import { Power, usePower } from './power'
import { ProjectForm } from './project-form'
import { Requests } from './requests'
import { SiteForm } from './site-form'

/** 把自動接上的專案存成自己新增的。接的是專案不是 port，所以啟動、切換分支照舊，欄位都用預設的。 */
function useKeep(project: Project | undefined) {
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

function ItemMenu({ item, onForget }: { item: Item; onForget: () => void }) {
  const { run, isBusy } = useApp()
  const copy = useCopy()
  const { site, project } = item
  const siteItems = useSiteItems(item)
  const now = project && currentCopy(project)
  const key = `project:${project?.id}`
  const keep = useKeep(project)
  const away = (project?.servers ?? [])
    .filter((s) => s.remote)
    .map((s) => {
      const name = project!.servers.length > 1 ? serverTitle(project!, s) : ''
      const flip = () => api.host.save({ ...project!, servers: project!.servers.map((x) => (x.path === s.path ? { ...x, away: !x.away } : x)) })
      return { label: s.away ? `${name}改回這台電腦` : `${name}改用 ${hostOf(s.remote)}`, icon: <ArrowLeftRight />, run: () => void run(key, flip) }
    })
  const power = usePower(project ?? nobody)
  return (
    <Menu
      label="更多操作"
      disabled={isBusy(key)}
      items={[
        [
          { label: '複製網址', icon: <Copy />, run: () => void copy(item.url, '已複製網址') },
          ...(project?.folders.length ? [{ label: '打開資料夾', icon: <FolderOpen />, run: () => void run('open', () => api.host.open(project.id, project.now)) }] : []),
          ...(project && ours(project).length > 0 ? [{ label: '重新啟動', icon: <RotateCw />, run: () => void power.restart() }] : []),
          ...away,
        ],
        project && !site ? [{ label: '存成自己新增的', icon: <BookmarkPlus />, run: () => void keep() }] : [],
        ...siteItems,
        // 還在跑的移除之後馬上又會出現，所以不給
        project && !site && !now ? [{ label: '從清單移除', icon: <Trash2 />, danger: true, run: onForget }] : [],
      ]}
    >
      <Ellipsis />
    </Menu>
  )
}

/** 沒有接到專案時，讓 hook 照樣可以呼叫。 */
const nobody = { id: '', now: 'main', servers: [], copies: [], missing: [] } as unknown as Project

/** 標題下面那一行：現在怎樣、用的是哪一份、啟動途中的最新一行 log。 */
function StatusLine({ item }: { item: Item }) {
  const now = item.project && currentCopy(item.project)
  const line = now?.servers.find((s) => s.line)?.line
  const several = (item.project?.folders.length ?? 0) > 1 || (item.project?.copies.length ?? 0) > 1
  const name = item.site?.name || item.project?.title
  return (
    <p className="status" data-tone={item.tone}>
      <Dot tone={item.tone} />
      <span>{item.text}</span>
      {now && several && <span className="status-copy">{now.branch && now.branch !== now.title ? `${now.title}（${now.branch}）` : now.title}</span>}
      {name && <span className="status-copy">{name}</span>}
      {line && <code>{line}</code>}
    </p>
  )
}

function OnOff({ item }: { item: Item }) {
  const { state, run, isBusy } = useApp()
  const { site, project } = item
  const key = site ? `site:${site.id}` : `project:${project!.id}`
  const all = state?.config?.paused ?? false // 這時候每個網域都不通，要從最上面的「全部啟動」恢復
  const on = !all && !site?.paused && !project?.off
  const flip = async (next: boolean) => {
    if (site) await api.siteAction(site.id, next ? 'start' : 'pause')
    if (project && project.off === next && (next || !project.only)) await api.host.save({ ...project, off: !next })
  }
  return <Switch checked={on} label={`${item.domain} 的開關`} title={all ? '全部網域都暫停中' : on ? '暫停這個網域' : '啟動這個網域'} busy={isBusy(key)} disabled={all} onChange={(next) => run(key, () => flip(next), { done: `${next ? '已啟動' : '已暫停'} ${item.domain}` })} />
}

function SettingsTab({ item }: { item: Item }) {
  const { isBusy } = useApp()
  const { site, project } = item
  const edit = useEdit()
  const [part, setPart] = useState<'site' | 'project'>(edit ? 'project' : 'site')
  useEffect(() => {
    if (edit) setPart('project')
  }, [edit])
  const keep = useKeep(project)
  if (!site)
    return (
      <>
        <ProjectForm project={project!} />
        <section>
          <h2>路徑規則、標頭、密碼</h2>
          <p>存成自己新增的就能設定。啟動、停止、切換分支照舊。</p>
          <Button busy={isBusy(`project:${project!.id}`)} onClick={keep}>
            <BookmarkPlus />
            存成自己新增的
          </Button>
        </section>
      </>
    )
  if (!project) return <SiteForm site={site} />
  return (
    <>
      <Segmented
        label="要改哪一部分"
        value={part}
        options={[
          ['site', '網域'],
          ['project', '專案'],
        ]}
        onChange={setPart}
      />
      {part === 'site' ? <SiteForm site={site} /> : <ProjectForm project={project} />}
    </>
  )
}

const titles: Record<Tab, string> = { overview: '總覽', log: 'log', requests: '連線', settings: '設定' }

/** 選到的那一個網域或專案，全部的資訊都在這裡。 */
export function Detail({ item, tab }: { item: Item; tab: Tab }) {
  const { run } = useApp()
  const copy = useCopy()
  const [forgetting, setForgetting] = useState(false)
  const { project } = item
  const list = (project ? ['overview', 'log', 'requests', 'settings'] : ['overview', 'requests', 'settings']) as Tab[]
  const shown = list.includes(tab) ? tab : 'overview'
  const short = shortName(item.domain)
  const main = project && mainServer(project)
  const working = item.tone !== 'paused' && (!main || serverStatus(project, main).tone === 'on')
  const forget = async () => {
    const done = await run(`project:${project!.id}`, () => api.host.forget(project!.id), { done: `已移除 ${project!.name}` })
    if (done) navigate('/', { replace: true })
    return done
  }
  return (
    <>
      <title>{`${short} - DevDomain`}</title>
      <Head
        title={
          <>
            <span className="domain">
              {short}
              {short !== item.domain && <small>.localhost</small>}
            </span>
            <IconButton label="複製網址" onClick={() => copy(item.url, '已複製網址')}>
              <Copy />
            </IconButton>
          </>
        }
        below={<StatusLine item={item} />}
      >
        <OpenButton url={item.url} tone={working ? 'fill' : 'plain'}>
          <ExternalLink />
          打開
        </OpenButton>
        {project && item.tone !== 'paused' && <Power project={project} />}
        <OnOff item={item} />
        <ItemMenu item={item} onForget={() => setForgetting(true)} />
      </Head>
      <Tabs label={item.domain} items={list.map((t) => ({ to: tabPath(item, t), title: titles[t], current: t === shown }))} />
      <div className="body" key={`${item.key}/${shown}`}>
        {shown === 'overview' && <Overview item={item} onForget={() => setForgetting(true)} />}
        {shown === 'log' && <ServerLog project={project!} />}
        {shown === 'requests' && <Requests item={item} />}
        {shown === 'settings' && <SettingsTab item={item} />}
      </div>
      {forgetting && project && (
        <Confirm title={`要從清單移除 ${project.name} 嗎？`} confirm="移除" busyKey={`project:${project.id}`} onClose={() => setForgetting(false)} onConfirm={forget}>
          <p>改過的設定和 log 會一起刪掉，不能復原。專案本身不會動到，再開 server 就會重新出現。</p>
        </Confirm>
      )}
    </>
  )
}
