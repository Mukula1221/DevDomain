import { useState } from 'react'
import { api } from '../lib/api'
import { removalOf } from '../lib/groups'
import type { Item } from '../lib/items'
import { list, sentences, t } from '../lib/lang'
import { serverTitle } from '../lib/projects'
import type { ProjectServer } from '../lib/types'
import { hasUnsaved, navigate, usePath } from '../router'
import { useApp } from '../state'
import { Confirm } from '../ui/overlay'

interface Target {
  /** 一個網域，或整個專案。 */
  item: Item
  /** 只移除專案裡的這一個伺服器。 */
  only?: ProjectServer
}

/** 刪除的確認視窗。先列出會刪掉什麼，按下去才刪。視窗開著時狀態可能會變，每次都重算。 */
export function RemoveDialog({ item, only, onClose }: Target & { onClose: () => void }) {
  const { own, groups, run } = useApp()
  const path = usePath()
  const { sites, project, servers, whole, broken, running, others } = removalOf(item, { own, groups }, only && [only])
  const group = groups.find((g) => g.item.key === item.key)
  const what = only ? t('{name}的{server}', project!.name, serverTitle(project!, only)) : group ? t('專案{name}', project!.name) : item.domain
  const key = item.site ? `site:${item.site.id}` : `project:${project?.id}`
  const leaving = !only && (path === item.path || path.startsWith(`${item.path}/`)) // 正在看的就是要刪掉的
  const extra = only ? sites.flatMap((s) => s.domains) : group ? group.domains.map((d) => d.domain) : []

  const work = async () => {
    // 先停掉，不然移除之後馬上又會自己出現
    for (const r of running) await api.host.stop({ project: project!.id, ...r })
    for (const site of sites) await api.deleteSite(site.id)
    if (servers.length > 0) await api.host.forget(project!.id, whole ? [] : servers.map((s) => s.path))
    if (leaving) navigate(project && !whole ? `/project/${project.id}` : '/', { replace: true, discard: true })
  }
  const undo = () => {
    const [site] = sites
    void run('undo', () => api.createSite({ site: site!, position: own.findIndex((i) => i.site!.id === site!.id) }), { done: t('已復原{domain}', item.domain) })
  }
  const remove = () => run(key, work, { done: t('已刪除{what}', what), action: servers.length > 0 ? undefined : { label: t('復原'), run: undo } })
  return (
    <Confirm title={t('要刪除{what}嗎？', what)} confirm={t('刪除')} busyKey={key} onClose={onClose} onConfirm={remove}>
      <div className="stack">
        {servers.length === 0 && (
          <p>
            {sentences(t('將刪除{names}的設定，網址將無法開啟。', list(sites.flatMap((s) => s.domains))), project && t('專案{name}會保留。', project.name))}
          </p>
        )}
        {extra.length > 0 && <p>{only ? t('同時刪除使用這個伺服器的網域：{names}。', list(extra)) : t('同時刪除使用這個專案的網域：{names}。', list(extra))}</p>}
        {servers.length > 0 && !group && <p>{whole ? t('同時從清單移除專案{name}。', project!.name) : t('同時移除{name}的{names}。', project!.name, list(servers.map((s) => serverTitle(project!, s))))}</p>}
        {servers.length > 0 && <p>{t('將刪除啟動指令、環境變數和 log，無法復原。電腦上的資料夾不受影響，再次啟動伺服器時會重新顯示。')}</p>}
        {running.length > 0 && <p>{sentences(t('目前執行中，將先停止。'), others && t('包含非 DevDomain 啟動的伺服器。由 Visual Studio 啟動時，偵錯也會結束。'))}</p>}
        {broken.length > 0 && <p>{t('以下路徑規則將失效：{names}。', list(broken))}</p>}
        {leaving && hasUnsaved() && <p>{t('未儲存的修改將會遺失。')}</p>}
      </div>
    </Confirm>
  )
}

/** 刪除網域、專案，或專案裡的一個伺服器。都要先問。 */
export function useRemove(item: Item, only?: ProjectServer) {
  const [asking, setAsking] = useState(false)
  return {
    ask: () => setAsking(true),
    dialog: asking && <RemoveDialog item={item} only={only} onClose={() => setAsking(false)} />,
  }
}
