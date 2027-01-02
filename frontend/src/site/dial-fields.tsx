import { balances, dialLabels, verifyModes } from '../lib/labels'
import { t } from '../lib/lang'
import type { Options } from '../lib/types'
import { Field, Select } from '../ui/controls'

// 連到目標的設定，網域和 port 轉送都有。後端的規則在 backend/internal/config/target.go

interface Props<T> {
  value: T
  error?: string
  onChange: (value: T) => void
}

/** 要在好幾個目標之間怎麼分。port 轉送看不懂請求的內容，後面幾種不能用。 */
export function BalanceField({ value, error, forward, onChange }: Props<string> & { forward?: boolean }) {
  const all = balances()
  return (
    <Field label={dialLabels().balance} error={error}>
      {(p) => <Select<string> {...p} value={value} options={forward ? all.slice(0, 5) : all} onChange={onChange} />}
    </Field>
  )
}

export function VerifyField({ value, error, onChange }: Props<Options['verifyTarget']>) {
  return (
    <Field label={dialLabels().verifyTarget} tip={t('「自動」只驗證外部網站，不驗證本機。')} error={error}>
      {(p) => <Select {...p} value={value} options={verifyModes()} onChange={onChange} />}
    </Field>
  )
}
