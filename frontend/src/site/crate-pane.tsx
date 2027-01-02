import { Boxes, ChevronRight, Copy, PanelRightClose, PanelRightOpen } from 'lucide-react'
import { type ReactNode, useId } from 'react'
import { useCopy } from '../hooks'
import { api } from '../lib/api'
import { type Bundle, groupsUsing } from '../lib/bundles'
import { crateKey, crateLink, crateLinkTo, dotted, imageOf, shortId, shortOf, whereIs } from '../lib/crates'
import { leftToRight, t } from '../lib/lang'
import { bytes } from '../lib/requests'
import { lasting } from '../lib/time'
import type { Crate } from '../lib/types'
import { percent, totalOf, usageKey, type Usages } from '../lib/usage'
import { useRemembered } from '../preferences'
import { Link } from '../router'
import { useApp } from '../state'
import { IconButton } from '../ui/controls'
import { About, Dot } from '../ui/page'
import { Addresses, type BundleProps, InGroups, useBundle, useCrate } from './bundle'
import { CrateIcon, CrateTile, toneOf } from './crate-cards'
import { CrateConsole } from './crates'
import { DomainTag } from './tags'
import { useAnswer } from './stack-form'
import { Trend } from './usages'

interface TreeProps {
  bundles: Bundle[]
  /** 選到的是哪一個，寫法跟網址的一樣。 */
  chosen: string
  folded: string[]
  onFold: (bundle: Bundle, folded: boolean) => void
}

/** 左邊的清單：每個 compose 專案，下面是裡面的 container。 */
export function CrateTree({ bundles, chosen, folded, onFold }: TreeProps) {
  return (
    <ul className="crate-tree">
      {bundles.map((b) => {
        const shut = folded.includes(b.id) && !b.crates.some((c) => crateKey(c) === chosen) // 選到的那一個一定看得到
        const on = b.crates.filter((c) => c.state !== 'stopped').length
        return (
          <li key={b.key}>
            <div className="crate-branch">
              {b.crates.length > 0 ? (
                <button type="button" className="fold" aria-expanded={!shut} aria-label={t('{name}的 container', b.title)} onClick={() => onFold(b, !shut)}>
                  <ChevronRight />
                </button>
              ) : (
                <span />
              )}
              {b.find ? (
                <Link replace to={crateLinkTo(b.find)} className="item" aria-current={chosen === b.find ? 'page' : undefined}>
                  <Dot tone={toneOf(b.crates)} />
                  <b>{b.title}</b>
                  {b.crates.length > 0 && <small>{leftToRight(`${on} / ${b.crates.length}`)}</small>}
                </Link>
              ) : (
                <span className="item">
                  <b>{b.title}</b>
                </span>
              )}
            </div>
            {!shut && (
              <ul>
                {b.crates.map((c) => (
                  <li key={c.name}>
                    <Link replace to={crateLink(c)} className="item" title={c.name} aria-current={chosen === crateKey(c) ? 'page' : undefined}>
                      <Dot tone={toneOf([c])} />
                      <span>{shortOf(c)}</span>
                      {c.ports[0] !== undefined && <small>{c.ports[0]}</small>}
                    </Link>
                  </li>
                ))}
              </ul>
            )}
          </li>
        )
      })}
    </ul>
  )
}

const Fact = ({ name, children }: { name: string; children: ReactNode }) => (
  <div>
    <dt>{name}</dt>
    <dd>{children}</dd>
  </div>
)

function Meters({ items }: { items: { name: string; now: string; values: number[] }[] }) {
  return (
    <div className="meters">
      {items.map(({ name, now, values }) => (
        <div key={name}>
          <small>{name}</small>
          <b>{now}</b>
          <Trend values={values} label={t('{name}的變化', name)} />
        </div>
      ))}
    </div>
  )
}

/** 停掉的不會再印，讀一次就好。 */
const LOG_EVERY = 5000

/** 可以複製的一段。編號太長的只寫前面。 */
function Value({ name, text, full = text }: { name: string; text: string; full?: string }) {
  const copy = useCopy()
  return (
    <span className="value">
      <code title={full}>{shortId(text)}</code>
      <IconButton label={t('複製{what}', name)} onClick={() => void copy(full)}>
        <Copy />
      </IconButton>
    </span>
  )
}

interface ColumnsProps {
  icon: ReactNode
  title: string
  status: ReactNode
  actions: ReactNode
  note?: string
  /** 右邊那一欄，可以收起來。 */
  info: ReactNode
  children: ReactNode
}

/** 中間是主要的內容，右邊是用量和資料。收起來之後，換別的 container 或下次打開都一樣。 */
function Columns({ icon, title, status, actions, note, info, children }: ColumnsProps) {
  const [hidden, hide] = useRemembered('crate-info', '')
  const shown = hidden === ''
  const id = useId()
  return (
    <>
      <div className="crate-pane">
        <header>
          {icon}
          <div className="crate-main">
            <h2>{title}</h2>
            {status}
          </div>
          <div className="row-actions">
            {actions}
            <IconButton className="turn" label={shown ? t('收合資訊') : t('展開資訊')} aria-expanded={shown} aria-controls={shown ? id : undefined} onClick={() => hide(shown ? 'hidden' : '')}>
              {shown ? <PanelRightClose /> : <PanelRightOpen />}
            </IconButton>
          </div>
        </header>
        <About text={note} />
        {children}
      </div>
      {shown && (
        <aside className="crate-info" id={id} aria-label={t('資訊')} tabIndex={0} data-scrolls>
          {info}
        </aside>
      )}
    </>
  )
}

