import { optionLabels } from '../lib/labels'
import { t } from '../lib/lang'
import type { FieldErrors } from '../lib/problems'
import { bytes } from '../lib/requests'
import type { ErrorPage } from '../lib/types'
import { CodeInput, Field, Select, Text } from '../ui/controls'
import { RuleList } from './rule-list'

const kinds = () => [['path', t('網站頁面')] as const, ['body', t('自訂 HTML')] as const]
const kindOf = (p: ErrorPage) => (p.path === '' ? 'body' : 'path')

/** 某些狀態碼時換成自己的網頁：網站裡的一頁，或直接寫在這裡。 */
export const ErrorPages = ({ values, errors, onChange }: { values: ErrorPage[]; errors: FieldErrors; onChange: (pages: ErrorPage[]) => void }) => (
  <RuleList
    title={optionLabels().errorPages}
    tip={t('瀏覽器收到指定的錯誤時，改為顯示自訂頁面。')}
    values={values}
    columns={[
      [t('狀態碼'), (p) => p.status],
      [
        t('顯示內容'),
        (p) => (
          <>
            {kinds().find(([kind]) => kind === kindOf(p))![1]} {p.path ? <code>{p.path}</code> : <small>{bytes(new TextEncoder().encode(p.body).length)}</small>}
          </>
        ),
      ],
    ]}
    nameOf={(p) => p.status}
    fresh={() => ({ off: false, status: '404', path: '/404.html', body: '' })}
    isReady={(p) => p.status.trim() !== '' && (p.path !== '' || p.body.trim() !== '')}
    titles={[t('新增錯誤頁'), t('編輯錯誤頁')]}
    wide
    field="errorPages"
    errors={errors}
    edit={(p, change, error) => (
      <div className="stacked">
        <div className="line">
          <Field label={t('狀態碼')} error={error('status')}>
            {(f) => <Text {...f} className="input-short" placeholder="404" value={p.status} onChange={(status) => change({ status })} />}
          </Field>
          <Field label={t('顯示內容')}>{(f) => <Select {...f} value={kindOf(p)} options={kinds()} onChange={(next) => change({ path: next === 'path' ? '/404.html' : '' })} />}</Field>
        </div>
        {kindOf(p) === 'path' ? (
          <Field label={t('路徑')} error={error('path')}>
            {(f) => <Text {...f} className="mono" value={p.path} autoCapitalize="none" onChange={(path) => change({ path: path || '/' })} />}
          </Field>
        ) : (
          <Field label="HTML" error={error('body')}>
            {(f) => <CodeInput {...f} least={8} value={p.body} placeholder="<h1>404</h1>" onChange={(body) => change({ body })} />}
          </Field>
        )}
      </div>
    )}
    onChange={onChange}
  />
)
