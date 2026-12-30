import { useState } from 'react'
import { useSubmit } from '../hooks'
import { api } from '../lib/api'
import { messageBytes, mockFrom } from '../lib/captures'
import { optionLabels } from '../lib/labels'
import { t } from '../lib/lang'
import type { FieldErrors } from '../lib/problems'
import { bytes } from '../lib/requests'
import type { CaptureDetail, Mock, Site } from '../lib/types'
import { navigate } from '../router'
import { useApp } from '../state'
import { Button, CodeInput, Field, NumberInput, Select, Text } from '../ui/controls'
import { HeaderPairs } from '../ui/lists'
import { FormDialog } from '../ui/overlay'
import { RuleList } from './rule-list'

const usual = ['GET', 'POST', 'PUT', 'PATCH', 'DELETE']
const fresh = (): Mock => ({ off: false, method: 'GET', path: '', status: 200, headers: [{ name: 'Content-Type', value: 'application/json' }], body: '', base64: false, delay: '' })

export const sizeOf = (m: Mock): number => (m.base64 ? messageBytes(m.body).length : new TextEncoder().encode(m.body).length)

interface MockFieldsProps {
  value: Mock
  error: (name: string) => string | undefined
  onChange: (part: Partial<Mock>) => void
}

/** 上面是什麼樣的請求，下面是要回什麼。 */
function MockFields({ value: m, error, onChange }: MockFieldsProps) {
  const methods = [['', t('全部')] as const, ...[...new Set([...usual, m.method])].filter(Boolean).map((name) => [name, name] as const)]
  return (
    <div className="stacked">
      <h3>{t('請求')}</h3>
      <div className="line">
        <Field label={t('方法')} error={error('method')}>
          {(p) => <Select {...p} value={m.method} options={methods} onChange={(method) => onChange({ method })} />}
        </Field>
        <Field label={t('路徑')} error={error('path')}>
          {(p) => <Text {...p} className="mono" value={m.path} placeholder="/api/users/*" autoCapitalize="none" onChange={(path) => onChange({ path })} />}
        </Field>
      </div>
      <p className="fine">{t('* 代表任意內容。路徑包含 ? 時，才會比對查詢參數。')}</p>
      <h3>{t('回應')}</h3>
      <div className="line">
        <Field label={t('狀態碼')} error={error('status')}>
          {(p) => <NumberInput {...p} min={200} max={599} value={m.status} onChange={(status) => onChange({ status })} />}
        </Field>
        <Field label={t('延遲')} error={error('delay')}>
          {(p) => <Text {...p} className="input-short" value={m.delay} placeholder={t('例如 500ms')} onChange={(delay) => onChange({ delay })} />}
        </Field>
      </div>
      <Field label={t('標頭')}>
        <HeaderPairs values={m.headers} errors={(i, part) => error(`headers[${i}].${part}`)} make={() => ({ name: '', value: '' })} onChange={(headers) => onChange({ headers })} />
      </Field>
      {m.base64 ? (
        <Field label={t('內容')} error={error('body')}>
          <div className="row">
            <span>{t('二進位內容，{size}', bytes(sizeOf(m)))}</span>
            <Button className="btn-small" onClick={() => onChange({ base64: false, body: '' })}>
              {t('改為文字')}
            </Button>
          </div>
        </Field>
      ) : (
        <Field label={t('內容')} error={error('body')}>
          {(p) => <CodeInput {...p} value={m.body} onChange={(body) => onChange({ body })} />}
        </Field>
      )}
    </div>
  )
}

/** 把看到的回應存成網域的假回應，放在最前面，才不會被別的先回答。 */
export function SaveMock({ detail, content, home, onClose }: { detail: CaptureDetail; content: Uint8Array; home: Site; onClose: () => void }) {
  const { refresh, notify } = useApp()
  const [mock, setMock] = useState(() => mockFrom(detail, content))
  const site = { ...home, options: { ...home.options, mocks: [mock, ...home.options.mocks] } }
  const { form, busy, errors, submit } = useSubmit([home.id], { value: mock, ask: () => [api.check('site', { site })] })
  const save = () =>
    submit(async () => {
      const saved = home.id ? await api.updateSite({ site }) : await api.createSite({ site })
      await refresh()
      notify(t('已存成假回應'), 'ok', { label: t('開啟設定'), run: () => navigate(`/site/${saved.id}/try`) })
      onClose()
    })
  return (
    <FormDialog title={t('存成假回應')} wide submit={t('儲存')} form={form} busy={busy} errors={errors} onSubmit={() => void save()} onClose={onClose}>
      <p className="fine">{t('符合條件的請求直接傳回這個內容，不會送到伺服器。可在{domain}的「模擬」修改。', home.domains[0] ?? '')}</p>
      <MockFields value={mock} error={(name) => errors[`options.mocks[0].${name}`]} onChange={(part) => setMock((old) => ({ ...old, ...part }))} />
    </FormDialog>
  )
}

export const MockList = ({ values, errors, onChange }: { values: Mock[]; errors: FieldErrors; onChange: (mocks: Mock[]) => void }) => (
  <RuleList
    title={optionLabels().mocks}
    tip={t('符合條件的請求直接傳回指定內容，不會送到伺服器。')}
    values={values}
    columns={[
      [t('請求'), (m) => <code>{`${m.method} ${m.path}`.trim()}</code>],
      [t('狀態碼'), (m) => m.status],
      [t('內容'), (m) => bytes(sizeOf(m))],
    ]}
    nameOf={(m) => `${m.method} ${m.path}`.trim()}
    fresh={fresh}
    isReady={(m) => m.path.trim() !== ''}
    titles={[t('新增假回應'), t('編輯假回應')]}
    wide
    field="mocks"
    errors={errors}
    edit={(m, change, error) => <MockFields value={m} error={error} onChange={change} />}
    onChange={onChange}
  />
)
