import { useState } from 'react'
import { useSubmit } from '../hooks'
import { api } from '../lib/api'
import { rich, t } from '../lib/lang'
import { noLaunch } from '../lib/launch'
import { decodeServer, mainServer, serverOptions } from '../lib/projects'
import { completeDomain, proposedDomain } from '../lib/sites'
import type { Site } from '../lib/types'
import { Link, navigate, useSearch } from '../router'
import { GroupForm } from '../site/group-form'
import { LaunchFields, useLook } from '../site/launch-fields'
import { useStart } from '../site/power'
import { NewStack, useStackFiles } from '../site/stack-form'
import { HostsHelp, SiteForm } from '../site/site-form'
import { useApp } from '../state'
import { Button, Field, Segmented, Select, Text } from '../ui/controls'
import { Dot, Empty, Form, Head } from '../ui/page'

const opened = (site: Site) => navigate(`/site/${site.id}`, { replace: true })

/** 新增用的表單。from 是要複製的網域，to 是要接到哪個專案。只看打開時的內容，狀態更新時不能蓋掉正在填的。
 * 下面列出開著、但是還沒有網域的 server，點一下就填好。 */
function NewForm({ from, to }: { from: string | null; to: string | null }) {
  const { state, own, stray } = useApp()
  const [site] = useState<Site>(() => {
    const copied = own.find((i) => i.site?.id === from)?.site
    const project = state!.host.state?.projects.find((p) => p.id === to)
    if (project) return { ...structuredClone(state!.defaults.site), type: 'project', project: project.id, server: mainServer(project)?.path ?? '' }
    if (copied) return { ...structuredClone(copied), id: '', rev: 0, domains: [], name: copied.name && `${copied.name} 2` }
    return { ...structuredClone(state!.defaults.site), type: state!.host.online ? 'project' : 'proxy' }
  })
  return (
    <SiteForm
      site={site}
      adding
      onCreated={opened}
      onCancel={() => navigate('/')}
      suggestions={(choose) =>
        stray.length > 0 && (
          <div className="suggest">
            <p>{t('執行中的伺服器：')}</p>
            {stray.map((s) => (
              <Button key={s.port} className="btn-small" title={s.command} onClick={() => choose({ type: 'proxy', targets: [`localhost:${s.port}`] })}>
                {s.port} <small>{s.command.split(' ')[0]}</small>
              </Button>
            ))}
          </div>
        )
      }
    />
  )
}

/** 選一個資料夾，之後就能從 DevDomain 啟動。port 是已經開在哪裡，0 是還沒開。to 是要加到哪個專案，先填好它的資料夾，就會列出裡面可以啟動的。 */
function NewProject({ port, to }: { port: number; to: string | null }) {
  const { state, own, stray, refresh } = useApp()
  const start = useStart()
  const [draft, setDraft] = useState(() => ({ ...noLaunch, folder: state!.host.state?.projects.find((p) => p.id === to)?.folder ?? '', name: '' }))
  const { form, busy, errors, submit } = useSubmit([''], { value: draft, ask: () => [api.host.check('add', { ...draft, port })] })
  const look = useLook(draft.folder)
  const { found } = look
  const stacks = useStackFiles(found?.project === '' ? draft.folder : '').got?.files ?? []
  const open = stray.some((s) => s.port === port)
  const domain = found?.project === '' ? proposedDomain(found, draft.name) : ''
  const taken = own.find((i) => i.site!.domains.includes(domain))
  const add = () =>
    submit(async () => {
      const { project, server, copy } = await api.host.add({ ...draft, port })
      await refresh()
      navigate(`/project/${project}`, { replace: true })
      if (!open) void start(project, copy, { servers: [server] })
    })
  return (
    <Form form={form} dirty adding submit={open ? t('新增') : t('新增並啟動')} busy={busy} errors={errors} onSubmit={() => taken || void add()} onDiscard={() => navigate('/')}>
      <div className="fields">
        <LaunchFields value={draft} look={look} errors={errors} onChange={(part) => setDraft((old) => ({ ...old, ...part }))} />
        {found?.project === '' && (
          <Field label={t('網域')} error={errors.name ?? errors.domains}>
            {(p) => (
              <span className="with-suffix">
                <Text {...p} value={draft.name} placeholder={found.name} autoCapitalize="none" onChange={(name) => setDraft((old) => ({ ...old, name }))} />
                <span>.localhost</span>
              </span>
            )}
          </Field>
        )}
      </div>
      {taken && (
        <p className="error">
          {rich('{domain}已使用。請使用其他名稱，或在<a>網域設定</a>填寫「伺服器的資料夾」。', { domain, a: (text) => <Link to={`${taken.path}?edit=folder`}>{text}</Link> })}
        </p>
      )}
      {found?.project && (
        <p>
          {found.known ? t('已在清單中，網址為{url}。', `https://${found.domain}.localhost`) : t('將加入{name}，網址為{url}。', found.name, `https://${found.domain}.localhost`)}
        </p>
      )}
      {stacks.length > 0 && (
        <p>
          {rich('資料夾裡有{file}。<a>建立 container</a>', { file: stacks[0]!.name, a: (text) => <Link to={`/new?${new URLSearchParams({ kind: 'container', folder: draft.folder })}`}>{text}</Link> })}
        </p>
      )}
    </Form>
  )
}

