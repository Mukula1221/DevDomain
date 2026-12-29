import { Copy, CopyPlus, Ellipsis, Play, Plus, Trash2 } from 'lucide-react'
import { type ReactNode, useEffect, useState } from 'react'
import { useCopy, useDraft, useSubmit } from '../hooks'
import { api } from '../lib/api'
import { type Forward, type ForwardConn, type ForwardDetail, type ForwardOptions, forwardStatus, forwardTitle, keepForward, portTaker, portText, publishFlag, sshCommand, statusTargets } from '../lib/edge'
import { forwardBalances, forwardLabels, forwardProtocols, proxyVersions, tlsModes, verifyModes } from '../lib/labels'
import { leftToRight, list, t } from '../lib/lang'
import type { PortTab } from '../lib/places'
import { poll } from '../lib/poll'
import type { FieldErrors } from '../lib/problems'
import { bytes, duration } from '../lib/requests'
import { clock } from '../lib/time'
import { Link, navigate, useSearch } from '../router'
import { Alarm } from '../site/status'
import { useApp } from '../state'
import { Button, Field, IconButton, NumberInput, PauseIcon, Segmented, Select, Text } from '../ui/controls'
import { TextList } from '../ui/lists'
import { Confirm, Copyable, Menu } from '../ui/overlay'
import { Dot, Empty, Fold, Form, Head, Loading, Tabs } from '../ui/page'

const busyKey = (f: Forward) => `forward:${f.id}`

/** 沒有背景程式時，port 要在建立 container 的時候先開放。 */
export function PublishHint({ port, protocol = 'tcp' }: { port: number; protocol?: Forward['protocol'] }) {
  const { edge } = useApp().state!
  if (edge.by !== 'container' || !port) return null
  return (
    <div className="hosts">
      <p>{t('建立 container 時要加上這一段，這台電腦才連得到。')}</p>
      <Copyable label={t('要加上的參數')} text={publishFlag(port, protocol)} />
    </div>
  )
}

/** 同一個 port 只能給一筆用。先暫停 other，再換成 f。 */
export function SwapDialog({ forward: f, other, onClose }: { forward: Forward; other: Forward; onClose: () => void }) {
  const { run } = useApp()
  const called = (x: Forward) => x.name || list(x.targets) // 兩筆的 port 一樣，用位址稱呼會分不出來
  const name = called(f)
  const swap = async () => {
    await api.forwards.act(other.id, 'pause')
    try {
      await api.forwards.act(f.id, 'start')
    } catch (e) {
      await api.forwards.act(other.id, 'start') // 換不過來，原本的要留著
      throw e
    }
  }
  return (
    <Confirm title={t('要換成{name}嗎？', name)} confirm={t('換過來')} safe busyKey={busyKey(f)} onClose={onClose} onConfirm={() => run(busyKey(f), swap, { done: t('{port}換成{name}了', f.port, name) })}>
      <p>{t('{port}現在給{name}用，會先暫停。', f.port, called(other))}</p>
    </Confirm>
  )
}

/** 暫停或恢復。同一個 port 已經給別筆用的時候，問要不要換過來。 */
function PortSwitch({ forward: f, small }: { forward: Forward; small?: boolean }) {
  const { state, run, isBusy } = useApp()
  const [asking, setAsking] = useState(false)
  const name = forwardTitle(f)
  const busy = isBusy(busyKey(f))
  const taker = f.paused && portTaker(state!.config!.forwards, f)
  const flip = () => (taker ? setAsking(true) : void run(busyKey(f), () => api.forwards.act(f.id, f.paused ? 'start' : 'pause')))
  return (
    <>
      <Button className={small ? 'btn-small' : ''} aria-label={f.paused ? t('恢復{name}', name) : t('暫停{name}', name)} busy={busy} onClick={flip}>
        {!busy && (f.paused ? <Play /> : <PauseIcon />)}
        {f.paused ? t('恢復') : t('暫停')}
      </Button>
      {asking && taker && <SwapDialog forward={f} other={taker} onClose={() => setAsking(false)} />}
    </>
  )
}

