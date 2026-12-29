import { type FormEvent, useState } from 'react'
import { useSubmit } from '../hooks'
import { api } from '../lib/api'
import { connections } from '../lib/connect'
import { t } from '../lib/lang'
import { useApp } from '../state'
import { Button, Field, Text } from '../ui/controls'
import { Copyable } from '../ui/overlay'

const none = { now: '', next: '', again: '' }

function Password({ on }: { on: boolean }) {
  const { refresh, notify } = useApp()
  const { form, busy, errors, submit } = useSubmit()
  const [typed, setTyped] = useState(none)
  const [differs, setDiffers] = useState(false)
  const save = (password: string, done: string) =>
    submit(async () => {
      await api.setPassword(typed.now, password)
      setTyped(none)
      await refresh()
      notify(done)
    })
  const send = (e: FormEvent) => {
    e.preventDefault()
    setDiffers(typed.next !== typed.again)
    if (typed.next === typed.again) void save(typed.next, on ? t('已改密碼，別的瀏覽器要重新登入') : t('已設定密碼'))
  }
  const box = (name: keyof typeof none, label: string, error?: string) => (
    <Field label={label} error={error}>
      {(p) => <Text {...p} type="password" autoComplete={name === 'now' ? 'current-password' : 'new-password'} value={typed[name]} onChange={(v) => setTyped({ ...typed, [name]: v })} />}
    </Field>
  )
  return (
    <section>
      <h2>{t('管理畫面的密碼')}</h2>
      <p>{on ? t('打開這個畫面要先輸入密碼。指令不用。') : t('設了之後，打開這個畫面要先輸入密碼。指令不用。')}</p>
      <form ref={form} onSubmit={send} noValidate>
        {errors.other && (
          <p className="form-error" role="alert" tabIndex={-1}>
            {errors.other}
          </p>
        )}
        <div className="fields">
          {on && box('now', t('現在的密碼'), errors.now)}
          {box('next', t('新密碼'), errors.password)}
          {box('again', t('再輸入一次'), differs ? t('兩次輸入的不一樣') : undefined)}
        </div>
        <div className="buttons">
          <Button type="submit" tone="fill" busy={busy} disabled={!typed.next || (on && !typed.now)}>
            {on ? t('改密碼') : t('設定密碼')}
          </Button>
          {on && (
            <>
              <Button disabled={!typed.now || busy} onClick={() => void save('', t('已拿掉密碼'))}>
                {t('拿掉密碼')}
              </Button>
              <Button onClick={() => void api.logout().then(() => location.reload())}>{t('登出')}</Button>
            </>
          )}
        </div>
      </form>
    </section>
  )
}

function Token({ exists }: { exists: boolean }) {
  const { state, run, isBusy } = useApp()
  const [token, setToken] = useState('')
  return (
    <section>
      <h2>{t('給程式用的 token')}</h2>
      <p>{t('AI 工具和 Prometheus 不會登入，要用 token。只能查專案、開關伺服器和讀統計，不能改設定。')}</p>
      <div className="buttons">
        <Button busy={isBusy('token')} onClick={() => void run('token', async () => setToken(await api.newToken()))}>
          {exists ? t('換一個新的 token') : t('產生 token')}
        </Button>
        {exists && (
          <Button busy={isBusy('drop-token')} onClick={() => void run('drop-token', async () => (await api.dropToken(), setToken('')), { done: t('已刪除 token') })}>
            {t('刪除 token')}
          </Button>
        )}
      </div>
      {token && (
        <div className="token">
          <p>{t('只有這次看得到，離開這一頁就不會再顯示。舊的 token 已經不能用了。')}</p>
          <Copyable label="token" text={token} />
          <dl className="connect">
            {connections(state!.app.uiPort, token).map(({ tool, text, link, note }) => (
              <div key={tool}>
                <dt>{tool}</dt>
                <dd>
                  {note}
                  {text && <Copyable label={t('{tool}的接法', tool)} text={text} />}
                  {link && (
                    <a className="btn btn-plain" href={link}>
                      {t('加到{tool}', tool)}
                    </a>
                  )}
                </dd>
              </div>
            ))}
          </dl>
        </div>
      )}
    </section>
  )
}

export function PasswordSettings() {
  const { on, token } = useApp().state!.login
  return (
    <>
      <Password on={on} />
      {on && <Token exists={token} />}
    </>
  )
}