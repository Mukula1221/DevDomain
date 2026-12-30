import { Boxes, ChevronRight } from 'lucide-react'
import { type ReactNode, useEffect, useState } from 'react'
import { api } from '../lib/api'
import { type Bundle, groupsUsing } from '../lib/bundles'
import { crateKey, crateLink, crateLinkTo, dotted, imageOf, shortOf, whereIs } from '../lib/crates'
import { leftToRight, list, t } from '../lib/lang'
import { poll } from '../lib/poll'
import { messageOf } from '../lib/problems'
import { bytes } from '../lib/requests'
import { lasting } from '../lib/time'
import type { Crate } from '../lib/types'
import { percent, totalOf, usageKey, type Usages } from '../lib/usage'
import { Link } from '../router'
import { useApp } from '../state'
import { Button } from '../ui/controls'
import { About, Dot, Empty } from '../ui/page'
import { Addresses, type BundleProps, InGroups, useBundle, useCrate } from './bundle'
import { CrateIcon, CrateTile, toneOf } from './crate-cards'
import { CrateLog } from './crates'
import { Console } from './log'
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

const Fact = ({ name, wide, children }: { name: string; wide?: boolean; children: ReactNode }) => (
  <div data-wide={wide || undefined}>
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

const TAIL = 12
const LOG_EVERY = 5000

/** 最後幾行 log。停掉的也看得到，常常就是要找為什麼停掉。 */
function LastLog({ crate: { engine, name, state } }: { crate: Crate }) {
  const [text, setText] = useState<string>()
  const [wrong, setWrong] = useState('')
  const [reading, setReading] = useState(false)
  useEffect(
    () =>
      poll(async () => {
        try {
          setText((await api.host.containerLog(engine, name)).text)
          setWrong('')
        } catch (e) {
          setWrong(messageOf(e))
        }
        return state === 'stopped' ? null : LOG_EVERY
      }),
    [engine, name, state],
  )
  const last = (text ?? '').trimEnd().split('\n').slice(-TAIL).join('\n')
  return (
    <section className="last-log">
      <header>
        <h3>{t('最新的 log')}</h3>
        <Button tone="quiet" className="btn-small" onClick={() => setReading(true)}>
          {t('檢視全部')}
        </Button>
      </header>
      {wrong ? <p className="form-error">{wrong}</p> : last.trim() ? <Console text={last} words="" run={name} label={t('{name}的 log', name)} /> : text !== undefined && <Empty>{t('尚無 log。')}</Empty>}
      {reading && <CrateLog need={{ engine, name, file: '', project: '', service: '' }} onClose={() => setReading(false)} />}
    </section>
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
  return (
    <div className="crate-pane">
      <header>
        <CrateIcon crate={crate} />
        <div className="crate-main">
          <h2>{title}</h2>
          <p className="status" data-tone={tone}>
            <Dot tone={tone} />
            <span>{crate.finished ? t('已執行完畢') : dotted(text, crate.up > 0 ? lasting(crate.up) : '')}</span>
          </p>
        </div>
        <div className="row-actions">{actions}</div>
        {dialogs}
      </header>
      <About text={note} />
      {crate.own && <p>{t('DevDomain 本身，無法操作')}</p>}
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
          <code>{imageOf(crate.image)}</code>
        </Fact>
        <Fact name={t('名稱')}>
          <code>{dotted(crate.name, whereIs(crate.engine))}</code>
        </Fact>
        {got && got.volumes.length > 0 && (
          <Fact name="volume">
            {got.volumes.map((v) => (
              <code key={v.name} title={v.path}>
                {v.name}
              </code>
            ))}
          </Fact>
        )}
        {bundle.find && (
          <Fact name={t('compose 檔')} wide>
            <code>{bundle.file.split(',')[0]}</code>
          </Fact>
        )}
      </dl>
      <LastLog key={crateKey(crate)} crate={crate} />
    </div>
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
    <div className="crate-pane">
      <header>
        <span className="crate-icon">
          <Boxes aria-hidden="true" />
        </span>
        <div className="crate-main">
          <h2>{title}</h2>
          <p className="status" data-tone={tone}>
            <Dot tone={tone} />
            <span>{text}</span>
          </p>
        </div>
        {actions && <div className="row-actions">{actions}</div>}
        {dialogs}
      </header>
      <About text={note} />
      {news}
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
        <Fact name={t('compose 檔')} wide>
          <code>{list(file.split(','))}</code>
        </Fact>
      </dl>
      {!none && (
        <ul className="crate-tiles">
          {crates.map((c) => (
            <CrateTile key={c.name} crate={c} usages={usages} onDone={onDone} />
          ))}
        </ul>
      )}
    </div>
  )
}
