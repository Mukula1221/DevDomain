import { useState } from 'react'
import { useSubmit } from '../hooks'
import { api } from '../lib/api'
import { completeDomain } from '../lib/sites'
import { decodeServer, serverOptions } from '../lib/projects'
import type { Site } from '../lib/types'
import { navigate, useSearch } from '../router'
import { HostsHelp, SiteForm } from '../site/site-form'
import { useApp } from '../state'
import { Button, Field, Select, Text } from '../ui/controls'
import { Dot, Empty, Head } from '../ui/page'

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

/** 新增網域。?from= 是要複製哪一個。 */
export function NewPage() {
  const from = new URLSearchParams(useSearch()).get('from')
  return (
    <>
      <title>新增網域 - DevDomain</title>
      <Head title="新增網域" />
      <div className="body">
        <NewForm key={from} from={from} />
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
