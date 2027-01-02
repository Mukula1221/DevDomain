import { useEffect, useState } from 'react'
import { api } from '../lib/api'
import { overlaps } from '../lib/bundles'
import { list, t } from '../lib/lang'
import { messageOf } from '../lib/problems'
import type { CrateVolume, Need } from '../lib/types'
import { useApp } from '../state'
import { Check } from '../ui/controls'
import { Confirm } from '../ui/overlay'

interface PicksProps {
  volumes: CrateVolume[]
  chosen: string[]
  onChange: (chosen: string[]) => void
}

/** 要一起刪除的 volume。別的 container 也在用的不能選。 */
export const VolumePicks = ({ volumes, chosen, onChange }: PicksProps) => (
  <fieldset className="plain">
    <legend>{t('一起刪除 volume，裡面的資料無法復原：')}</legend>
    <div className="checks files">
      {volumes.map(({ name, path, users }) => (
        <Check
          key={name}
          checked={chosen.includes(name)}
          disabled={users.length > 0}
          label={name}
          tip={users.length > 0 ? t('{names}也在使用', list(users)) : path}
          onChange={(on) => onChange(on ? [...chosen, name] : chosen.filter((v) => v !== name))}
        />
      ))}
    </div>
  </fieldset>
)

/** 刪除停掉的 container，順便選要不要刪它的 volume。 */
export function RemoveCrates({ need, title, onClose, onDone }: { need: Need; title: string; onClose: () => void; onDone: () => void }) {
  const { state, run } = useApp()
  const [volumes, setVolumes] = useState<CrateVolume[]>()
  const [wrong, setWrong] = useState('')
  const [chosen, setChosen] = useState<string[]>([])
  const { engine, name, file, project } = need
  useEffect(() => {
    let left = false
    api.host.volumes({ engine, name, file, project }).then(
      (got) => left || setVolumes(got.volumes),
      (e: unknown) => left || setWrong(messageOf(e)),
    )
    return () => {
      left = true
    }
  }, [engine, name, file, project])
  const users = (state?.host.state?.groups ?? []).filter((g) => g.containers.some((c) => overlaps(c, need))).map((g) => g.name)
  const key = `remove:${engine}:${name}:${file}`
  return (
    <Confirm title={t('要刪除{name}嗎？', title)} confirm={t('刪除')} busyKey={key} onClose={onClose} onConfirm={() => run(key, () => api.host.removeContainer(need, chosen), { done: t('已刪除{name}', title) }).then((ok) => (onDone(), ok))}>
      <p>{file ? t('只刪除 container，啟動時會依 compose 檔重新建立。') : t('刪除後無法從 DevDomain 重新建立。')}</p>
      {users.length > 0 && <p>{t('啟動{names}時需要這個 container。', list(users))}</p>}
      {wrong ? <p className="form-error">{wrong}</p> : !volumes ? <p>{t('讀取中')}</p> : volumes.length > 0 && <VolumePicks volumes={volumes} chosen={chosen} onChange={setChosen} />}
    </Confirm>
  )
}
