import { useEffect } from 'react'
import { useDraft, useEdit, useSubmit } from '../hooks'
import { api } from '../lib/api'
import { hostOf, serverTitle } from '../lib/projects'
import type { Project, ProjectServer } from '../lib/types'
import { Link } from '../router'
import { useApp } from '../state'
import { Check, Field, Text } from '../ui/controls'
import { Form } from '../ui/page'
import { CommandField, EnvField, PortField } from './launch-fields'

/** 可以改的欄位。狀態一直在變，不能混在草稿裡。 */
const editable = ({ name, redirect, with: together, servers }: Project) => ({ name, redirect, with: together, servers })

/** 整個專案的設定：名稱、每個伺服器的網域和怎麼啟動、要一起啟動哪些專案。 */
export function ProjectForm({ project }: { project: Project }) {
  const { state, trusted, refresh, notify } = useApp()
  const { draft, dirty, set, stored, discard } = useDraft(editable(project))
  const { form, busy, errors, submit, clear } = useSubmit([project.id])
  const edit = useEdit()
  useEffect(() => {
    const place = [...(form.current?.querySelectorAll<HTMLElement>('[data-edit]') ?? [])].find((e) => e.dataset.edit === edit)
    ;(place?.querySelector('input') ?? place)?.focus()
  }, [edit, form])
  const others = (state?.host.state?.projects ?? []).filter((p) => p.id !== project.id)
  const change = (i: number, part: Partial<ProjectServer>) => set({ servers: draft.servers.map((s, j) => (j === i ? { ...s, ...part } : s)) })
  const main = draft.servers.find((_, i) => project.servers[i]?.label === '')

  const save = () =>
    submit(async () => {
      // 清空的數字欄位不是數字，換成 0 讓後端說明範圍
      await api.host.save({ ...project, ...draft, servers: draft.servers.map((s) => ({ ...s, port: Number.isNaN(s.port) ? 0 : s.port })) })
      await stored(refresh)
      notify(`已儲存 ${draft.name}`)
    })

  return (
    <Form form={form} dirty={dirty} busy={busy} errors={errors} onSubmit={() => void save()} onDiscard={() => (discard(), clear())}>
      <div className="fields">
        <Field label="專案名稱" tip="自動的網域和每個分支的網域，都用這個名稱。" error={errors.name}>
          {(p) => (
            <span className="with-suffix">
              <Text {...p} value={draft.name} autoCapitalize="none" onChange={(name) => set({ name })} />
              <span>.localhost</span>
            </span>
          )}
        </Field>
        <div className="field">
          <span className="label">資料夾</span>
          <code className="path">{project.folder}</code>
        </div>
        {main && (
          <div className="field field-wide">
            <Check checked={draft.redirect} label={`打開 http://localhost:${main.port || ''} 時，自動轉到 https 網域`} tip="專案要登入的話，先在登入服務登記 https 的網址。" onChange={(redirect) => set({ redirect })} />
            {draft.redirect && trusted === false && (
              <p className="error">
                這個瀏覽器還不信任憑證，轉過去會看到警告。<Link to="/settings/cert">先處理憑證</Link>
              </p>
            )}
          </div>
        )}
      </div>
      {draft.servers.map((s, i) => {
        const before = project.servers[i]
        if (!before) return null
        const at = `servers[${i}].`
        return (
          <section className="card" key={s.path}>
            <h2>
              {serverTitle(project, before)} {s.path !== '.' && <small>{s.path}</small>}
            </h2>
            <div className="fields">
              {(project.servers.length > 1 || before.label) && (
                <Field label="自動的網域" tip="不填就直接用專案的網域，只能有一個不填。" error={errors[`${at}label`]}>
                  {(p) => (
                    <span className="with-suffix">
                      <Text {...p} value={s.label} autoCapitalize="none" onChange={(label) => change(i, { label })} />
                      <span>
                        {s.label && '.'}
                        {draft.name}.localhost
                      </span>
                    </span>
                  )}
                </Field>
              )}
              <PortField value={s.port} error={errors[`${at}port`]} onChange={(port) => change(i, { port })} />
              <CommandField value={s.command} guess={project.guesses[s.path]} error={errors[`${at}command`]} onChange={(command) => change(i, { command })} />
              <EnvField value={s.env} error={errors[`${at}env`]} onChange={(env) => change(i, { env })} />
              {project.servers.length > 1 && (
                <div className="field field-wide" data-edit="start">
                  <Check checked={!s.skip} label="啟動專案時一起啟動" onChange={(on) => change(i, { skip: !on })} />
                </div>
              )}
              <Field label="別台主機的網址" tip="例如測試環境。改用之後，這個伺服器平常的 port 和網域都會轉過去。" wide error={errors[`${at}remote`]}>
                {(p) => <Text {...p} value={s.remote} placeholder="https://test.example.com" autoCapitalize="none" onChange={(remote) => change(i, { remote, away: s.away && remote !== '' })} />}
              </Field>
              {s.remote && (
                <div className="field field-wide">
                  <Check checked={s.away} label={`改用 ${hostOf(s.remote)}`} onChange={(away) => change(i, { away })} />
                  {s.remote.startsWith('https:') && <Check checked={!s.anyCert} label="檢查憑證" onChange={(on) => change(i, { anyCert: !on })} />}
                </div>
              )}
            </div>
          </section>
        )
      })}
      {others.length > 0 && (
        <fieldset className="field">
          <legend>
            <h2>一起啟動的專案</h2>
          </legend>
          <div className="checks">
            {others.map((o) => (
              <Check key={o.id} checked={draft.with.includes(o.id)} label={o.name} onChange={(on) => set({ with: on ? [...draft.with, o.id] : draft.with.filter((id) => id !== o.id) })} />
            ))}
          </div>
        </fieldset>
      )}
    </Form>
  )
}
