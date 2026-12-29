import { Plus, Trash2 } from 'lucide-react'
import { optionLabels } from '../lib/labels'
import { t } from '../lib/lang'
import type { FieldErrors } from '../lib/problems'
import type { ErrorPage } from '../lib/types'
import { Button, CodeInput, Field, IconButton, Select, Text } from '../ui/controls'

/** 某些狀態碼時換成自己的網頁：網站裡的一頁，或直接寫在這裡。 */
export function ErrorPages({ values, errors, onChange }: { values: ErrorPage[]; errors: FieldErrors; onChange: (pages: ErrorPage[]) => void }) {
  const set = (i: number, part: Partial<ErrorPage>) => onChange(values.map((old, j) => (j === i ? { ...old, ...part } : old)))
  const kinds = [['path', t('網站裡的一頁')] as const, ['body', t('直接寫')] as const]
  return (
    <Field label={optionLabels().errorPages} tip={t('只換給瀏覽器看的網頁，程式收到的照原樣。DevDomain 自己的提示頁不會換掉。')}>
      <div className="stack">
        {values.map((p, i) => {
          const err = (name: string) => errors[`options.errorPages[${i}].${name}`]
          const error = err('status') ?? err('path') ?? err('body')
          const kind = p.path === '' ? 'body' : 'path'
          return (
            <div key={i} className="replace-row">
              <div className="row row-tight header-row">
                <input type="checkbox" checked={!p.off} aria-label={t('使用第{number}條', i + 1)} onChange={(e) => set(i, { off: !e.target.checked })} />
                <Text aria-label={t('狀態碼')} placeholder="404" value={p.status} aria-invalid={err('status') ? true : undefined} onChange={(status) => set(i, { status })} />
                <Select aria-label={t('換成')} value={kind} options={kinds} onChange={(next) => set(i, { path: next === 'path' ? '/404.html' : '' })} />
                <IconButton label={t('移除第{number}條', i + 1)} onClick={() => onChange(values.filter((_, j) => j !== i))}>
                  <Trash2 />
                </IconButton>
              </div>
              {kind === 'path' ? (
                <Text className="mono" aria-label={t('網站裡的一頁')} value={p.path} autoCapitalize="none" aria-invalid={err('path') ? true : undefined} onChange={(path) => set(i, { path: path || '/' })} />
              ) : (
                <CodeInput aria-label={t('內容')} value={p.body} placeholder="<h1>404</h1>" aria-invalid={err('body') ? true : undefined} onChange={(body) => set(i, { body })} />
              )}
              {error && <p className="error">{error}</p>}
            </div>
          )
        })}
        <Button tone="quiet" className="add" onClick={() => onChange([...values, { off: false, status: '404', path: '/404.html', body: '' }])}>
          <Plus />
          {t('加一條')}
        </Button>
      </div>
    </Field>
  )
}
