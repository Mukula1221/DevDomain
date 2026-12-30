import { Upload } from 'lucide-react'
import { type ChangeEvent, useRef, useState } from 'react'
import { useSubmit } from '../hooks'
import { api } from '../lib/api'
import { list, t } from '../lib/lang'
import { fullDate } from '../lib/time'
import type { OwnCert } from '../lib/types'
import { useApp } from '../state'
import { Button, CodeInput, Field } from '../ui/controls'
import { Dialog } from '../ui/overlay'

/** 選檔案或貼上自己的憑證。存到 DevDomain 之後，按「儲存」才會真的用。 */
export function PickCert({ onPick, onClose }: { onPick: (cert: OwnCert) => void; onClose: () => void }) {
  const { form, busy, errors, submit } = useSubmit()
  const file = useRef<HTMLInputElement>(null)
  const [text, setText] = useState('')
  const pick = async (e: ChangeEvent<HTMLInputElement>) => {
    const parts = await Promise.all([...(e.target.files ?? [])].map((f) => f.text()))
    e.target.value = ''
    if (parts.length > 0) setText(parts.map((p) => p.trim() + '\n').join(''))
  }
  const save = () =>
    submit(async () => {
      onPick(await api.addCert(text))
      onClose()
    })
  return (
    <Dialog
      title={t('使用自訂憑證')}
      onClose={onClose}
      wide
      footer={
        <>
          <Button onClick={onClose}>{t('取消')}</Button>
          <Button tone="fill" busy={busy} disabled={!text.trim()} onClick={() => void save()}>
            {t('使用憑證')}
          </Button>
        </>
      }
    >
      <form className="own-cert" ref={form} onSubmit={(e) => e.preventDefault()}>
        <p>{t('選擇憑證和私鑰檔案，或貼上 PEM 格式的內容。')}</p>
        <Button onClick={() => file.current?.click()}>
          <Upload />
          {t('選擇檔案')}
        </Button>
        <input ref={file} type="file" multiple accept=".pem,.crt,.cer,.key,.txt" hidden onChange={(e) => void pick(e)} />
        <Field label={t('憑證和私鑰')} error={errors['options.cert'] ?? errors.other}>
          {(p) => <CodeInput {...p} least={8} value={text} placeholder={'-----BEGIN CERTIFICATE-----\n…\n-----BEGIN PRIVATE KEY-----'} onChange={setText} />}
        </Field>
      </form>
    </Dialog>
  )
}

/** 網域用哪一張憑證。 */
export function CertField({ value, error, onChange }: { value: string; error?: string; onChange: (cert: string) => void }) {
  const { state } = useApp()
  const [open, setOpen] = useState(false)
  const [picked, setPicked] = useState<OwnCert | null>(null) // 剛選好、還沒儲存的，後端的狀態裡沒有
  const cert = state!.certs[value] ?? (picked?.id === value ? picked : undefined)
  const says = !value
    ? t('由 DevDomain 簽發')
    : !cert || cert.broken
      ? t('無法讀取自訂憑證，暫時使用 DevDomain 簽發的憑證')
      : t('{names}，由{issuer}簽發，{date}到期', list(cert.names), cert.issuer || '?', fullDate(cert.notAfter))
  return (
    <>
      <Field label={t('憑證')} error={error}>
        <div className="row cert-row">
          <span>{says}</span>
          <Button className="btn-small" onClick={() => setOpen(true)}>
            {t('更換')}
          </Button>
          {value && (
            <Button className="btn-small" onClick={() => onChange('')}>
              {t('改用 DevDomain 憑證')}
            </Button>
          )}
        </div>
      </Field>
      {open && (
        <PickCert
          onPick={(got) => {
            setPicked(got)
            onChange(got.id)
          }}
          onClose={() => setOpen(false)}
        />
      )}
    </>
  )
}
