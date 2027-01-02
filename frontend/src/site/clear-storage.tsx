import { useEffect, useState } from 'react'
import { api } from '../lib/api'
import { olderTimes, periodOf, noFilter } from '../lib/filter'
import { sentences, t } from '../lib/lang'
import { messageOf } from '../lib/problems'
import { bytes } from '../lib/requests'
import { onComputer, storageNames } from '../lib/storage'
import type { StorageCut, StorageKind } from '../lib/types'
import { useApp } from '../state'
import { Button, Field, Select } from '../ui/controls'
import { Dialog } from '../ui/overlay'

/** 清掉一種資料，先寫出會刪掉多少。 */
export function ClearStorage({ kind, onDone, onClose }: { kind: StorageKind; onDone: () => void; onClose: () => void }) {
  const { state, run, isBusy } = useApp()
  const [time, setTime] = useState('old:7d')
  const [now] = useState(Date.now) // 「7 天以前」從打開的時候算，先寫的和真的刪掉的才會一樣
  const [cut, setCut] = useState<StorageCut & { time: string }>()
  const [error, setError] = useState('')
  const { until } = periodOf({ ...noFilter, time }, now)
  useEffect(() => {
    let left = false
    api.storageCut(kind, until).then(
      (got) => left || (setCut({ ...got, time }), setError('')),
      (e) => left || setError(messageOf(e)),
    )
    return () => {
      left = true
    }
  }, [kind, until, time])
  const known = cut?.time === time ? cut : undefined
  const nothing = known && known.bytes === 0 && known.count <= 0
  const clear = async () => {
    if (!(await run('clear-storage', () => api.clearStorage(kind, until), { done: t('已清除') }))) return
    onDone()
    onClose()
  }
  const size = known && bytes(known.bytes)
  return (
    <Dialog
      title={t('清除{what}', storageNames()[kind])}
      onClose={onClose}
      footer={
        <>
          <Button data-first="" onClick={onClose}>
            {t('取消')}
          </Button>
          <Button tone="danger" disabled={!known || nothing} busy={isBusy('clear-storage')} onClick={() => void clear()}>
            {t('刪除')}
          </Button>
        </>
      }
    >
      <div className="fields" data-compact="">
        <Field label={t('範圍')}>{(p) => <Select {...p} value={time} options={[...olderTimes(), ['all', t('全部')]]} onChange={setTime} />}</Field>
      </div>
      {error ? (
        <p className="error" role="alert">
          {error}
        </p>
      ) : (
        <p role="status">
          {!known
            ? t('讀取中')
            : nothing
              ? t('沒有符合條件的資料。')
              : sentences(
                  known.count > 0 ? t('將刪除{count}筆，約{size}，無法復原。', known.count, size!) : t('將刪除約{size}，無法復原。', size!),
                  kind === 'servers' && t('執行中的伺服器 log 會保留。'),
                  kind === 'history' && t('目前的設定不受影響。'),
                  !!state!.host.state?.disk?.name && !onComputer(kind, state!) && t('空間會留給 DevDomain 重複使用，這台電腦的剩餘空間不會立即增加。'),
                )}
        </p>
      )}
    </Dialog>
  )
}
