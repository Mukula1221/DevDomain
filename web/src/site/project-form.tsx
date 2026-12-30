import { ChevronRight, Plus, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { useDraft, useEditFocus, useSubmit } from '../hooks'
import { api } from '../lib/api'
import type { Group } from '../lib/groups'
import type { Item } from '../lib/items'
import { list, rich, t } from '../lib/lang'
import { joined } from '../lib/project-groups'
import { editable, followProject, hostOf, serverTitle } from '../lib/projects'
import type { ProjectServer } from '../lib/types'
import { Link } from '../router'
import { useApp } from '../state'
import { Button, Check, CodeInput, Field, IconButton, NoteField, Select, Text } from '../ui/controls'
import { Fold, Form } from '../ui/page'
import { CommandField, EnvField, PortField } from './launch-fields'
import { AddGroup } from './groups'
import { PickFiles, withFiles } from './pick-files'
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
  // 清空的數字欄位不是數字，換成 0 讓後端說明範圍
  const filled = { ...project, ...draft, servers: draft.servers.map((s) => ({ ...s, port: Number.isNaN(s.port) ? 0 : s.port })) }
  const { form, busy, errors, submit, clear } = useSubmit([project.id], { value: draft, ask: () => [api.host.check('project', filled)] })
  useEditFocus(form)
  const [asking, setAsking] = useState<'files'>()
  const groups = state?.host.state?.groups ?? []
  const chosen = groups.find((g) => g.id === draft.group)
  const joining = chosen && !chosen.members.some((m) => m.project === project.id) ? chosen : undefined // 選了還沒加入的
  // 有 package.json 的才有套件可以裝，看啟動指令就知道
  const packaged = draft.servers.some((s) => /^(npm|npx|pnpm|yarn|bun|bunx|node)\b/.test(s.command || project.guesses[s.path] || ''))
  const change = (i: number, part: Partial<ProjectServer>) => set({ servers: draft.servers.map((s, j) => (j === i ? { ...s, ...part } : s)) })
  const many = project.servers.length > 1
  const pathOf = (server: ProjectServer) => !['.', serverTitle(project, server)].includes(server.path) && <small>{server.path}</small>

  const save = () =>
    submit(async () => {
      if (joining) await api.host.saveGroup(joined(joining, project, state!.host.state!.projects))
      await api.host.save(filled)
      await stored(refresh)
      notify(t('已儲存{name}', draft.name))
    })

  return (
    <Form form={form} dirty={dirty} busy={busy} errors={errors} onSubmit={() => void save()} onDiscard={() => (discard(), clear())}>
      <section>
        <h2>{t('基本')}</h2>
        <div className="fields">
          <Field label={t('專案名稱')} tip={t('用於自動網域和分支網域。')} error={errors.name}>
            {(p) => (
              <span className="with-suffix">
                <Text {...p} value={draft.name} autoCapitalize="none" onChange={(name) => set({ name })} />
                <span>.localhost</span>
              </span>
            )}
          </Field>
          <NoteField value={draft.note} error={errors.note} onChange={(note) => set({ note })} />
          <Field label={t('一起啟動的群組')} tip={joining && t('儲存後會加到這個群組的最後一步。')}>
            {(p) => (
              <div className="row">
                {groups.length > 0 && <Select {...p} value={chosen?.id ?? ''} options={[['', t('只啟動這個專案')], ...groups.map((g) => [g.id, g.name] as const)]} onChange={(group) => set({ group })} />}
                {chosen ? (
                  <Link className="btn btn-quiet btn-small" to={`/group/${chosen.id}/settings`}>
                    {t('編輯群組')}
                  </Link>
                ) : (
                  <AddGroup projects={[project.id]} from={project.id} />
                )}
              </div>
            )}
          </Field>
        </div>
      </section>
      <section>
        <h2>{t('開發時')}</h2>
        <div className="fields">
          <Field label={t('啟動和停止')}>
            <Check checked={draft.wake} label={t('開啟網址時自動啟動')} onChange={(wake) => set({ wake })} />
          </Field>
          <Field label={t('閒置後自動停止')} tip={t('例如 30m。網頁開啟期間不會停止。')} error={errors.idle}>
            {(p) => <Text {...p} className="input-short" value={draft.idle} placeholder={t('不停止')} autoCapitalize="none" onChange={(idle) => set({ idle })} />}
          </Field>
          {packaged && (
            <Field label={t('套件')}>
              <Check checked={draft.install} label={t('缺少時自動安裝')} onChange={(install) => set({ install })} />
            </Field>
          )}
          <Field label={t('複製到新分支的檔案')} tip={t('啟動新的分支時，從主資料夾複製。每行一個，寫法與 .gitignore 相同。')} error={errors.files}>
            {(p) => (
              <div className="stack">
                <CodeInput {...p} least={2} value={draft.files} placeholder="/.env" onChange={(files) => set({ files })} />
                <Button tone="quiet" className="add" onClick={() => setAsking('files')}>
                  <Plus />
                  {t('挑選檔案')}
                </Button>
              </div>
            )}
          </Field>
          <Field label={t('網頁｜設定的分類')}>
            <div className="checks">
              <Check checked={draft.console} label={t('將瀏覽器錯誤寫入 log')} onChange={(console) => set({ console })} />
              <Check checked={draft.badge} label={t('在角落顯示分支名稱')} onChange={(badge) => set({ badge })} />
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
                  <Check checked={draft.redirect} label={t('開啟{url}時，轉址到 https 網域', `http://localhost:${s.port || ''}`)} tip={t('使用登入服務時，請先登記 https 網址。')} onChange={(redirect) => set({ redirect })} />
                )}
                {before.label === '' && draft.redirect && trusted === false && (
                  <p className="error">
                    {rich('這個瀏覽器尚未信任憑證，轉址後會顯示警告。<a>設定憑證</a>', { a: (text) => <Link to="/settings/cert">{text}</Link> })}
                  </p>
                )}
              </PortField>
              {(many || before.label) && (
                <Field label={t('自動網域')} tip={t('留空時使用專案網域，僅能有一個留空。')} error={errors[`${at}label`]}>
                  {(p) => (
                    <span className="with-suffix" data-edit={`domain-${before.path}`}>
                      <Text {...p} value={s.label} autoCapitalize="none" onChange={(label) => change(i, { label })} />
                      <span>
                        {s.label && '.'}
                        {draft.name}.localhost
                      </span>
                    </span>
                  )}
                </Field>
              )}
              <Fold title={t('進階')} note={list([t('環境變數'), t('其他主機的網址')])} changed={[s.env, s.remote].filter((x) => x.trim()).length} broken={[errors[`${at}env`], errors[`${at}remote`]].some(Boolean)}>
                <EnvField value={s.env} error={errors[`${at}env`]} onChange={(env) => change(i, { env })} />
                <Field label={t('其他主機的網址')} tip={t('例如測試環境，切換後所有請求都會送往這台主機。')} error={errors[`${at}remote`]}>
                  {(p) => (
                    <>
                      <Text {...p} value={s.remote} placeholder="https://test.example.com" autoCapitalize="none" onChange={(remote) => change(i, { remote, away: s.away && remote !== '' })} />
                      {s.remote && <Check checked={s.away} label={t('改用{host}', hostOf(s.remote))} onChange={(away) => change(i, { away })} />}
                      {s.remote.startsWith('https:') && <Check checked={!s.anyCert} label={t('驗證憑證')} onChange={(on) => change(i, { anyCert: !on })} />}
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
                  {d.tone === 'paused' && <small>{t('已暫停')}</small>}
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
      {asking === 'files' && <PickFiles project={project} onPick={(picked) => set({ files: withFiles(draft.files, picked) })} onClose={() => setAsking(undefined)} />}
    </Form>
  )
}
