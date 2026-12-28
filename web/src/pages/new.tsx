import { useState } from 'react'
import { useSubmit } from '../hooks'
import { api } from '../lib/api'
import { completeDomain, proposedDomain } from '../lib/sites'
import { decodeServer, serverOptions } from '../lib/projects'
import type { Site } from '../lib/types'
import { Link, navigate, useSearch } from '../router'
import { LaunchFields, useLook } from '../site/launch-fields'
import { useStart } from '../site/power'
import { HostsHelp, SiteForm } from '../site/site-form'
import { useApp } from '../state'
import { Button, Field, Segmented, Select, Text } from '../ui/controls'
import { Dot, Empty, Form, Head } from '../ui/page'

const opened = (site: Site) => navigate(`/site/${site.id}`, { replace: true })

/** 新增用的表單。只看打開時的內容，狀態更新時不能蓋掉正在填的。下面列出開著、但是還沒有網域的 server，點一下就填好。 */
function NewForm({ from }: { from: string | null }) {
  const { state, own, stray } = useApp()
  const [site] = useState<Site>(() => {
    const copied = own.find((i) => i.site?.id === from)?.site
    return copied ? { ...structuredClone(copied), id: '', rev: 0, domains: [], name: copied.name && `${copied.name} 2` } : structuredClone(state!.defaults.site)
  })
  return (
    <SiteForm
      site={site}
      onSaved={opened}
      onCancel={() => navigate('/')}
      suggestions={(choose) =>
        stray.length > 0 && (
          <div className="suggest">
            <p>現在開著的：</p>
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

/** 選一個資料夾，之後就能從 DevDomain 啟動。port 是已經開在哪裡，0 是還沒開。 */
function NewProject({ port }: { port: number }) {
  const { state, own, stray, refresh } = useApp()
  const { form, busy, errors, submit } = useSubmit()
  const start = useStart()
  const [draft, setDraft] = useState({ folder: '', command: '', name: '' })
  const look = useLook(draft.folder)
  const { found } = look
  const open = stray.some((s) => s.port === port)
  const domain = found?.project === '' ? proposedDomain(found, draft.name) : ''
  const taken = own.find((i) => i.site!.domains.includes(domain))
  const add = () =>
    submit(async () => {
      const made = await api.host.add({ ...draft, port })
      const { project, server, copy } = made
      // 自己加的要列在「自己新增的」
      if (made.new) await api.createSite({ site: { ...structuredClone(state!.defaults.site), domains: [`${made.domain}.localhost`], type: 'project', project, server } })
      await refresh()
      navigate(`/project/${project}`, { replace: true })
      if (!open) void start(project, copy, { servers: [server] })
    })
  return (
    <Form form={form} dirty adding submit={open ? '新增' : '新增並啟動'} busy={busy} errors={errors} onSubmit={() => taken || void add()} onDiscard={() => navigate('/')}>
      <LaunchFields value={draft} look={look} errors={errors} onChange={(part) => setDraft((old) => ({ ...old, ...part }))} />
      {found?.project === '' && (
        <div className="fields">
          <Field label="網域" error={errors.name ?? errors.domains}>
            {(p) => (
              <span className="with-suffix">
                <Text {...p} value={draft.name} placeholder={found.name} autoCapitalize="none" onChange={(name) => setDraft((old) => ({ ...old, name }))} />
                <span>.localhost</span>
              </span>
            )}
          </Field>
        </div>
      )}
      {taken && (
        <p className="error">
          {domain} 已經用了。換一個名稱，或到<Link to={`${taken.path}/settings`}>這個網域的設定</Link>填「從 DevDomain 啟動」。
        </p>
      )}
      {found?.project && (
        <p>
          {found.known ? '已經在清單上' : `會加進 ${found.name}`}，網址是 https://{found.domain}.localhost。
        </p>
      )}
    </Form>
  )
}

/** 新增專案或網域。?from= 是要複製哪一個網域，?port= 是哪個還沒有網域的 server。 */
export function NewPage() {
  const search = new URLSearchParams(useSearch())
  const { host } = useApp().state!
  const from = search.get('from')
  const [kind, setKind] = useState<'project' | 'site'>(from || search.get('kind') === 'site' ? 'site' : 'project')
  const shown = host.online ? kind : 'site' // 沒有背景程式就不能啟動
  return (
    <>
      <title>新增 - DevDomain</title>
      <Head title="新增" />
      <div className="body">
        {host.online && !from && (
          <Segmented
            label="要新增什麼"
            value={kind}
            options={[
              ['project', '專案'],
              ['site', '網域'],
            ]}
            onChange={setKind}
          />
        )}
        {shown === 'project' ? <NewProject port={Number(search.get('port'))} /> : <NewForm key={from} from={from} />}
      </div>
    </>
  )
}

/** 認不出專案的 server：取一個網域，或指定是哪個專案的。 */
export function StrayPage({ port }: { port: number }) {
  const { state, stray, refresh, notify, run, isBusy } = useApp()
  const { form, busy, errors, submit } = useSubmit()
  const [domain, setDomain] = useState('')
  const server = stray.find((s) => s.port === port)
  if (!server)
    return (
      <>
        <Head title={`localhost:${port}`} />
        <div className="body">
          <Empty>這個 server 已經停了。</Empty>
        </div>
      </>
    )
  const projects = state!.host.state!.projects
  const add = () =>
    submit(async () => {
      const saved = await api.createSite({ site: { ...structuredClone(state!.defaults.site), domains: [domain], targets: [`localhost:${port}`] } })
      await refresh()
      notify(`已新增 ${saved.domains[0]}`)
      opened(saved)
    })
  const assign = async (value: string) => {
    const [id, path] = decodeServer(value)
    if (await run('assign', () => api.host.assign(server.pid, id, path), { done: '已指定，server 停掉就會忘記' })) navigate(`/project/${id}`, { replace: true })
  }
  return (
    <>
      <title>{`localhost:${port} - DevDomain`}</title>
      <Head
        title={`localhost:${port}`}
        below={
          <p className="status">
            <Dot tone="off" />
            <span>認不出是哪個專案，還沒有網域</span>
          </p>
        }
      />
      <div className="body">
        <pre className="command">{server.command}</pre>
        {server.hidden && <p>看不到在哪個資料夾，通常是因為用系統管理員身分開的。</p>}
        <form
          ref={form}
          className="form"
          onSubmit={(e) => {
            e.preventDefault()
            void add()
          }}
        >
          <section>
            <h2>取一個網域</h2>
            <div className="fields">
              <Field label="網域" error={errors.domains ?? errors.other}>
                {(p) => (
                  <span className="with-suffix">
                    <Text {...p} value={domain} placeholder="shop" autoFocus autoCapitalize="none" onChange={setDomain} />
                    {(!domain.trim() || completeDomain(domain) !== domain.trim().toLowerCase()) && <span>.localhost</span>}
                  </span>
                )}
              </Field>
              <div className="field field-end">
                <Button tone="fill" type="submit" busy={busy} disabled={!domain.trim()}>
                  新增
                </Button>
              </div>
              <HostsHelp domains={[domain]} />
            </div>
          </section>
          <section>
            <h2>或從 DevDomain 啟動</h2>
            <Link className="btn btn-plain" to={`/new?port=${port}`}>
              新增專案
            </Link>
          </section>
          {projects.length > 0 && (
            <section>
              <h2>或指定是哪個專案的</h2>
              <Select
                aria-label="專案"
                value=""
                disabled={isBusy('assign')}
                options={[['', '選一個專案'], ...serverOptions(projects)]}
                onChange={(v) => v && void assign(v)}
              />
            </section>
          )}
        </form>
      </div>
    </>
  )
}
