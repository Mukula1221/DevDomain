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
      title={t('用自己的憑證')}
      onClose={onClose}
      wide
      footer={
        <>
          <Button onClick={onClose}>{t('取消')}</Button>
          <Button tone="fill" busy={busy} disabled={!text.trim()} onClick={() => void save()}>
            {t('使用這張憑證')}
          </Button>
        </>
      }
    >
      <form className="own-cert" ref={form} onSubmit={(e) => e.preventDefault()}>
        <p>{t('選憑證和私鑰的檔案，可以一次選兩個。也可以把內容都貼在下面，要 PEM 格式。')}</p>
        <Button onClick={() => file.current?.click()}>
          <Upload />
          {t('選檔案')}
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
    ? t('DevDomain 簽的')
    : !cert || cert.broken
      ? t('自己的憑證讀不出來，先用 DevDomain 簽的')
      : t('自己的：{names}，{issuer}簽的，{date}到期', list(cert.names), cert.issuer || '?', fullDate(cert.notAfter))
  return (
    <>
      <Field label={t('憑證')} error={error}>
        <div className="stack">
          <p>{says}</p>
          <div className="row row-tight">
            <Button onClick={() => setOpen(true)}>{value ? t('換一張') : t('用自己的憑證')}</Button>
            {value && <Button onClick={() => onChange('')}>{t('改回 DevDomain 簽的')}</Button>}
          </div>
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
