import { Boxes, ChevronRight, Clock, Container as Box, Database, Globe, MemoryStick } from 'lucide-react'
import { bundleState, type CrateFilter } from '../lib/bundles'
import { crateKey, crateLink, crateLinkTo, imageOf, kindOf } from '../lib/crates'
import { leftToRight, t } from '../lib/lang'
import { bytes } from '../lib/requests'
import { lasting } from '../lib/time'
import type { Crate } from '../lib/types'
import { percent, totalOf, usageKey, type Usages } from '../lib/usage'
import { Link } from '../router'
import { About, Dot } from '../ui/page'
import { Addresses, type BundleProps, InGroups, useBundle, useCrate } from './bundle'

const icons = { data: Database, web: Globe, other: Box }

/** container 的圖示，右下角的圓點是狀態。旁邊已經寫了狀態的不用圓點。 */
export function CrateIcon({ crate, tone, text }: { crate: Crate; tone?: ReturnType<typeof useCrate>['tone']; text?: string }) {
  const Icon = icons[kindOf(crate)]
  return (
    <span className="crate-icon" data-tone={tone}>
      <Icon aria-hidden="true" />
      {tone && <Dot tone={tone} label={text} />}
    </span>
  )
}

interface TileProps {
  crate: Crate
  usages: Usages
  onDone: () => void
}

/** 一個 container。點了看詳細，裡面的按鈕和網址各做各的。 */
export function CrateTile({ crate, usages, onDone }: TileProps) {
  const { title, tone, text, spelled, note, groups, actions, dialogs } = useCrate(crate, onDone, true)
  const used = usages.now[usageKey(crate)]
  return (
    <li className="crate-tile" data-tone={tone}>
      <CrateIcon crate={crate} tone={tone} text={spelled ? undefined : text} />
      <div className="tile-name">
        <b>
          <Link to={crateLink(crate)} title={crate.name} data-find={crateKey(crate)}>
            {title}
          </Link>
        </b>
        {spelled ? (
          <span className="state" data-tone={tone}>
            {text}
          </span>
        ) : (
          <small title={crate.image}>{crate.finished ? t('已執行完畢') : leftToRight(imageOf(crate.image))}</small>
        )}
      </div>
      <div className="row-actions">{actions}</div>
      <About text={note} line />
      <div className="tile-foot">
        <Addresses crate={crate} />
        <InGroups groups={groups} />
        {used && (
          <small className="measure" title={t('記憶體')}>
            <MemoryStick />
            {bytes(used.memory)}
          </small>
        )}
        {crate.up > 0 && (
          <small className="measure" title={t('執行時間')}>
            <Clock />
            {lasting(crate.up)}
          </small>
        )}
        {crate.own && <small>{t('DevDomain 本身，無法操作')}</small>}
      </div>
      {dialogs}
    </li>
  )
}

interface CardProps extends BundleProps {
  usages: Usages
  /** 只有不屬於 compose 的時候不用寫標題。 */
  headless?: boolean
  folded: boolean
  onFold: (folded: boolean) => void
}

/** 一個 compose 專案一張卡片，裡面的 container 用方塊排。 */
export function CrateCard({ usages, headless, folded, onFold, ...rest }: CardProps) {
  const { bundle, onDone } = rest
  const { title, find, crates } = bundle
  const { none, line, note, tone, text, spelled, partial, groups, actions, dialogs, news } = useBundle(rest)
  const used = totalOf(crates, usages.now)
  const on = crates.filter((c) => c.state !== 'stopped').length
  return (
    <li className="crate-card" data-tone={tone}>
      {!headless && (
        <header>
          {none ? (
            <span />
          ) : (
            <button type="button" className="fold" aria-expanded={!folded} aria-label={t('{name}的 container', title)} onClick={() => onFold(!folded)}>
              <ChevronRight />
            </button>
          )}
          <span className="crate-icon">{find ? <Boxes aria-hidden="true" /> : <Box aria-hidden="true" />}</span>
          <div className="crate-main">
            <b>
              {find ? (
                <Link to={crateLinkTo(find)} data-find={find}>
                  {title}
                </Link>
              ) : (
                title
              )}
              {spelled && find && !partial && (
                <span className="state" data-tone={tone}>
                  {text}
                </span>
              )}
              <InGroups groups={groups} />
            </b>
            <About text={note} line />
            {line && <small title={line}>{leftToRight(line)}</small>}
          </div>
          <dl className="numbers">
            {!none && (
              <div>
                <dt>{t('執行中')}</dt>
                <dd>{leftToRight(`${on} / ${crates.length}`)}</dd>
              </div>
            )}
            {used && (
              <>
                <div>
                  <dt>CPU</dt>
                  <dd>{percent(used.cpu)}</dd>
                </div>
                <div>
                  <dt>{t('記憶體')}</dt>
                  <dd>{bytes(used.memory)}</dd>
                </div>
              </>
            )}
          </dl>
          {actions && <div className="row-actions">{actions}</div>}
          {dialogs}
        </header>
      )}
      {news}
      {!folded && !none && (
        <ul className="crate-tiles">
          {crates.map((c) => (
            <CrateTile key={c.name} crate={c} usages={usages} onDone={onDone} />
          ))}
        </ul>
      )}
    </li>
  )
}

/** 搜尋框旁邊的篩選。 */
export const crateFilters = (): (readonly [CrateFilter, string])[] => [
  ['all', t('全部')],
  ['on', t('執行中')],
  ['off', t('未執行')],
]

/** 左邊清單上，整個 compose 的圓點。 */
export const toneOf = (crates: Crate[]) => bundleState(crates).tone