/** 一筆一列，樣子跟總覽一樣。整列都點得到。 */
function PortRow({ forward: f }: { forward: Forward }) {
  const { edge } = useApp().state!
  const { tone, text } = forwardStatus(f, edge)
  const conns = edge.state?.forwards[f.id]?.conns ?? 0
  const service = edge.services?.[f.id]
  const where = `→ ${list(f.targets)}`
  return (
    <li>
      <Dot tone={tone} label={tone === 'on' ? text : undefined} />
      <Link to={`/ports/${f.id}`} className="row-name">
        {forwardTitle(f)}
      </Link>
      <div className="row-text">
        <code title={list(f.targets)}>{f.name || f.protocol === 'udp' ? `${portText(f)} ${where}` : where}</code>
        {tone === 'on' ? (
          <>
            {service && <small>{service}</small>}
            {f.options.ssh && <small>{t('透過{host}', f.options.ssh)}</small>}
            {conns > 0 && <small>{t('{n}條連線', conns)}</small>}
          </>
        ) : (
          <span className="state" data-tone={tone} title={text}>
            {text}
          </span>
        )}
      </div>
      <div className="row-actions">
        <PortSwitch forward={f} small />
      </div>
    </li>
  )
}

function PortList({ all }: { all: Forward[] }) {
  const add = (
    <Link to="/ports/new" className="btn btn-fill">
      <Plus />
      {t('新增')}
    </Link>
  )
  return (
    <>
      <title>{t('Port 轉送 - DevDomain')}</title>
      <Head title={t('Port 轉送')}>{all.length > 0 && add}</Head>
      <div className="body">
        {all.length > 0 ? (
          <ul className="rows ports">
            {all.map((f) => (
              <PortRow key={f.id} forward={f} />
            ))}
          </ul>
        ) : (
          <Empty>
            <p>{t('把這台電腦的一個 port 接到別的地方。資料庫、Redis、MQTT 這些不是網站的也可以。')}</p>
            <p>{t('例如程式連 localhost:5433，就會到測試環境的 db.internal:5432。')}</p>
            {add}
          </Empty>
        )}
      </div>
    </>
  )
}

/** 點進來才問的細節：連線數、最近的連線。 */
function useDetail(id: string): ForwardDetail | null {
  const [detail, setDetail] = useState<ForwardDetail | null>(null)
  useEffect(
    () =>
      poll(async () => {
        try {
          setDetail(await api.forwards.detail(id))
        } catch {
          // 這次問失敗就等下一次，畫面留著上次的內容
        }
        return 1500
      }),
    [id],
  )
  return detail
}

/** 資料庫的連線常常連著好幾個小時，寫秒數會看不出多久。 */
const lasted = (ms: number) => (ms < 60_000 ? duration(ms) : leftToRight(ms < 3_600_000 ? `${Math.floor(ms / 60_000)} min` : `${(ms / 3_600_000).toFixed(1)} h`))

