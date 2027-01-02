import type { Unit } from '../lib/amounts'
import { optionLabels } from '../lib/labels'
import { t } from '../lib/lang'
import type { Options } from '../lib/types'
import { AmountField, Field, NumberInput, TextField } from '../ui/controls'


/** 目標連不到時怎麼辦。只有一個目標時沒有別的可以換，只能先等。 */
export function FailureFields({ options: o, split, error, onChange }: { options: Options; split: boolean; error: (name: string) => string | undefined; onChange: (part: Partial<Options>) => void }) {
  const text = (name: 'failStatus' | 'healthPath' | 'healthStatus', placeholder: string, tip?: string) => <TextField label={optionLabels()[name]} tip={tip} error={error(name)} wide={name === 'healthPath'} value={o[name]} placeholder={placeholder} onChange={(v) => onChange({ [name]: v })} />
  const amount = (name: 'waitFor' | 'retryAfter' | 'healthEvery' | 'healthTimeout', units: readonly Unit[], rest: { usual?: string; none?: string; tip?: string } = {}) => <AmountField {...rest} label={optionLabels()[name]} error={error(name)} value={o[name]} units={units} onChange={(v) => onChange({ [name]: v })} />
  return (
    <>
      {amount('waitFor', ['s', 'm'], { none: t('不等待'), tip: t('重新啟動期間，請求會等待，不會直接失敗。') })}
      {split && (
        <>
          {amount('retryAfter', ['ms', 's', 'm'], { usual: '2s', tip: t('無法連線的目標，經過這段時間後再次嘗試。') })}
          <Field label={optionLabels().maxFails} error={error('maxFails')}>
            {(p) => <NumberInput {...p} min={1} max={100} value={o.maxFails} onChange={(maxFails) => onChange({ maxFails })} />}
          </Field>
          {text('failStatus', t('不檢查'), t('例如 502 503。GET 請求會立即改用下一個目標。'))}
          {text('healthPath', t('不檢查'), t('定期檢查每個目標，異常時暫時略過，例如 /healthz。'))}
          {o.healthPath.trim() && (
            <>
              {amount('healthEvery', ['s', 'm'])}
              {amount('healthTimeout', ['ms', 's', 'm'])}
              {text('healthStatus', '2xx')}
            </>
          )}
        </>
      )}
    </>
  )
}
