import { useEffect, useState } from 'react'
import { api } from '../lib/api'
import { poll } from '../lib/poll'
import { addUsages, curve, type Usages } from '../lib/usage'

/** 跟清單一樣久問一次。 */
const EVERY = 5000

// 從入口進到詳細畫面時，線圖接著畫
let kept: Usages = { now: {}, past: {} }

/** 正在執行的 container 用了多少，畫面開著時才問。 */
export function useUsages(on: boolean): Usages {
  const [usages, setUsages] = useState(kept)
  useEffect(() => {
    if (!on) return
    return poll(async () => {
      try {
        kept = addUsages(kept, await api.host.usages())
      } catch {
        kept = { ...kept, now: {} } // 問不到就不寫數字，清單上會說明原因
      }
      setUsages(kept)
      return EVERY
    })
  }, [on])
  return usages
}

/** 這次打開頁面之後的變化。只有一次的結果時畫不出線。 */
export function Trend({ values, label }: { values: number[]; label: string }) {
  if (values.length < 2) return null
  const line = curve(values).map(([x, y], i) => `${i === 0 ? 'M' : 'L'}${x.toFixed(2)} ${(y * 40).toFixed(2)}`).join('')
  return (
    <svg className="trend" viewBox="0 0 100 40" preserveAspectRatio="none" role="img" aria-label={label}>
      <path className="fill" d={`${line}L100 40L0 40Z`} />
      <path d={line} />
    </svg>
  )
}
