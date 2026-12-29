import { optionLabels } from '../lib/labels'
import { t } from '../lib/lang'
import type { Options } from '../lib/types'
import { Field, NumberInput, Text } from '../ui/controls'

type Name = 'waitFor' | 'retryAfter' | 'failStatus' | 'healthPath' | 'healthEvery' | 'healthTimeout' | 'healthStatus'

/** 目標壞掉時怎麼辦。只有一個目標時沒有別的可以換，只能先等。 */
export function FailureFields({ options: o, split, error, onChange }: { options: Options; split: boolean; error: (name: string) => string | undefined; onChange: (part: Partial<Options>) => void }) {
  const text = (name: Name, placeholder: string, tip?: string) => (
    <Field label={optionLabels()[name]} tip={tip} error={error(name)}>
      {(p) => <Text {...p} className={name === 'healthPath' ? undefined : 'input-short'} value={o[name]} placeholder={placeholder} autoCapitalize="none" onChange={(v) => onChange({ [name]: v })} />}
    </Field>
  )
  return (
    <>
      {text('waitFor', t('不等'), t('重開的這段時間，請求先等著，不會直接失敗。'))}
      {split && (
        <>
          {text('retryAfter', '2s', t('壞掉的先跳過，過這麼久再試一次。'))}
          <Field label={optionLabels().maxFails} error={error('maxFails')}>
            {(p) => <NumberInput {...p} min={1} max={100} value={o.maxFails} onChange={(maxFails) => onChange({ maxFails })} />}
          </Field>
          {text('failStatus', t('只看有沒有回應'), t('例如 502 503。GET 會馬上換下一個目標再試。'))}
          {text('healthPath', t('不檢查'), t('例如 /healthz。每個目標都會定時去問，不正常就先跳過。'))}
          {o.healthPath.trim() && (
            <>
              {text('healthEvery', '10s')}
              {text('healthTimeout', '5s')}
              {text('healthStatus', '2xx')}
            </>
          )}
        </>
      )}
    </>
  )
}