interface PaneProps {
  usages: Usages
  onDone: () => void
}

/** 一個 container 的詳細。 */
export function CratePane({ crate, bundle, usages, onDone }: PaneProps & { crate: Crate; bundle: Bundle }) {
  const { state } = useApp()
  const { title, tone, text, note, domains, actions, dialogs } = useCrate(crate, onDone)
  const groups = groupsUsing(crate, state?.host.state?.groups ?? [])
  const { got } = useAnswer(crate.own ? '' : crateKey(crate), () => api.host.volumes(crate))
  const used = usages.now[usageKey(crate)]
  const past = usages.past[usageKey(crate)] ?? []
  const file = bundle.file.split(',')[0]!
  return (
    <Columns
      icon={<CrateIcon crate={crate} />}
      title={title}
      status={
        <p className="status" data-tone={tone}>
          <Dot tone={tone} />
          <span>{crate.finished ? t('已執行完畢') : dotted(text, crate.up > 0 ? lasting(crate.up) : '')}</span>
        </p>
      }
      actions={actions}
      note={note}
      info={
        <>
          {used && (
            <Meters
              items={[
                { name: 'CPU', now: percent(used.cpu), values: past.map((u) => u.cpu) },
                { name: t('記憶體'), now: bytes(used.memory), values: past.map((u) => u.memory) },
              ]}
            />
          )}
          <dl className="crate-facts">
            {crate.ports.length > 0 && (
              <Fact name={t('網址和 port')}>
                <Addresses crate={crate} />
              </Fact>
            )}
            {domains.length > 0 && (
              <Fact name={t('網域')}>
                {domains.map((d) => (
                  <DomainTag key={d.key} item={d} />
                ))}
              </Fact>
            )}
            {groups.length > 0 && (
              <Fact name={t('群組')}>
                <InGroups groups={groups} />
              </Fact>
            )}
            <Fact name="image">
              <Value name="image" text={imageOf(crate.image)} full={crate.image} />
            </Fact>
            <Fact name={t('名稱')}>
              <Value name={t('名稱')} text={dotted(crate.name, whereIs(crate.engine))} full={crate.name} />
            </Fact>
            {got && got.volumes.length > 0 && (
              <Fact name="volume">
                {got.volumes.map((v) => (
                  <Value key={v.name} name="volume" text={v.name} />
                ))}
              </Fact>
            )}
            {bundle.find && (
              <Fact name={t('compose 檔')}>
                <Value name={t('compose 檔')} text={file} />
              </Fact>
            )}
          </dl>
        </>
      }
    >
      {crate.own && <p>{t('DevDomain 本身，無法操作')}</p>}
      <section className="crate-log">
        <CrateConsole key={crateKey(crate)} need={crate} every={crate.state === 'stopped' ? null : LOG_EVERY} />
      </section>
      {dialogs}
    </Columns>
  )
}

/** 整個 compose 專案的詳細。 */
export function BundlePane({ usages, ...rest }: PaneProps & BundleProps) {
  const { bundle, onDone } = rest
  const { title, crates, file } = bundle
  const { none, note, tone, text, groups, actions, dialogs, news } = useBundle(rest)
  const used = totalOf(crates, usages.now)
  // 每個 container 的次數一樣多，照順序加起來
  const past = crates.flatMap((c) => (usages.past[usageKey(c)] ? [usages.past[usageKey(c)]!] : []))
  const length = Math.min(...past.map((p) => p.length))
  const sums = (part: 'cpu' | 'memory') => (past.length === 0 ? [] : Array.from({ length }, (_, i) => past.reduce((sum, p) => sum + p[p.length - length + i]![part], 0)))
  return (
    <Columns
      icon={
        <span className="crate-icon">
          <Boxes aria-hidden="true" />
        </span>
      }
      title={title}
      status={
        <p className="status" data-tone={tone}>
          <Dot tone={tone} />
          <span>{text}</span>
        </p>
      }
      actions={actions}
      note={note}
      info={
        <>
          {used && (
            <Meters
              items={[
                { name: 'CPU', now: percent(used.cpu), values: sums('cpu') },
                { name: t('記憶體'), now: bytes(used.memory), values: sums('memory') },
              ]}
            />
          )}
          <dl className="crate-facts">
            {groups.length > 0 && (
              <Fact name={t('群組')}>
                <InGroups groups={groups} />
              </Fact>
            )}
            <Fact name={t('compose 檔')}>
              {file.split(',').map((one) => (
                <Value key={one} name={t('compose 檔')} text={one} />
              ))}
            </Fact>
          </dl>
        </>
      }
    >
      {news}
      {!none && (
        <ul className="crate-tiles" data-scrolls>
          {crates.map((c) => (
            <CrateTile key={c.name} crate={c} usages={usages} onDone={onDone} />
          ))}
        </ul>
      )}
      {dialogs}
    </Columns>
  )
}