function Connections({ rows, several }: { rows: ForwardConn[]; several: boolean }) {
  return (
    <div className="scroll">
      <table className="log">
        <thead>
          <tr>
            <th>{t('時間')}</th>
            <th>{t('來源｜連線')}</th>
            {several && <th>{t('目標')}</th>}
            <th className="num">{t('送出｜資料量')}</th>
            <th className="num">{t('收到｜資料量')}</th>
            <th className="num">{t('花費')}</th>
            <th>{t('結果')}</th>
          </tr>
        </thead>
        <tbody>
          {rows.map((c) => (
            <tr key={c.id}>
              <td>{clock(c.at)}</td>
              <td>{c.from}</td>
              {several && <td>{c.to}</td>}
              <td className="num">{bytes(c.sent)}</td>
              <td className="num">{bytes(c.received)}</td>
              <td className="num">{lasted(c.millis)}</td>
              <td className="result" data-tone={c.bad ? 'bad' : undefined}>
                {c.open ? t('連著') : c.end}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

/** 開不起來，或 SSH 接不上時，說明原因和怎麼處理。 */
function Trouble({ forward: f }: { forward: Forward }) {
  const { state, run, isBusy } = useApp()
  const now = f.paused ? undefined : state!.edge.state?.forwards[f.id]
  if (!now) return null
  const again = (
    <Button className="btn-small" busy={isBusy('check')} onClick={() => run('check', () => api.forwards.act(f.id, 'check'))}>
      {t('再試一次')}
    </Button>
  )
  if (now.state === 'busy') return <Alarm title={now.why}>{t('對方放掉之後會自己接上。')}</Alarm>
  if (now.state === 'broken') return <Alarm title={now.why}>{again}</Alarm>
  if (now.ssh?.state === 'retrying')
    return (
      <Alarm title={t('SSH 斷線，正在重試')} detail={now.ssh.why}>
        <span className="grow" />
        {again}
      </Alarm>
    )
  if (now.ssh?.state !== 'stopped') return null
  return (
    <div className="stack">
      <Alarm title={now.ssh.why}>
        <span className="grow" />
        {again}
      </Alarm>
      <div className="hosts">
        <p>{t('先在終端機執行這一行，登入得了再按「再試一次」。')}</p>
        <Copyable label={t('連到 SSH 主機的指令')} text={sshCommand(f.options.ssh)} />
      </div>
    </div>
  )
}

function PortStatus({ forward: f }: { forward: Forward }) {
  const { edge } = useApp().state!
  const detail = useDetail(f.id)
  const several = f.targets.length > 1
  if (!edge.online)
    return <Empty>{edge.by === 'host' ? t('背景程式沒有在跑，看不到狀態。恢復之後會照原本的設定繼續轉送。') : t('轉送還沒啟動完成。')}</Empty>
  return (
    <>
      <Trouble forward={f} />
      <PublishHint port={f.port} protocol={f.protocol} />
      {!detail ? (
        <Loading />
      ) : (
        <>
          <dl className="figures">
            {[
              [t('現在的連線'), detail.conns],
              [t('總共'), detail.total],
              [t('送出｜資料量'), bytes(detail.sent)],
              [t('收到｜資料量'), bytes(detail.received)],
            ].map(([name, value]) => (
              <div key={name}>
                <dt>{name}</dt>
                <dd>{value}</dd>
              </div>
            ))}
          </dl>
          <section>
            <h2>{t('目標')}</h2>
            <ul className="targets">
              {statusTargets(detail).map((x) => (
                <li key={x.address}>
                  <Dot tone={f.paused ? 'off' : x.tone} />
                  <code>{x.address}</code>
                  {!f.paused && x.text && <small data-tone={x.tone}>{x.text}</small>}
                  {x.conns > 0 && <small>{t('{n}條連線', x.conns)}</small>}
                </li>
              ))}
            </ul>
          </section>
          <section>
            <h2>{t('最近的連線')}</h2>
            {detail.recent.length > 0 ? <Connections rows={detail.recent} several={several} /> : <Empty>{t('還沒有人連過。程式連{address}就會出現在這裡。', portText(f))}</Empty>}
          </section>
        </>
      )}
    </>
  )
}

const sections = {
  connection: ['dialTimeout', 'retryAfter', 'idleTimeout', 'maxConns', 'delay', 'allow', 'proxyProtocol'],
  tls: ['tls', 'certDomain', 'targetTLS', 'verifyTarget'],
  ssh: ['ssh'],
} satisfies Record<string, (keyof ForwardOptions)[]>

/** 改了別的才會出現的，或 UDP 沒有的欄位，不列在收合的那一行。 */
const later: (keyof ForwardOptions)[] = ['retryAfter', 'certDomain', 'verifyTarget']
/** 只有 TCP 能用的，換成 UDP 時要清掉。留著的話存不進去，又看不到是哪一格。 */
const onlyTCP = { tls: 'off', targetTLS: 'off', proxyProtocol: 'off', ssh: '' } satisfies Partial<ForwardOptions>

const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b)

interface AdvancedProps {
  forward: Forward
  errors: FieldErrors
  onChange: (part: Partial<ForwardOptions>) => void
}

function Advanced({ forward: f, errors, onChange }: AdvancedProps) {
  const { state } = useApp()
  const defaults = { ...state!.defaults.forward.options, balance: f.options.balance } // 怎麼分寫在目標下面
  const o = f.options
  const udp = f.protocol === 'udp'
  const names = forwardLabels()
  const several = f.targets.filter((x) => x.trim()).length > 1
  const err = (name: keyof ForwardOptions) => errors[`options.${name}`]
  const fold = (title: string, keys: (keyof ForwardOptions)[], children: ReactNode) => (
    <Fold title={title} note={list(keys.filter((k) => !later.includes(k) && !(udp && k in onlyTCP)).map((k) => names[k]))} changed={keys.filter((k) => !same(o[k], defaults[k])).length} broken={keys.some((k) => err(k))}>
      {children}
    </Fold>
  )
  const text = (name: 'dialTimeout' | 'retryAfter' | 'idleTimeout' | 'delay', placeholder: string, tip?: string) => (
    <Field label={names[name]} tip={tip} error={err(name)}>
      {(p) => <Text {...p} className="input-short" value={o[name]} placeholder={placeholder} onChange={(v) => onChange({ [name]: v })} />}
    </Field>
  )
  return (
    <>
      <div className="fields">
        {fold(
          t('連線｜設定的分類'),
          sections.connection,
          <>
            {text('dialTimeout', '5s')}
            {several && text('retryAfter', '10s')}
            {text('idleTimeout', udp ? '1m' : t('不限'))}
            <Field label={names.maxConns} tip={t('填 0 就不限。')} error={err('maxConns')}>
              {(p) => <NumberInput {...p} min={0} value={o.maxConns} onChange={(maxConns) => onChange({ maxConns })} />}
            </Field>
            {text('delay', t('不延遲'), t('目標的回應晚一點才送到，例如 200ms。用來試網路很慢的時候。'))}
            <Field label={names.allow} tip={t('一個位址，或像 172.17.0.0/16 這樣的範圍。')} error={err('allow')}>
              {(p) => <TextList {...p} label={t('來源｜連線')} placeholder={t('全部都收')} add={t('再加一個來源｜連線')} values={o.allow} onChange={(allow) => onChange({ allow })} />}
            </Field>
            {!udp && (
              <Field label={names.proxyProtocol} tip={t('用 PROXY protocol。目標要支援，不然會連不上。')} error={err('proxyProtocol')}>
                {(p) => <Select {...p} value={o.proxyProtocol} options={proxyVersions()} onChange={(proxyProtocol) => onChange({ proxyProtocol })} />}
              </Field>
            )}
          </>,
        )}
        {!udp &&
          fold(
            'TLS',
            sections.tls,
            <>
              <Field label={names.tls} tip={t('程式用加密連進來，例如 rediss://，解開之後再送給目標。')} error={err('tls')}>
                {(p) => <Select {...p} value={o.tls} options={tlsModes()} onChange={(tls) => onChange({ tls })} />}
              </Field>
              {o.tls !== 'off' && (
                <Field label={names.certDomain} tip={t('用 localhost 連的話不用填。')} error={err('certDomain')}>
                  {(p) => <Text {...p} value={o.certDomain} placeholder="cache.localhost" autoCapitalize="none" onChange={(certDomain) => onChange({ certDomain })} />}
                </Field>
              )}
              <Field label={names.targetTLS} tip={t('目標只收加密的連線時用，例如雲端的資料庫。')} error={err('targetTLS')}>
                {(p) => <Select {...p} value={o.targetTLS} options={tlsModes()} onChange={(targetTLS) => onChange({ targetTLS })} />}
              </Field>
              {o.targetTLS !== 'off' && (
                <Field label={names.verifyTarget} tip={t('自動：這台電腦上的伺服器不檢查，外部網站才檢查。')} error={err('verifyTarget')}>
                  {(p) => <Select {...p} value={o.verifyTarget} options={verifyModes()} onChange={(verifyTarget) => onChange({ verifyTarget })} />}
                </Field>
              )}
            </>,
          )}
        {!udp &&
          state!.edge.by === 'host' &&
          fold(
            'SSH',
            sections.ssh,
            <Field label={names.ssh} tip={t('用這台電腦的 ssh 登入。目標填那台主機看得到的位址。')} error={err('ssh')}>
              {(p) => <Text {...p} value={o.ssh} placeholder="me@bastion.example.com" autoCapitalize="none" onChange={(ssh) => onChange({ ssh })} />}
            </Field>,
          )}
      </div>
      {!same(o, defaults) && (
        <div className="row">
          <Button tone="quiet" className="add" onClick={() => onChange(structuredClone(defaults))}>
            {t('進階設定換回預設值')}
          </Button>
        </div>
      )}
    </>
  )
}

/** 新增和修改用同一張表單。沒有 id 的還沒存過。 */
export function PortForm({ forward: saved }: { forward: Forward }) {
  const { state, refresh, notify } = useApp()
  const [swapping, setSwapping] = useState<{ made: Forward; other: Forward } | null>(null)
  const adding = saved.id === ''
  const { draft, dirty, set, stored, discard } = useDraft(saved, undefined, keepForward)
  const { form, busy, errors, submit, clear } = useSubmit([saved.id])
  useEffect(() => {
    if (adding) form.current?.querySelector('input')?.focus({ preventScroll: true })
  }, [adding, form])
  const names = forwardLabels()
  const several = draft.targets.filter((x) => x.trim()).length > 1
  const show = (f: Forward) => navigate(`/ports/${f.id}`, { replace: true })
  const save = () =>
    submit(async () => {
      const other = adding && portTaker(state!.config!.forwards, draft) // 先存成暫停，再問要不要換過來
      const result = adding ? await api.forwards.add({ ...draft, paused: Boolean(other) }) : await api.forwards.save(draft)
      await stored(refresh)
      notify(adding ? t('已新增{domain}', forwardTitle(result)) : t('已儲存{name}', forwardTitle(result)))
      if (other) setSwapping({ made: result, other })
      else if (adding) show(result)
    })
  const options = (part: Partial<ForwardOptions>) => set({ options: { ...draft.options, ...part } })
  const advanced = <Advanced forward={draft} errors={errors} onChange={options} />
  return (
    <>
      <Form form={form} dirty={dirty} adding={adding} busy={busy} errors={errors} onSubmit={() => void save()} onDiscard={() => (clear(), adding ? navigate('/ports') : discard())}>
        <section>
          <div className="fields">
            <Field label={names.name} error={errors.name}>
              {(p) => <Text {...p} value={draft.name} placeholder={t('可以不填')} onChange={(name) => set({ name })} />}
            </Field>
            <Field label={names.protocol} error={errors.protocol}>
              <Segmented label={names.protocol} value={draft.protocol} options={forwardProtocols} onChange={(protocol) => set({ protocol, ...(protocol === 'udp' && { options: { ...draft.options, ...onlyTCP } }) })} />
            </Field>
            <Field label={names.port} tip={t('程式要連的 port。')} error={errors.port}>
              {(p) => (
                <>
                  <NumberInput {...p} min={1} max={65535} placeholder="5433" value={draft.port} onChange={(port) => set({ port })} />
                  <PublishHint port={draft.port} protocol={draft.protocol} />
                </>
              )}
            </Field>
            <Field label={names.targets} error={errors.targets}>
              {(p) => <TextList {...p} label={names.targets} placeholder="db.internal:5432" add={t('再加一個目標')} values={draft.targets} onChange={(targets) => set({ targets })} />}
            </Field>
            {several && (
              <Field label={names.balance} error={errors['options.balance']}>
                {(p) => <Select {...p} value={draft.options.balance} options={forwardBalances()} onChange={(balance) => options({ balance })} />}
              </Field>
            )}
          </div>
        </section>
        {adding ? (
          <div className="more">
            <Fold title={t('進階')} broken={Object.keys(errors).some((e) => e.startsWith('options.') && e !== 'options.balance')}>
              <div className="form">{advanced}</div>
            </Fold>
          </div>
        ) : (
          <section>
            <h2>{t('進階')}</h2>
            <p className="fine">{t('平常不用改。')}</p>
            {advanced}
          </section>
        )}
      </Form>
      {swapping && <SwapDialog forward={swapping.made} other={swapping.other} onClose={() => show(swapping.made)} />}
    </>
  )
}

/** ?from= 是要照哪一筆做一份新的。 */
function NewPort() {
  const { state } = useApp()
  const from = new URLSearchParams(useSearch()).get('from')
  const [made] = useState<Forward>(() => {
    const copied = state!.config?.forwards.find((f) => f.id === from)
    const blank = structuredClone(state!.defaults.forward)
    return copied ? { ...structuredClone(copied), id: '', rev: 0, paused: false, name: copied.name && `${copied.name} 2` } : { ...blank, port: NaN }
  })
  return (
    <>
      <title>{t('新增 port 轉送 - DevDomain')}</title>
      <Head title={t('新增 port 轉送')} />
      <div className="body">
        <PortForm forward={made} />
      </div>
    </>
  )
}

function PortMenu({ forward: f }: { forward: Forward }) {
  const { run } = useApp()
  const copy = useCopy()
  const [asking, setAsking] = useState(false)
  const name = forwardTitle(f)
  const remove = async () => {
    await api.forwards.remove(f.id)
    navigate('/ports', { replace: true, discard: true })
  }
  const undo = () => void run('undo', () => api.forwards.add(f), { done: t('已復原{domain}', name) })
  return (
    <>
      <Menu
        label={t('更多操作')}
        items={[
          [
            { label: t('複製位址'), icon: <Copy />, run: () => void copy(`localhost:${f.port}`) },
            { label: t('複製一份'), icon: <CopyPlus />, run: () => navigate(`/ports/new?from=${f.id}`) },
          ],
          [{ label: t('刪除'), icon: <Trash2 />, danger: true, run: () => setAsking(true) }],
        ]}
      >
        <Ellipsis />
      </Menu>
      {asking && (
        <Confirm title={t('要刪除{what}嗎？', name)} confirm={t('刪除')} busyKey={busyKey(f)} onClose={() => setAsking(false)} onConfirm={() => run(busyKey(f), remove, { done: t('已刪除{what}', name), action: { label: t('復原'), run: undo } })}>
          <p>{t('連{address}的程式會連不上。', portText(f))}</p>
        </Confirm>
      )}
    </>
  )
}

function PortDetail({ forward: f, tab }: { forward: Forward; tab: PortTab }) {
  const { edge } = useApp().state!
  const copy = useCopy()
  const name = forwardTitle(f)
  const { tone, text } = forwardStatus(f, edge)
  const service = edge.services?.[f.id]
  // 原因很長，寫在下面紅色的那一塊
  const short = tone !== 'bad' ? text : edge.state?.forwards[f.id]?.state === 'listening' ? t('SSH 沒有接上') : t('開不起來')
  return (
    <>
      <title>{`${name} - DevDomain`}</title>
      <Head
        title={
          <>
            <span className="domain">{name}</span>
            <IconButton label={t('複製位址')} onClick={() => copy(`localhost:${f.port}`)}>
              <Copy />
            </IconButton>
          </>
        }
        below={
          <p className="status" data-tone={tone}>
            <Dot tone={tone} />
            <span>{short}</span>
            {(f.name || f.protocol === 'udp') && <span className="status-copy">{portText(f)}</span>}
            {service && <span className="status-copy">{service}</span>}
          </p>
        }
      >
        <PortSwitch forward={f} />
        <PortMenu forward={f} />
      </Head>
      <Tabs
        label={name}
        items={[
          { to: `/ports/${f.id}`, title: t('狀態'), current: tab === 'status' },
          { to: `/ports/${f.id}/settings`, title: t('設定'), current: tab === 'settings' },
        ]}
      />
      <div className="body">{tab === 'status' ? <PortStatus forward={f} /> : <PortForm forward={f} />}</div>
    </>
  )
}

/** 把這台電腦的 port 接到別的地方。id 是空白就是清單，new 是新增。 */
export function PortsPage({ id, tab }: { id: string; tab: PortTab }) {
  const all = useApp().state!.config?.forwards ?? []
  const found = all.find((f) => f.id === id)
  if (id === 'new') return <NewPort />
  if (found) return <PortDetail key={found.id} forward={found} tab={tab} />
  if (!id) return <PortList all={all} />
  return (
    <>
      <title>DevDomain</title>
      <Head title={t('找不到這筆轉送')} />
      <div className="body">
        <Empty>
          {t('可能已經刪除了。')}
          <Link to="/ports">{t('回到 port 轉送')}</Link>
        </Empty>
      </div>
    </>
  )
}
