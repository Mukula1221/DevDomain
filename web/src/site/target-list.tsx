import { ArrowDown, ArrowUp, Plus, Trash2 } from 'lucide-react'
import { actionLabels } from '../lib/labels'
import { t } from '../lib/lang'
import { retarget, shareOf, targetStatus, withShare } from '../lib/targets'
import type { Action } from '../lib/types'
import { useApp } from '../state'
import { Button, Check, IconButton, NumberInput, Text } from '../ui/controls'
import { Dot } from '../ui/page'

interface Props {
  id: string
  value: Action
  /** 哪一筆網域，看每個目標現在好不好。 */
  site: string
  /** 怎麼分。照順序時才能調順序，輪流時才能填比重。 */
  balance: string
  onChange: (part: Partial<Action>) => void
  'aria-invalid'?: true
  'aria-describedby'?: string
}

/** 要送去的伺服器，可以填好幾個。填了兩個以上，下面多一行：現在好不好、分多少、要不要先不用。 */
export function TargetList({ id, value, site, balance, onChange, ...aria }: Props) {
  const { state } = useApp()
  const rows = value.targets.length > 0 ? value.targets : ['']
  const several = rows.length > 1
  const label = actionLabels().targets
  const move = (at: number, to: number) => onChange({ targets: rows.map((old, i) => (i === at ? rows[to]! : i === to ? rows[at]! : old)) })
  return (
    <div className="stack">
      {rows.map((target, i) => {
        const name = target || `${label} ${i + 1}`
        const share = shareOf(value, target)
        const status = several && state!.reach[target] ? targetStatus(state!, site, value, target) : undefined
        return (
          <div className="target" key={i}>
            <div className="row row-tight">
              <Text id={i === 0 ? id : undefined} aria-label={i === 0 ? undefined : `${label} ${i + 1}`} value={target} placeholder={i === 0 ? '5173' : ''} autoCapitalize="none" onChange={(to) => onChange(retarget(value, i, to))} {...aria} />
              {several && balance === 'first' && (
                <>
                  <IconButton label={t('把{name}往上移', name)} disabled={i === 0} onClick={() => move(i, i - 1)}>
                    <ArrowUp />
                  </IconButton>
                  <IconButton label={t('把{name}往下移', name)} disabled={i === rows.length - 1} onClick={() => move(i, i + 1)}>
                    <ArrowDown />
                  </IconButton>
                </>
              )}
              {several && (
                <IconButton label={t('移除{label} {number}', label, i + 1)} onClick={() => onChange({ targets: rows.filter((_, j) => j !== i) })}>
                  <Trash2 />
                </IconButton>
              )}
            </div>
            {several && (
              <div className="row target-more">
                {/* 先不用的，旁邊勾起來就看得出來 */}
                <span className="target-state">
                  {status && !share.off && (
                    <>
                      <Dot tone={status.tone} />
                      {status.text}
                    </>
                  )}
                </span>
                {balance === 'round_robin' && (
                  <label>
                    {t('比重')}
                    <NumberInput aria-label={t('{name}的比重', name)} min={1} max={100} value={share.weight} onChange={(weight) => onChange({ shares: withShare(value, target, { weight }) })} />
                  </label>
                )}
                <Check checked={share.off} label={t('先不用')} onChange={(off) => onChange({ shares: withShare(value, target, { off }) })} />
              </div>
            )}
          </div>
        )
      })}
      <Button tone="quiet" className="add" onClick={() => onChange({ targets: [...rows, ''] })}>
        <Plus />
        {t('再加一個目標')}
      </Button>
    </div>
  )
}
