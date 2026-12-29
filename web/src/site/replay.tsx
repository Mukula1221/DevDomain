import { useId, useState } from 'react'
import { useSubmit } from '../hooks'
import { api } from '../lib/api'
import { plainText } from '../lib/captures'
import { t } from '../lib/lang'
import type { CaptureDetail, HeaderPair } from '../lib/types'
import { Button, CodeInput, Field, Text } from '../ui/controls'
import { HeaderPairs } from '../ui/lists'
import { Dialog } from '../ui/overlay'

const hidden = '••••••'
/** 由 DevDomain 自己加的，改了也沒有用。 */
const automatic = /^(host|content-length|connection|keep-alive|proxy-connection|transfer-encoding|te|trailer|upgrade|forwarded|x-forwarded-(for|host|proto))$/i

/** was 是遮起來的原本內容，沒有改的話就照原本的送。 */
type Line = HeaderPair & { was?: string }

export const linesOf = (d: CaptureDetail): Line[] => (d.requestHeaders ?? []).filter((h) => !automatic.test(h.name)).map(({ name, value, secret }) => (secret ? { name, value: hidden, was: value } : { name, value }))
export const headersOf = (lines: Line[]): HeaderPair[] => lines.filter((h) => h.name.trim() || h.value).map(({ name, value, was }) => ({ name, value: value === hidden && was !== undefined ? was : value }))

/** 「改一改再送」。網域不能改，只能送到自己的網域。 */
export function ReplayDialog({ detail, content, onSent, onClose }: { detail: CaptureDetail; content: Uint8Array; onSent: (id: string) => Promise<void>; onClose: () => void }) {
  const { form, busy, errors, submit } = useSubmit()
  const text = plainText(content)
  const [draft, setDraft] = useState(() => ({ method: detail.method, uri: detail.uri, headers: linesOf(detail), body: text ?? '' }))
  const set = (part: Partial<typeof draft>) => setDraft((old) => ({ ...old, ...part }))
  const id = useId()
  const send = () =>
    submit(async () => {
      const { method, uri, headers, body } = draft
      await onSent(await api.replay(detail.uuid, { method, uri, headers: headersOf(headers), body: body === (text ?? '') ? null : body })) // 沒有改的照原本的送，不是文字的才不會變
      onClose()
    })
  return (
    <Dialog
      title={t('改一改再送')}
      wide
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>{t('取消')}</Button>
          <Button tone="fill" type="submit" form={id} busy={busy}>
            {t('送出')}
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
          void send()
        }}
      >
        {errors.other && (
          <p className="form-error" role="alert" tabIndex={-1}>
            {errors.other}
          </p>
        )}
        <div className="fields">
          <Field label={t('方法')}>{(p) => <Text {...p} className="input-short" value={draft.method} autoCapitalize="characters" onChange={(method) => set({ method })} />}</Field>
          <Field label={t('路徑和參數')}>{(p) => <Text {...p} className="mono" value={draft.uri} autoCapitalize="none" onChange={(uri) => set({ uri })} />}</Field>
          <Field label={t('標頭')}>
            <HeaderPairs values={draft.headers} errors={() => undefined} make={() => ({ name: '', value: '' })} onChange={(headers) => set({ headers })} />
          </Field>
          <Field label={t('內容')} tip={text === null ? t('原本的不是文字，不改就照原本的送。') : undefined}>
            {(p) => (
              <div className="tall">
                <CodeInput {...p} value={draft.body} onChange={(body) => set({ body })} />
              </div>
            )}
          </Field>
        </div>
      </form>
    </Dialog>
  )
}
