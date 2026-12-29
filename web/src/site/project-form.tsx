import { ChevronRight, Plus, Trash2 } from 'lucide-react'
import { useDraft, useEditFocus, useSubmit } from '../hooks'
import { api } from '../lib/api'
import type { Group } from '../lib/groups'
import type { Item } from '../lib/items'
import { list, rich, t } from '../lib/lang'
import { editable, followProject, hostOf, serverTitle } from '../lib/projects'
import type { ProjectServer } from '../lib/types'
import { Link } from '../router'
import { useApp } from '../state'
import { Check, Field, IconButton, Text } from '../ui/controls'
import { Fold, Form } from '../ui/page'
import { CommandField, EnvField, PortField } from './launch-fields'
import { useRemove } from './remove'

function RemoveServer({ item, server }: { item: Item; server: ProjectServer }) {
  const { ask, dialog } = useRemove(item, server)
  return (
    <>
      <IconButton label={t('刪除{server}', serverTitle(item.project!, server))} onClick={ask}>
        <Trash2 />
      </IconButton>
      {dialog}
    </>
  )
}

/** 整個專案的設定：叫什麼名稱、每個伺服器怎麼啟動、有哪些網域。 */
export function ProjectForm({ group: { item, domains } }: { group: Group }) {
  const project = item.project!
  const { state, trusted, refresh, notify } = useApp()
  const { draft, dirty, set, stored, discard } = useDraft(editable(project), undefined, followProject)
  const { form, busy, errors, submit, clear } = useSubmit([project.id])
  useEditFocus(form)
  const others = (state?.host.state?.projects ?? []).filter((p) => p.id !== project.id)
  const change = (i: number, part: Partial<ProjectServer>) => set({ servers: draft.servers.map((s, j) => (j === i ? { ...s, ...part } : s)) })
  const many = project.servers.length > 1
  const pathOf = (server: ProjectServer) => !['.', serverTitle(project, server)].includes(server.path) && <small>{server.path}</small>

  const save = () =>
    submit(async () => {
      // 清空的數字欄位不是數字，換成 0 讓後端說明範圍
      await api.host.save({ ...project, ...draft, servers: draft.servers.map((s) => ({ ...s, port: Number.isNaN(s.port) ? 0 : s.port })) })
      await stored(refresh)
      notify(t('已儲存{name}', draft.name))
    })

  return (
    <Form form={form} dirty={dirty} busy={busy} errors={errors} onSubmit={() => void save()} onDiscard={() => (discard(), clear())}>
      <section>
        <h2>{t('基本')}</h2>
        <div className="fields">
          <Field label={t('專案名稱')} tip={t('自動的網域和每個分支的網域，都用這個名稱。')} error={errors.name}>
            {(p) => (
              <span className="with-suffix">
                <Text {...p} value={draft.name} autoCapitalize="none" onChange={(name) => set({ name })} />
                <span>.localhost</span>
              </span>
            )}
          </Field>
          {others.length > 0 && (
            <Field label={t('一起啟動的專案')}>
              <div className="checks">
                {others.map((o) => (
                  <Check key={o.id} checked={draft.with.includes(o.id)} label={o.name} onChange={(on) => set({ with: on ? [...draft.with, o.id] : draft.with.filter((id) => id !== o.id) })} />
                ))}
              </div>
            </Field>
          )}
        </div>
      </section>
      <section>
        <h2>{t('開發時')}</h2>
        <div className="fields">
          <Field label={t('啟動和停止')}>
            <Check checked={draft.wake} label={t('打開網址時自動啟動')} onChange={(wake) => set({ wake })} />
          </Field>
          <Field label={t('多久沒有人用就停掉')} tip={t('例如 30m。有網頁開著就不會停。')} error={errors.idle}>
            {(p) => <Text {...p} className="input-short" value={draft.idle} placeholder={t('不停')} autoCapitalize="none" onChange={(idle) => set({ idle })} />}
          </Field>
          <Field label={t('打開的網頁')}>
            <div className="checks">
              <Check checked={draft.console} label={t('把瀏覽器的錯誤寫進 log')} onChange={(console) => set({ console })} />
              <Check checked={draft.badge} label={t('角落標示分支')} onChange={(badge) => set({ badge })} />
            </div>
          </Field>
        </div>
      </section>
      <section>
        <h2>
          <span>
            {t('伺服器｜標題，好幾個')} {!many && project.servers[0] && pathOf(project.servers[0])}
          </span>
        </h2>
        {draft.servers.map((s, i) => {
          const before = project.servers[i]
          if (!before) return null
          const at = `servers[${i}].`
          return (
            <div className="fields" key={s.path} {...(many && { role: 'group', 'aria-label': serverTitle(project, before) })}>
              {many && (
                <header>
                  <h3>
                    {serverTitle(project, before)} {pathOf(before)}
                  </h3>
                  <RemoveServer item={item} server={before} />
                </header>
              )}
              <CommandField value={s.command} guess={project.guesses[s.path]} error={errors[`${at}command`]} onChange={(command) => change(i, { command })}>
                {many && (
                  <div data-edit="start">
                    <Check checked={!s.skip} label={t('啟動專案時一起啟動')} onChange={(on) => change(i, { skip: !on })} />
                  </div>
                )}
              </CommandField>
              <PortField value={s.port} error={errors[`${at}port`]} onChange={(port) => change(i, { port })}>
                {before.label === '' && (
                  <Check checked={draft.redirect} label={t('打開{url}時，自動轉到 https 網域', `http://localhost:${s.port || ''}`)} tip={t('專案要登入的話，先在登入服務登記 https 的網址。')} onChange={(redirect) => set({ redirect })} />
                )}
                {before.label === '' && draft.redirect && trusted === false && (
                  <p className="error">
                    {rich('這個瀏覽器還不信任憑證，轉過去會看到警告。<a>先處理憑證</a>', { a: (text) => <Link to="/settings/cert">{text}</Link> })}
                  </p>
                )}
              </PortField>
              {(many || before.label) && (
                <Field label={t('自動的網域')} tip={t('不填就直接用專案的網域，只能有一個不填。')} error={errors[`${at}label`]}>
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
              <Fold title={t('進階')} note={list([t('環境變數'), t('別台主機的網址')])} changed={[s.env, s.remote].filter((x) => x.trim()).length} broken={[errors[`${at}env`], errors[`${at}remote`]].some(Boolean)}>
                <EnvField value={s.env} error={errors[`${at}env`]} onChange={(env) => change(i, { env })} />
                <Field label={t('別台主機的網址')} tip={t('例如測試環境，改用之後都會轉過去。')} error={errors[`${at}remote`]}>
                  {(p) => (
                    <>
                      <Text {...p} value={s.remote} placeholder="https://test.example.com" autoCapitalize="none" onChange={(remote) => change(i, { remote, away: s.away && remote !== '' })} />
                      {s.remote && <Check checked={s.away} label={t('改用{host}', hostOf(s.remote))} onChange={(away) => change(i, { away })} />}
                      {s.remote.startsWith('https:') && <Check checked={!s.anyCert} label={t('檢查憑證')} onChange={(on) => change(i, { anyCert: !on })} />}
                    </>
                  )}
                </Field>
              </Fold>
            </div>
          )
        })}
        <Link className="btn btn-quiet add" to={`/new?add=${project.id}`}>
          <Plus />
          {t('新增伺服器')}
        </Link>
      </section>
      <section>
        <h2>{t('網域｜標題，好幾個')}</h2>
        {domains.length > 0 && (
          <ul className="fields links">
            {domains.map((d) => (
              <li key={d.key}>
                <Link to={d.path}>
                  <b>{d.domain}</b>
                  {d.tone === 'paused' && <small>{t('暫停中')}</small>}
                  <ChevronRight />
                </Link>
              </li>
            ))}
          </ul>
        )}
        <Link className="btn btn-quiet add" to={`/new?project=${project.id}`}>
          <Plus />
          {t('新增網域')}
        </Link>
      </section>
    </Form>
  )
}
