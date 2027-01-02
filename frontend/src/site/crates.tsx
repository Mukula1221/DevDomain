import { MoreHorizontal, Play, RotateCw, ScrollText, Square, SquareTerminal } from 'lucide-react'
import { type ReactNode, useCallback, useEffect, useRef, useState } from 'react'
import { api } from '../lib/api'
import { crateStatus, dotted, nameOf, whereIs } from '../lib/crates'
import type { Item } from '../lib/items'
import { t } from '../lib/lang'
import { poll } from '../lib/poll'
import { messageOf } from '../lib/problems'
import { localPorts } from '../lib/sites'
import type { Containers, Crate, CrateStatus, Need, Site } from '../lib/types'
import { useApp } from '../state'
import { Button } from '../ui/controls'
import { Dialog, Menu, type MenuItem } from '../ui/overlay'
import { Dot, Empty, Loading } from '../ui/page'
import { Console } from './log'
import { LogToolbar } from './requests'

const LOG_EVERY = 2000

/** 多久之後再讀一次 log，null 是不讀了。讀不到時，停掉的也要再試，不然會一直停在錯誤訊息。 */
export const readAgain = (live: boolean, every: number | null, failed: boolean) => (live ? (failed ? LOG_EVERY : every) : null)

interface LogProps {
  need: Pick<Need, 'engine' | 'name'>
  /** 多久讀一次，null 是讀一次就好，例如已經停掉的。 */
  every?: number | null
}

/** container 的 log。視窗和詳細畫面用同一份。 */
export function CrateConsole({ need: { engine, name }, every = LOG_EVERY }: LogProps) {
  const [text, setText] = useState<string>()
  const [wrong, setWrong] = useState('')
  const [query, setQuery] = useState('')
  const [live, setLive] = useState(true)
  useEffect(
    () =>
      poll(async () => {
        let failed = false
        try {
          setText((await api.host.containerLog(engine, name)).text)
          setWrong('')
        } catch (e) {
          setWrong(messageOf(e))
          failed = true
        }
        return readAgain(live, every, failed)
      }),
    [engine, name, live, every],
  )
  return (
    <>
      <LogToolbar live={live} onLive={setLive} query={query} onQuery={setQuery} />
      {wrong ? <p className="form-error">{wrong}</p> : text === undefined ? <Loading /> : text.trim() === '' ? <Empty>{t('尚無 log。')}</Empty> : <Console text={text} words={query.trim().toLowerCase()} run={name} label={t('{name}的 log', name)} />}
    </>
  )
}

export const CrateLog = ({ need, onClose }: { need: Need; onClose: () => void }) => (
  <Dialog wide title={t('{name}的 log', need.name)} onClose={onClose}>
    <CrateConsole need={need} />
  </Dialog>
)

interface ActionsProps {
  need: Need
  state: CrateStatus
  /** 整組時有一部分沒開，兩個按鈕都要有。 */
  partial?: boolean
  small?: boolean
  /** 只有圖示，名稱滑過去看。 */
  icons?: boolean
  /** DevDomain 自己，只能看 log。 */
  readOnly?: boolean
  /** 用陣列分組，中間會畫一條線。 */
  more?: MenuItem[][]
  onDone?: () => void
}

/** 啟動、停止一個 container，或整個 compose 檔。 */
export function CrateActions({ need, state, partial, small, icons = false, readOnly = false, more = [], onDone }: ActionsProps) {
  const { run, isBusy } = useApp()
  const [reading, setReading] = useState(false)
  const name = nameOf(need)
  const key = `container:${need.engine}:${name}:${need.name ? '' : need.file}`
  const busy = isBusy(key)
  const up = state === 'running' || state === 'starting' || state === 'unhealthy'
  const act = (action: 'start' | 'stop' | 'restart') => run(key, () => api.host.container(action, need)).then(onDone)
  const button = (action: 'start' | 'stop', icon: ReactNode, short: string, label: string) => (
    <Button key={action} tone={icons ? 'quiet' : 'plain'} className={icons ? 'btn-small btn-icon' : small ? 'btn-small' : ''} aria-label={label} title={icons ? short : undefined} busy={busy} onClick={() => act(action)}>
      {!busy && icon}
      {!icons && short}
    </Button>
  )
  const items = [
    [
      ...(up && !readOnly ? [{ label: t('重新啟動'), icon: <RotateCw />, disabled: busy, run: () => void act('restart') }] : []),
      ...(need.name && state !== 'missing' ? [{ label: t('檢視 log'), icon: <ScrollText />, run: () => setReading(true) }] : []),
      ...(need.name && up && !readOnly ? [{ label: t('開啟終端機'), icon: <SquareTerminal />, run: () => void run(`terminal:${need.engine}:${name}`, () => api.host.containerTerminal(need)) }] : []),
    ],
    ...more,
  ]
  return (
    <>
      {!readOnly && (!up || partial) && button('start', <Play />, t('啟動'), t('啟動{name}', name))}
      {!readOnly && up && button('stop', <Square />, t('停止'), t('停止{name}', name))}
      {items.flat().length > 0 ? (
        <Menu label={t('{name}的更多操作', name)} items={items}>
          <MoreHorizontal />
        </Menu>
      ) : (
        <span className="icon-btn blank" aria-hidden="true" />
      )}
      {reading && <CrateLog need={need} onClose={() => setReading(false)} />}
    </>
  )
}

