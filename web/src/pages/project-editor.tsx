import { type FormEvent, useState } from 'react'
import { api } from '../lib/api'
import { currentOS } from '../lib/browser'
import { errorsFrom, type FieldErrors, messageOf } from '../lib/problems'
import { hostOf, serverTitle } from '../lib/projects'
import type { Project, ProjectServer } from '../lib/types'
import { Link } from '../router'
import { useApp } from '../state'
import { Button, Check, CodeInput, Field, NumberInput, Text } from '../ui/controls'
import { Dialog, useDiscard } from '../ui/overlay'
import { useTrust } from './trust'

const windows = currentOS() === 'windows'

export function ProjectEditor({ initial, others, onClose }: { initial: Project; others: Project[]; onClose: () => void }) {
  const { state, refresh, notify } = useApp()
  const [project, setProject] = useState(initial)
  const [errors, setErrors] = useState<FieldErrors>({})
  const [busy, setBusy] = useState(false)
  const trusted = useTrust(state!.app.trustUrl, project.redirect)
  const change = (part: Partial<Project>) => setProject((old) => ({ ...old, ...part }))
  const changeServer = (i: number, part: Partial<ProjectServer>) => change({ servers: project.servers.map((s, j) => (j === i ? { ...s, ...part } : s)) })
  const main = project.servers.find((s) => s.label === '' && initial.servers.some((x) => x.path === s.path && x.label === ''))
  const [close, question] = useDiscard(JSON.stringify(project) !== JSON.stringify(initial), onClose)

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setErrors({})
    try {
      // 清空的數字欄位不是數字，換成 0 讓後端說明範圍
      await api.host.save({ ...project, servers: project.servers.map((s) => ({ ...s, port: Number.isNaN(s.port) ? 0 : s.port })) })
      await refresh()
      notify(`已儲存 ${project.name}`)
      onClose()
    } catch (err) {
      setErrors(errorsFrom(err, project.id) ?? { other: messageOf(err) })
      setBusy(false)
    }
  }

  return (
    <Dialog
      kind="drawer"
      title={`編輯 ${initial.name}`}
      onClose={close}
      footer={
        <>
          <Button onClick={close}>取消</Button>
          <Button tone="fill" type="submit" form="project-form" busy={busy}>
            儲存
          </Button>
        </>
      }
    >
      <form id="project-form" onSubmit={submit} noValidate>
        {errors.other && (
          <p className="form-error" role="alert">
            {errors.other}
          </p>
        )}
        <div className="fields">
          <Field label="網域" error={errors.name} wide>
            {(p) => (
              <span className="with-suffix">
                <Text {...p} value={project.name} autoCapitalize="none" onChange={(name) => change({ name })} />
                <span className="suffix">.localhost</span>
              </span>
            )}
          </Field>
          {main && (
            <div className="field field-wide">
              <Check checked={project.redirect} label={`打開 http://localhost:${main.port || ''} 時，自動轉到 https 網域`} tip="專案要登入的話，先在登入服務登記 https 的網址。" onChange={(redirect) => change({ redirect })} />
              {trusted === false && (
                <p className="error">
                  這個瀏覽器還不信任憑證，轉過去會看到警告。<Link to="/cert">先處理憑證</Link>
                </p>
              )}
            </div>
          )}
        </div>
        {project.servers.map((s, i) => {
          const before = initial.servers[i]!
          return (
            <section className="server" key={s.path}>
              <h3>
                {serverTitle(initial, before)} <small>{s.path === '.' ? '' : s.path}</small>
              </h3>
              <div className="fields">
                {before.label && (
                  <Field label="網域" error={errors[`servers[${i}].label`]} wide>
                    {(p) => (
                      <span className="with-suffix">
                        <Text {...p} value={s.label} autoCapitalize="none" onChange={(label) => changeServer(i, { label })} />
                        <span className="suffix">.{project.name}.localhost</span>
                      </span>
                    )}
                  </Field>
                )}
                <Field label="平常的 port" tip="其他專案的設定檔裡寫的 port。切換分支時，這個 port 會跟著接過去。" error={errors[`servers[${i}].port`]}>
                  {(p) => <NumberInput {...p} min={1} max={65535} value={s.port} onChange={(port) => changeServer(i, { port })} />}
                </Field>
                <Field label="啟動指令" tip="port 會自動帶進去。要自己決定放在哪裡的話，寫 {port}。" wide error={errors[`servers[${i}].command`]}>
                  {(p) => <Text {...p} className="mono" value={s.command} placeholder={initial.guesses[s.path] || 'python app.py --port {port}'} onChange={(command) => changeServer(i, { command })} />}
                </Field>
                <Field label="環境變數" tip={`一行一個，可以引用原本的，例如 ${windows ? '%PATH%' : '$PATH'}。會用文字檔存在這台電腦，不要放密碼。`} wide error={errors[`servers[${i}].env`]}>
                  {(p) => <CodeInput {...p} value={s.env} placeholder={windows ? 'JAVA_HOME=C:\\jdk-21' : 'JAVA_HOME=/opt/jdk-21'} onChange={(env) => changeServer(i, { env })} />}
                </Field>
                {initial.servers.length > 1 && (
                  <div className="field field-wide">
                    <Check checked={!s.skip} label="啟動專案時一起啟動" onChange={(on) => changeServer(i, { skip: !on })} />
                  </div>
                )}
                <Field label="別台主機的網址" tip="例如測試環境。改用之後，這個 server 平常的 port 和網域都會轉過去。" wide error={errors[`servers[${i}].remote`]}>
                  {(p) => <Text {...p} value={s.remote} placeholder="https://test.example.com" autoCapitalize="none" onChange={(remote) => changeServer(i, { remote, away: s.away && remote !== '' })} />}
                </Field>
                {s.remote && (
                  <div className="field field-wide">
                    <Check checked={s.away} label={`改用 ${hostOf(s.remote)}`} onChange={(away) => changeServer(i, { away })} />
                    {s.remote.startsWith('https:') && <Check checked={!s.anyCert} label="檢查憑證" onChange={(on) => changeServer(i, { anyCert: !on })} />}
                  </div>
                )}
              </div>
            </section>
          )
        })}
        {others.length > 0 && (
          <fieldset className="field field-wide together">
            <legend>
              <h3>一起啟動的專案</h3>
            </legend>
            {others.map((o) => (
              <Check key={o.id} checked={project.with.includes(o.id)} label={o.name} onChange={(on) => change({ with: on ? [...project.with, o.id] : project.with.filter((id) => id !== o.id) })} />
            ))}
          </fieldset>
        )}
      </form>
      {question}
    </Dialog>
  )
}
