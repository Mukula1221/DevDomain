import { Trash2 } from 'lucide-react'
import { type ReactNode, useState } from 'react'
import { t } from '../lib/lang'
import { useApp } from '../state'
import { Button } from '../ui/controls'
import { Confirm } from '../ui/overlay'

interface ClearProps {
  /** 清完要說什麼。 */
  done: string
  work: () => Promise<unknown>
  /** 清完之後重新讀。 */
  onDone: () => void
  /** 清掉就沒有了的，先問一次。 */
  ask?: { title: string; text: ReactNode }
}

/** 清掉現在看的這一種。 */
export function ClearButton({ done, work, onDone, ask }: ClearProps) {
  const { run, isBusy } = useApp()
  const [asking, setAsking] = useState(false)
  const clear = async () => {
    const ok = await run('clear', work, { done })
    if (ok) onDone()
    return ok
  }
  return (
    <>
      <Button busy={!ask && isBusy('clear')} onClick={() => (ask ? setAsking(true) : void clear())}>
        <Trash2 />
        {t('清除')}
      </Button>
      {ask && asking && (
        <Confirm title={ask.title} confirm={t('清除')} busyKey="clear" onClose={() => setAsking(false)} onConfirm={clear}>
          <p>{ask.text}</p>
        </Confirm>
      )}
    </>
  )
}