interface Row {
  need: Need
  state: CrateStatus
  detail: ReactNode
}

export function CrateRows({ rows, onDone }: { rows: Row[]; onDone?: () => void }) {
  if (rows.length === 0) return null
  return (
    <ul className="rows bundles">
      {rows.map(({ need, state, detail }) => {
        const { tone, text } = crateStatus(state)
        const quiet = state === 'running' || state === 'stopped' // 看圓點和按鈕就知道
        return (
          <li key={need.engine + need.name + need.file}>
            <Dot tone={tone} label={quiet ? text : undefined} />
            <b className="row-name">{nameOf(need)}</b>
            <div className="row-text">
              <small>{detail}</small>
              {!quiet && (
                <span className="state" data-tone={tone}>
                  {text}
                </span>
              )}
            </div>
            <div className="row-actions">
              <CrateActions small need={need} state={state} onDone={onDone} />
            </div>
          </li>
        )
      })}
    </ul>
  )
}

const EVERY = 5000

interface Watching {
  /** 用不到時不要問，每次都要執行 docker 或 podman。 */
  on?: boolean
  /** 看現在有哪些，決定多久看一次，沒有回傳就照平常的。 */
  every?: (found: Containers) => number | undefined
}

/** 正在建置時問快一點，才看得到進度。 */
export const whileBuilding = ({ stacks }: Containers) => (stacks.some((s) => s.doing) ? 1000 : undefined)

/** 全部的 container，畫面開著時定時更新。 */
export function useCrates({ on = true, every }: Watching = {}) {
  const [found, setFound] = useState<Containers>()
  const [wrong, setWrong] = useState('')
  const look = useCallback(async (wake?: string) => {
    try {
      const got = await (wake ? api.host.wake(wake) : api.host.containers())
      setFound(got)
      setWrong('')
      return got
    } catch (e) {
      setWrong(messageOf(e))
      return undefined
    }
  }, [])
  const wait = useRef(every)
  useEffect(() => {
    wait.current = every
  })
  useEffect(() => {
    if (!on) return
    return poll(async () => {
      const got = await look()
      return (got && wait.current?.(got)) ?? EVERY
    })
  }, [look, on])
  return { found, wrong, look }
}

/** 網域的目標是哪幾個 container 開的 port。 */
export const cratesOn = (site: Site, crates: Crate[]): Crate[] => {
  const ports = localPorts(site)
  return crates.filter((c) => !c.own && c.ports.some((p) => ports.includes(p)))
}

/** 網域打不開時，接到的 container 是不是停著。 */
export function useStopped({ site, wrong }: Item): { crate?: Crate; look: () => unknown } {
  const { state } = useApp()
  const on = wrong === true && site !== undefined && state!.host.online && localPorts(site).length > 0
  const { found, look } = useCrates({ on })
  return { crate: on ? cratesOn(site, found?.containers ?? []).find((c) => c.state === 'stopped') : undefined, look: () => void look() }
}

function Watched({ site }: { site: Site }) {
  const { found, look } = useCrates()
  const rows = cratesOn(site, found?.containers ?? []).map((c) => ({ need: c, state: c.state, detail: dotted(c.image, whereIs(c.engine)) }))
  if (rows.length === 0) return null
  return (
    <section>
      <h2>{t('container｜標題，好幾個')}</h2>
      <CrateRows rows={rows} onDone={() => void look()} />
    </section>
  )
}

/** 網域頁：目標是 container 的話，在這裡就能啟動和停止。 */
export function SiteCrates({ site }: { site: Site }) {
  const { state } = useApp()
  if (!state?.host.online || localPorts(site).length === 0) return null
  return <Watched site={site} />
}

/** 關著的 WSL，打開才看得到裡面有哪些。 */
export function Asleep({ distros, onWake }: { distros: string[]; onWake: (distro: string) => unknown }) {
  const { isBusy, run } = useApp()
  return distros.map((distro) => {
    const name = `WSL ${distro}`
    const key = `wake:${distro}`
    return (
      <div className="row row-tight" key={key}>
        <span className="grow">
          {name} <small>{t('未執行')}</small>
        </span>
        <Button className="btn-small" aria-label={t('啟動{name}', name)} busy={isBusy(key)} onClick={() => run(key, async () => onWake(distro))}>
          {!isBusy(key) && <Play />}
          {t('啟動')}
        </Button>
      </div>
    )
  })
}
