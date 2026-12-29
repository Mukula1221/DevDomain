import { Plus, Trash2 } from 'lucide-react'
import { useId, useState } from 'react'
import { createPortal } from 'react-dom'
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
import { Button, CodeInput, Field, IconButton, NumberInput, Select, Text } from '../ui/controls'
import { HeaderPairs } from '../ui/lists'
import { Dialog } from '../ui/overlay'

const usual = ['GET', 'POST', 'PUT', 'PATCH', 'DELETE']
const fresh = (): Mock => ({ off: false, method: 'GET', path: '', status: 200, headers: [{ name: 'Content-Type', value: 'application/json' }], body: '', base64: false, delay: '' })

export const sizeOf = (m: Mock): number => (m.base64 ? messageBytes(m.body).length : new TextEncoder().encode(m.body).length)

interface MockFieldsProps {
  value: Mock
  /** 錯誤的欄位名稱前面那一段，例如 options.mocks[0]. */
  at: string
  errors: FieldErrors
  onChange: (part: Partial<Mock>) => void
}

function MockFields({ value: m, at, errors, onChange }: MockFieldsProps) {
  const err = (name: string) => errors[at + name]
  const methods = [['', t('全部的方法')] as const, ...[...new Set([...usual, m.method])].filter(Boolean).map((name) => [name, name] as const)]
  return (
    <div className="fields">
      <Field label={t('方法')} error={err('method')}>
        {(p) => <Select {...p} value={m.method} options={methods} onChange={(method) => onChange({ method })} />}
      </Field>
      <Field label={t('路徑')} tip={t('* 代表任何內容。寫了 ? 才會連後面的參數一起比。')} error={err('path')}>
        {(p) => <Text {...p} className="mono" value={m.path} placeholder={'\u200e/api/users/*'} autoCapitalize="none" onChange={(path) => onChange({ path })} />}
      </Field>
      <Field label={t('狀態碼')} error={err('status')}>
        {(p) => <NumberInput {...p} min={200} max={599} value={m.status} onChange={(status) => onChange({ status })} />}
      </Field>
      <Field label={t('標頭')}>
        <HeaderPairs values={m.headers} errors={(i, part) => err(`headers[${i}].${part}`)} make={() => ({ name: '', value: '' })} onChange={(headers) => onChange({ headers })} />
      </Field>
      {m.base64 ? (
        <Field label={t('內容')} error={err('body')}>
          <div className="row">
            <span>{t('不是文字，{size}', bytes(sizeOf(m)))}</span>
            <Button className="btn-small" onClick={() => onChange({ base64: false, body: '' })}>
              {t('改寫文字')}
            </Button>
          </div>
        </Field>
      ) : (
        <Field label={t('內容')} error={err('body')}>
          {(p) => (
            <div className="tall">
              <CodeInput {...p} value={m.body} onChange={(body) => onChange({ body })} />
            </div>
          )}
        </Field>
      )}
      <Field label={t('等多久才回應')} error={err('delay')}>
        {(p) => <Text {...p} className="input-short" value={m.delay} placeholder={t('不用等')} onChange={(delay) => onChange({ delay })} />}
      </Field>
    </div>
  )
}

/** 把看到的回應存成網域的假回應，放在最前面，才不會被別的先回答。 */
export function SaveMock({ detail, content, home, onClose }: { detail: CaptureDetail; content: Uint8Array; home: Site; onClose: () => void }) {
  const { refresh, notify } = useApp()
  const { form, busy, errors, submit } = useSubmit([home.id])
  const [mock, setMock] = useState(() => mockFrom(detail, content))
  const id = useId()
  const save = () =>
    submit(async () => {
      const site = { ...home, options: { ...home.options, mocks: [mock, ...home.options.mocks] } }
      const saved = home.id ? await api.updateSite({ site }) : await api.createSite({ site })
      await refresh()
      notify(t('已存成假回應'), 'ok', { label: t('打開設定'), run: () => navigate(`/site/${saved.id}`) })
      onClose()
    })
  return (
    <Dialog
      title={t('存成假回應')}
      wide
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>{t('取消')}</Button>
          <Button tone="fill" type="submit" form={id} busy={busy}>
            {t('儲存')}
          </Button>
        </>
      }
    >
      <form
        id={id}
        ref={form}
        className="form"
        noValidate
        onSubmit={(e) => {
          e.preventDefault()
          void save()
        }}
      >
        {errors.other && (
          <p className="form-error" role="alert" tabIndex={-1}>
            {errors.other}
          </p>
        )}
        <p className="fine">{t('符合的請求會直接回這個，不會問伺服器。在{domain}的「設定」可以改和關掉。', home.domains[0] ?? '')}</p>
        <MockFields value={mock} at="options.mocks[0]." errors={errors} onChange={(part) => setMock((old) => ({ ...old, ...part }))} />
      </form>
    </Dialog>
  )
}

/** 網域的「設定」裡的假回應。一個一列，按「編輯」才看得到全部的欄位，改完跟其他設定一起儲存。 */
export function MockList({ values, errors, onChange }: { values: Mock[]; errors: FieldErrors; onChange: (mocks: Mock[]) => void }) {
  const [open, setOpen] = useState<number>()
  const set = (i: number, part: Partial<Mock>) => onChange(values.map((old, j) => (j === i ? { ...old, ...part } : old)))
  const editing = open === undefined ? undefined : values[open]
  return (
    <Field label={optionLabels().mocks} tip={t('符合的請求直接回這裡寫的，不會問伺服器。有好幾個符合時用前面的。')}>
      <div className="stack">
        {values.map((m, i) => {
          const name = `${m.method} ${m.path}`.trim() || t('第{number}個假回應', i + 1)
          const error = Object.entries(errors).find(([field]) => field.startsWith(`options.mocks[${i}].`))?.[1]
          return (
            <div key={i}>
              <div className="mock-row">
                <input type="checkbox" checked={!m.off} aria-label={t('使用{name}', name)} aria-invalid={error ? true : undefined} onChange={(e) => set(i, { off: !e.target.checked })} />
                <code>{name}</code>
                <small>{m.status}</small>
                <small>{bytes(sizeOf(m))}</small>
                <Button className="btn-small" aria-label={t('編輯{name}', name)} onClick={() => setOpen(i)}>
                  {t('編輯')}
                </Button>
                <IconButton label={t('移除{name}', name)} onClick={() => onChange(values.filter((_, j) => j !== i))}>
                  <Trash2 />
                </IconButton>
              </div>
              {error && <p className="error">{error}</p>}
            </div>
          )
        })}
        <Button
          tone="quiet"
          className="add"
          onClick={() => {
            onChange([...values, fresh()])
            setOpen(values.length)
          }}
        >
          <Plus />
          {t('加假回應')}
        </Button>
      </div>
      {/* 在表單裡面按 Enter 會把整個網域存起來，所以放到外面 */}
      {editing &&
        createPortal(
          <Dialog title={t('假回應')} wide onClose={() => setOpen(undefined)} footer={<Button onClick={() => setOpen(undefined)}>{t('完成')}</Button>}>
            <MockFields value={editing} at={`options.mocks[${open}].`} errors={errors} onChange={(part) => set(open!, part)} />
          </Dialog>,
          document.body,
        )}
    </Field>
  )
}
