import { Copy, CopyPlus, Ellipsis, Play, Plus, Trash2 } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useCopy, useDraft, useSubmit } from '../hooks'
import type { Unit } from '../lib/amounts'
import { api } from '../lib/api'
import { type Forward, type ForwardConn, type ForwardDetail, type ForwardOptions, forwardStatus, forwardTarget, forwardTitle, keepForward, portTaker, portText, publishFlag, sshCommand } from '../lib/edge'
import { forwardLabels, forwardProtocols, proxyVersions, tlsModes } from '../lib/labels'
import { leftToRight, list, t } from '../lib/lang'
import type { PortTab } from '../lib/places'
import { poll } from '../lib/poll'
import type { FieldErrors } from '../lib/problems'
import { bytes, duration } from '../lib/requests'
import { same } from '../lib/same'
import { isSeveral } from '../lib/targets'
import { clock } from '../lib/time'
import { Link, navigate, useSearch } from '../router'
import { BalanceField, VerifyField } from '../site/dial-fields'
import { Alarm } from '../site/status'
import { TargetList } from '../site/target-list'
import { useApp } from '../state'
import { AmountField, Button, Field, IconButton, NumberInput, PauseIcon, Segmented, Select, Text, TextField } from '../ui/controls'
import { TextList } from '../ui/lists'
import { Confirm, Copyable, Menu } from '../ui/overlay'
import { Dot, Empty, Form, Group, Head, Loading, Tabs } from '../ui/page'

const busyKey = (f: Forward) => `forward:${f.id}`

/** 沒有背景程式時，port 要在建立 container 的時候先開放。 */
export function PublishHint({ port, protocol = 'tcp' }: { port: number; protocol?: Forward['protocol'] }) {
  const { edge } = useApp().state!
  if (edge.by !== 'container' || !port) return null
  return (
    <div className="hosts">
      <p>{t('建立 container 時請加上以下參數，才能從這台電腦連線。')}</p>
      <Copyable label={t('需要的參數')} text={publishFlag(port, protocol)} />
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
    <Confirm title={t('要切換為{name}嗎？', name)} confirm={t('切換')} safe busyKey={busyKey(f)} onClose={onClose} onConfirm={() => run(busyKey(f), swap, { done: t('{port}已切換為{name}', f.port, name) })}>
      <p>{t('{port}目前由{name}使用，切換時會將其暫停。', f.port, called(other))}</p>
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
            <p>{t('將本機的 port 轉送到其他主機，支援 TCP 和 UDP，例如資料庫、Redis。')}</p>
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
            <th className="num">{t('連線時間')}</th>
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
                {c.open ? t('連線中') : c.end}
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
      {t('重試')}
    </Button>
  )
  if (now.state === 'busy') return <Alarm title={now.why}>{t('釋放後會自動恢復。')}</Alarm>
  if (now.state === 'broken') return <Alarm title={now.why}>{again}</Alarm>
  if (now.ssh?.state === 'retrying')
    return (
      <Alarm title={t('SSH 連線中斷，正在重試')} detail={now.ssh.why}>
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
        <p>{t('請先在終端機執行以下指令，確認可以登入後按「重試」。')}</p>
        <Copyable label={t('連線到 SSH 主機的指令')} text={sshCommand(f.options.ssh)} />
      </div>
    </div>
  )
}

