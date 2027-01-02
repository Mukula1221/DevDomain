import { MoreHorizontal, Play, Settings, Square, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { api } from '../lib/api'
import { t } from '../lib/lang'
import { groupState } from '../lib/project-groups'
import type { ProjectGroup } from '../lib/types'
import { navigate, usePath } from '../router'
import { linkOf, useApp } from '../state'
import { Button, IconButton } from '../ui/controls'
import { Confirm, Menu } from '../ui/overlay'

/** 啟動和停止整個群組。start 沒有就是都開好了，stop 沒有就是沒在執行。 */
export function useGroupPower(group: ProjectGroup) {
  const { state, isBusy, run, notify } = useApp()
  const { missing } = groupState(group, state?.host.state?.projects ?? [])
  const key = `group:${group.id}`
  const start = () =>
    run(key, async () => {
      const { skipped } = await api.host.startGroup(group.id)
      for (const why of skipped) notify(why.message, 'bad', linkOf(why))
    })
  const stop = () =>
    run(key, async () => {
      const { kept } = await api.host.stopGroup(group.id)
      for (const { project, group: other } of kept) notify(t('已停止「{name}」。「{other}」還在使用{project}，所以{project}繼續執行。', group.name, other, project))
    })
  return { busy: isBusy(key), start: missing || !group.open ? start : undefined, stop: group.open ? stop : undefined }
}

/** 左邊清單那一列的，只有一個圖示。開著的時候是停止。 */
export function QuickGroup({ group }: { group: ProjectGroup }) {
  const { busy, start, stop } = useGroupPower(group)
  const spin = <span className="spin" aria-hidden="true" />
  return (
    <IconButton className="quick" label={stop ? t('停止群組{name}', group.name) : t('啟動群組{name}', group.name)} disabled={busy} onClick={stop ?? start}>
      {busy ? spin : stop ? <Square /> : <Play />}
    </IconButton>
  )
}

/** 總覽和群組頁的按鈕。 */
export function GroupActions({ group, small }: { group: ProjectGroup; small?: boolean }) {
  const { run } = useApp()
  const { busy, start, stop } = useGroupPower(group)
  const [asking, setAsking] = useState(false)
  const path = usePath()
  const here = path === `/group/${group.id}` || path === `/group/${group.id}/settings`
  const className = small ? 'btn-small' : ''
  const { name } = group
  const remove = () =>
    run(`group:${group.id}`, () => api.host.dropGroup(group.id), { done: t('已刪除{name}', name) }).then((ok) => {
      if (ok && here) navigate('/', { replace: true, discard: true })
      return ok
    })
  return (
    <>
      {start && (
        <Button className={className} aria-label={t('啟動群組{name}', name)} busy={busy} onClick={start}>
          {!busy && <Play />}
          {t('啟動')}
        </Button>
      )}
      {stop && (
        <Button className={className} aria-label={t('停止群組{name}', name)} busy={busy} onClick={stop}>
          {!busy && <Square />}
          {t('停止')}
        </Button>
      )}
      <Menu
        label={t('{name}的更多操作', name)}
        items={[
          here ? [] : [{ label: t('設定'), icon: <Settings />, run: () => navigate(`/group/${group.id}/settings`) }],
          [{ label: t('刪除'), icon: <Trash2 />, danger: true, run: () => setAsking(true) }],
        ]}
      >
        <MoreHorizontal />
      </Menu>
      {asking && (
        <Confirm title={t('要刪除群組「{name}」嗎？', name)} confirm={t('刪除')} busyKey={`group:${group.id}`} onClose={() => setAsking(false)} onConfirm={remove}>
          <p>{t('專案、container 和執行中的伺服器不受影響。')}</p>
        </Confirm>
      )}
    </>
  )
}
