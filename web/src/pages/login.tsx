import { type FormEvent, useState } from 'react'
import { useSubmit } from '../hooks'
import { api } from '../lib/api'
import { t } from '../lib/lang'
import { useApp } from '../state'
import { Button, Field, Text } from '../ui/controls'
import { Copyable, Dialog } from '../ui/overlay'
import { Brand } from '../ui/page'

function LoginForm() {
  const { locked, unlock } = useApp()
  const { form, busy, errors, submit } = useSubmit()
  const [password, setPassword] = useState('')
  const send = (e: FormEvent) => {
    e.preventDefault()
    void submit(async () => {
      await api.login(password)
      await unlock()
    })
  }
  return (
    <form className="login" ref={form} onSubmit={send} noValidate>
      {errors.other && (
        <p className="form-error" role="alert" tabIndex={-1}>
          {errors.other}
        </p>
      )}
      <Field label={t('密碼')} error={errors.password}>
        {(p) => <Text {...p} type="password" autoComplete="current-password" autoFocus value={password} onChange={setPassword} />}
      </Field>
      <Button tone="fill" type="submit" busy={busy} disabled={!password}>
        {t('登入')}
      </Button>
      {locked && (
        <details>
          <summary>{t('忘記密碼')}</summary>
          <p>{t('在 DevDomain 的資料夾打開終端機，執行這一行會換一個新的密碼：')}</p>
          <Copyable label={t('重設密碼的指令')} text={locked} />
        </details>
      )}
    </form>
  )
}

/** 還沒登入時看到的。用到一半過期的，留著後面的畫面，改到一半的才不會不見。 */
export function Login({ over }: { over: boolean }) {
  if (over)
    return (
      <Dialog title={t('請重新登入')}>
        <LoginForm />
      </Dialog>
    )
  return (
    <main className="login-page">
      <title>{t('登入 - DevDomain')}</title>
      <h1 className="brand">
        <Brand />
      </h1>
      <LoginForm />
    </main>
  )
}