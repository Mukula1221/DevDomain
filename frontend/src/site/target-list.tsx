import { ArrowDown, ArrowUp, Plus, Trash2 } from 'lucide-react'
import type { Status } from '../lib/items'
import { dialLabels } from '../lib/labels'
import { t } from '../lib/lang'
import { retarget, shareOf, withShare } from '../lib/targets'
import type { Pool } from '../lib/types'
import { Button, Check, IconButton, NumberInput, Text } from '../ui/controls'
import { Dot } from '../ui/page'

interface Props {
  id: string
  value: Pool
  /** 第一格的例子。 */
  placeholder: string
  /** 怎麼分。照順序時才能調順序，輪流時才能填比重。 */
  balance: string
  /** 某個目標現在好不好。還不知道是 undefined。 */
  statusOf: (target: string) => Status | undefined
  onChange: (part: Pool) => void
  'aria-invalid'?: true
  'aria-describedby'?: string
}

/** 要送去的地方，可以填好幾個。網域和 port 轉送用同一份。填了兩個以上，下面多一行：現在好不好、分多少、要不要停用。 */
export function TargetList({ id, value, placeholder, balance, statusOf, onChange, ...aria }: Props) {
  const rows = value.targets.length > 0 ? value.targets : ['']
  const several = rows.length > 1
  const label = dialLabels().targets
  const set = (part: Partial<Pool>) => onChange({ targets: value.targets, shares: value.shares, ...part })
  const move = (at: number, to: number) => set({ targets: rows.map((old, i) => (i === at ? rows[to]! : i === to ? rows[at]! : old)) })
  return (
    <div className="stack">
      {rows.map((target, i) => {
        const name = target || `${label} ${i + 1}`
        const share = shareOf(value, target)
        const status = several && !share.off ? statusOf(target) : undefined
        return (
          <div className="target" key={i}>
            <div className="row row-tight">
              <Text id={i === 0 ? id : undefined} aria-label={i === 0 ? undefined : `${label} ${i + 1}`} value={target} placeholder={i === 0 ? placeholder : ''} autoCapitalize="none" onChange={(to) => onChange(retarget(value, i, to))} {...aria} />
              {several && balance === 'first' && (
                <>
                  <IconButton label={t('上移{name}', name)} disabled={i === 0} onClick={() => move(i, i - 1)}>
                    <ArrowUp />
                  </IconButton>
                  <IconButton label={t('下移{name}', name)} disabled={i === rows.length - 1} onClick={() => move(i, i + 1)}>
                    <ArrowDown />
                  </IconButton>
                </>
              )}
              {several && (
                <IconButton label={t('移除{label} {number}', label, i + 1)} onClick={() => set({ targets: rows.filter((_, j) => j !== i) })}>
                  <Trash2 />
                </IconButton>
              )}
            </div>
            {several && (
              <div className="row target-more">
                <span className="target-state">
                  {status && (
                    <>
                      <Dot tone={status.tone} />
                      {status.text}
                    </>
                  )}
                </span>
                {balance === 'round_robin' && (
                  <label>
                    {t('比重')}
                    <NumberInput aria-label={t('{name}的比重', name)} min={1} max={100} value={share.weight} onChange={(weight) => set({ shares: withShare(value, target, { weight }) })} />
                  </label>
                )}
                <Check checked={share.off} label={t('停用')} onChange={(off) => set({ shares: withShare(value, target, { off }) })} />
              </div>
            )}
          </div>
        )
      })}
      <Button tone="quiet" className="add" onClick={() => set({ targets: [...rows, ''] })}>
        <Plus />
        {t('新增目標')}
      </Button>
    </div>
  )
}