type Kind = 'project' | 'site' | 'group' | 'container'
const kinds: readonly Kind[] = ['project', 'site', 'group', 'container']

/** 新增專案、網域、群組或 container。?kind= 是先打開哪一個，?from= 是要複製哪一個網域，?port= 是哪個還沒有網域的 server，?project= 是要替哪個專案加網域，?add= 是要替哪個專案加伺服器。 */
export function NewPage() {
  const search = useSearch()
  return <AddPage key={search} search={new URLSearchParams(search)} /> // 在這一頁點了要新增別的，也要換過去
}

function AddPage({ search }: { search: URLSearchParams }) {
  const { host } = useApp().state!
  const asked = kinds.find((k) => k === search.get('kind'))
  const [from, to] = [asked === 'group' ? null : search.get('from'), search.get('project')]
  const [kind, setKind] = useState<Kind>(from || to ? 'site' : (asked ?? 'project'))
  const shown = host.online ? kind : 'site' // 沒有背景程式就不能啟動
  return (
    <>
      <title>{t('新增 - DevDomain')}</title>
      <Head title={t('新增')} />
      <div className="body">
        {host.online && !from && (
          <Segmented
            label={t('新增項目')}
            value={kind}
            options={[
              ['project', t('專案')],
              ['site', t('網域')],
              ['group', t('群組｜一個')],
              ['container', t('Container｜一個')],
            ]}
            onChange={setKind}
          />
        )}
        {shown === 'group' ? (
          <GroupForm first={(search.get('with') ?? '').split(',').filter(Boolean)} from={search.get('from') ?? undefined} container={search.get('container') ?? undefined} />
        ) : shown === 'container' ? (
          <NewStack folder={search.get('folder') ?? ''} />
        ) : shown === 'project' ? <NewProject port={Number(search.get('port'))} to={search.get('add')} /> : <NewForm key={from ?? to} from={from} to={to} />}
      </div>
    </>
  )
}

/** 認不出專案的 server：取一個網域，或指定是哪個專案的。 */
export function StrayPage({ port }: { port: number }) {
  const { state, stray, refresh, notify, run, isBusy } = useApp()
  const [domain, setDomain] = useState('')
  const site = { ...structuredClone(state!.defaults.site), domains: [domain], targets: [`localhost:${port}`] }
  const { form, busy, errors, submit } = useSubmit([''], { value: domain, ask: () => [api.check('site', { site })] })
  const server = stray.find((s) => s.port === port)
  if (!server)
    return (
      <>
        <Head title={`localhost:${port}`} />
        <div className="body">
          <Empty>{t('這個伺服器已停止。')}</Empty>
        </div>
      </>
    )
  const projects = state!.host.state!.projects
  const add = () =>
    submit(async () => {
      const saved = await api.createSite({ site })
      await refresh()
      notify(t('已新增{domain}', domain))
      opened(saved)
    })
  const assign = async (value: string) => {
    const [id, path] = decodeServer(value)
    if (await run('assign', () => api.host.assign(server.pid, id, path), { done: t('已指定，伺服器停止後失效') })) navigate(`/project/${id}`, { replace: true })
  }
  return (
    <>
      <title>{`localhost:${port} - DevDomain`}</title>
      <Head
        title={`localhost:${port}`}
        below={
          <p className="status">
            <Dot tone="off" />
            <span>{t('無法辨識專案，尚無網域')}</span>
          </p>
        }
      />
      <div className="body">
        <pre className="command">{server.command}</pre>
        {server.hidden && <p>{t('無法取得資料夾，可能以系統管理員身分執行。')}</p>}
        <form
          ref={form}
          className="form"
          onSubmit={(e) => {
            e.preventDefault()
            void add()
          }}
        >
          <section>
            <h2>{t('設定網域')}</h2>
            <div className="fields">
              <Field label={t('網域')} error={errors.domains ?? errors.other}>
                {(p) => (
                  <>
                    <span className="with-suffix">
                      <Text {...p} value={domain} placeholder="shop" autoFocus autoCapitalize="none" onChange={setDomain} />
                      {(!domain.trim() || completeDomain(domain) !== domain.trim().toLowerCase()) && <span>.localhost</span>}
                      <Button tone="fill" type="submit" busy={busy} disabled={!domain.trim()}>
                        {t('新增')}
                      </Button>
                    </span>
                    <HostsHelp domains={[domain]} />
                  </>
                )}
              </Field>
            </div>
          </section>
          <section>
            <h2>{t('或從 DevDomain 啟動')}</h2>
            <Link className="btn btn-plain" to={`/new?port=${port}`}>
              {t('新增專案')}
            </Link>
          </section>
          {projects.length > 0 && (
            <section>
              <h2>{t('或指定所屬專案')}</h2>
              <Select
                aria-label={t('專案')}
                value=""
                disabled={isBusy('assign')}
                options={[['', t('選擇專案')], ...serverOptions(projects)]}
                onChange={(v) => v && void assign(v)}
              />
            </section>
          )}
        </form>
      </div>
    </>
  )
}