function PortStatus({ forward: f }: { forward: Forward }) {
  const { edge } = useApp().state!
  const detail = useDetail(f.id)
  const several = f.targets.length > 1
  if (!edge.online)
    return <Empty>{edge.by === 'host' ? t('背景程式未執行，無法取得狀態。恢復執行後會繼續轉送。') : t('轉送功能啟動中。')}</Empty>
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
              [t('目前連線'), detail.conns],
              [t('總計'), detail.total],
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
            <ul className="endpoints">
              {detail.targets.map((x) => {
                const { tone, text } = forwardTarget(f, x)
                return (
                  <li key={x.address}>
                    <Dot tone={tone} />
                    <code>{x.address}</code>
                    {text && <small data-tone={tone}>{text}</small>}
                    {x.conns > 0 && <small>{t('{n}條連線', x.conns)}</small>}
                  </li>
                )
              })}
            </ul>
          </section>
          <section>
            <h2>{t('最近的連線')}</h2>
            {detail.recent.length > 0 ? <Connections rows={detail.recent} several={several} /> : <Empty>{t('尚無連線。程式連線到{address}後會顯示在這裡。', portText(f))}</Empty>}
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
  const err = (name: keyof ForwardOptions) => errors[`options.${name}`]
  const group = { values: o, defaults, at: 'options.', errors, names, later: udp ? [...later, ...(Object.keys(onlyTCP) as (keyof ForwardOptions)[])] : later }
  const amount = (name: 'dialTimeout' | 'retryAfter' | 'idleTimeout' | 'delay', units: readonly Unit[], rest: { usual?: string; none?: string; tip?: string }) => (
    <AmountField {...rest} label={names[name]} error={err(name)} value={o[name]} units={units} onChange={(v) => onChange({ [name]: v })} />
  )
  const text = (name: 'certDomain' | 'ssh', placeholder: string, tip?: string) => (
    <TextField label={names[name]} tip={tip} error={err(name)} wide value={o[name]} placeholder={placeholder} onChange={(v) => onChange({ [name]: v })} />
  )
  return (
    <>
      <div className="fields">
        <Group {...group} title={t('連線｜設定的分類')} keys={sections.connection}>
          {amount('dialTimeout', ['ms', 's', 'm'], { usual: '5s' })}
          {isSeveral(f) && amount('retryAfter', ['ms', 's', 'm'], { usual: '10s', tip: t('無法連線的目標，經過這段時間後再次嘗試。') })}
          {amount('idleTimeout', ['s', 'm', 'h'], udp ? { usual: '1m' } : { none: t('不限') })}
          <Field label={names.maxConns} tip={t('0 代表不限。')} error={err('maxConns')}>
            {(p) => <NumberInput {...p} min={0} value={o.maxConns} onChange={(maxConns) => onChange({ maxConns })} />}
          </Field>
          {amount('delay', ['ms', 's'], { usual: '200ms', none: t('不延遲'), tip: t('延後傳回目標的回應。') })}
          <Field label={names.allow} tip={t('IP 位址或範圍，例如 172.17.0.0/16。')} error={err('allow')}>
            {(p) => <TextList {...p} label={t('來源｜連線')} placeholder={t('全部允許')} add={t('新增來源')} values={o.allow} onChange={(allow) => onChange({ allow })} />}
          </Field>
          {!udp && (
            <Field label={names.proxyProtocol} tip={t('使用 PROXY protocol，目標必須支援。')} error={err('proxyProtocol')}>
              {(p) => <Select {...p} value={o.proxyProtocol} options={proxyVersions()} onChange={(proxyProtocol) => onChange({ proxyProtocol })} />}
            </Field>
          )}
        </Group>
        {!udp && (
          <Group {...group} title="TLS" keys={sections.tls}>
            <Field label={names.tls} tip={t('接收程式的加密連線，例如 rediss://，解密後再傳給目標。')} error={err('tls')}>
              {(p) => <Select {...p} value={o.tls} options={tlsModes()} onChange={(tls) => onChange({ tls })} />}
            </Field>
            {o.tls !== 'off' && text('certDomain', 'cache.localhost', t('使用 localhost 連線時不需填寫。'))}
            <Field label={names.targetTLS} tip={t('目標只接受加密連線時使用，例如雲端資料庫。')} error={err('targetTLS')}>
              {(p) => <Select {...p} value={o.targetTLS} options={tlsModes()} onChange={(targetTLS) => onChange({ targetTLS })} />}
            </Field>
            {o.targetTLS !== 'off' && <VerifyField value={o.verifyTarget} error={err('verifyTarget')} onChange={(verifyTarget) => onChange({ verifyTarget })} />}
          </Group>
        )}
        {!udp && state!.edge.by === 'host' && (
          <Group {...group} title="SSH" keys={sections.ssh}>
            {text('ssh', 'me@bastion.example.com', t('使用這台電腦的 ssh 登入。目標請填 SSH 主機可連線的位址。'))}
          </Group>
        )}
      </div>
      {!same(o, defaults) && (
        <div className="row">
          <Button tone="quiet" className="add" onClick={() => onChange(structuredClone(defaults))}>
            {t('還原進階設定的預設值')}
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
  const { form, busy, errors, submit, clear } = useSubmit([saved.id], { value: draft, ask: () => [api.check('forward', draft)] })
  useEffect(() => {
    if (adding) form.current?.querySelector('input')?.focus({ preventScroll: true })
  }, [adding, form])
  const names = forwardLabels()
  const states = state!.edge.state?.forwards[saved.id]?.targets ?? []
  const statusOf = (target: string) => {
    const now = states.find((x) => x.address === target)
    return now && !saved.paused ? forwardTarget(draft, now) : undefined
  }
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
  return (
    <>
      <Form form={form} dirty={dirty} adding={adding} busy={busy} errors={errors} onSubmit={() => void save()} onDiscard={() => (clear(), adding ? navigate('/ports') : discard())}>
        <section>
          <h2>{t('基本')}</h2>
          <div className="fields">
            <Field label={names.name} error={errors.name}>
              {(p) => <Text {...p} value={draft.name} placeholder={t('選填')} onChange={(name) => set({ name })} />}
            </Field>
            <Field label={names.protocol} error={errors.protocol}>
              <Segmented label={names.protocol} value={draft.protocol} options={forwardProtocols} onChange={(protocol) => set({ protocol, ...(protocol === 'udp' && { options: { ...draft.options, ...onlyTCP } }) })} />
            </Field>
            <Field label={names.port} tip={t('程式連線使用的 port。')} error={errors.port}>
              {(p) => (
                <>
                  <NumberInput {...p} min={1} max={65535} placeholder="5433" value={draft.port} onChange={(port) => set({ port })} />
                  <PublishHint port={draft.port} protocol={draft.protocol} />
                </>
              )}
            </Field>
            <Field label={names.targets} error={errors.targets}>
              {(p) => <TargetList {...p} value={draft} placeholder="db.internal:5432" balance={draft.options.balance} statusOf={statusOf} onChange={set} />}
            </Field>
            {isSeveral(draft) && <BalanceField forward value={draft.options.balance} error={errors['options.balance']} onChange={(balance) => options({ balance })} />}
          </div>
        </section>
        <section>
          <h2>{t('進階')}</h2>
          <Advanced forward={draft} errors={errors} onChange={options} />
        </section>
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
          <p>{t('使用{address}的程式將無法連線。', portText(f))}</p>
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
  const short = tone !== 'bad' ? text : edge.state?.forwards[f.id]?.state === 'listening' ? t('SSH 未連線') : t('無法啟動')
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
          {t('可能已刪除。')}
          <Link className="btn btn-plain" to="/ports">{t('回到 port 轉送')}</Link>
        </Empty>
      </div>
    </>
  )
}
