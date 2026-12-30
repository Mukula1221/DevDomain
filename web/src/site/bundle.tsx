import { CopyPlus, Download, Folder, Globe, Hammer, Layers, ListX, ScrollText, Settings, Square, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { useCopy } from '../hooks'
import { api } from '../lib/api'
import { type Bundle, bundleState, domainFor, domainsOf, groupsWith, needOf } from '../lib/bundles'
import { crateStatus, shortOf } from '../lib/crates'
import { list, rich, t } from '../lib/lang'
import { doingText } from '../lib/stacks'
import type { Crate, Need, ProjectGroup, Site, StackState } from '../lib/types'
import { Link, navigate } from '../router'
import { useApp } from '../state'
import { Button } from '../ui/controls'
import type { MenuItem } from '../ui/overlay'
import { useAdd } from './add-to-group'
import { CrateActions } from './crates'
import { useNote } from './crate-note'
import { PullList } from './downloads'
import { RemoveCrates } from './remove-crates'
import { DropStack, PullStack, StackLog, StackNote } from './stack-note'
import { Notice } from './status'

/** 刪除停掉的。還在執行的要先停止，所以不能選。 */
function useRemove(need: Need | undefined, title: string, crates: Crate[], onDone: () => void) {
  const [open, setOpen] = useState(false)
  const items: MenuItem[] = [{ label: t('刪除'), icon: <Trash2 />, danger: true, disabled: crates.some((c) => c.state !== 'stopped'), run: () => setOpen(true) }]
  return { items, dialog: open && need && <RemoveCrates need={need} title={title} onClose={() => setOpen(false)} onDone={onDone} /> }
}

const SHOWN = 2

/** 在哪些群組裡，點了到那個群組。放不下全部，其他的滑過去看。 */
export function InGroups({ groups }: { groups: ProjectGroup[] }) {
  const more = groups.slice(SHOWN).map(({ name }) => name)
  return (
    groups.length > 0 && (
      <ul className="addresses users">
        {groups.slice(0, SHOWN).map(({ id, name }) => (
          <li key={id}>
            <Link to={`/group/${id}`} title={t('在群組{name}裡，點選可開啟群組', name)}>
              <Layers />
              {t('群組{name}', name)}
            </Link>
          </li>
        ))}
        {more.length > 0 && (
          <li>
            <span className="chip" title={list(more)} aria-label={list(more)}>
              +{more.length}
            </span>
          </li>
        )}
      </ul>
    )
  )
}

/** 網域、port。有網域時，同一個 port 不用再寫一次。 */
export function Addresses({ crate }: { crate: Crate }) {
  const { own, boxes } = useApp()
  const domains = domainsOf(crate, { own, boxes })
  const ports = crate.ports.filter((p) => p !== crate.web || domains.length === 0)
  if (domains.length + ports.length === 0) return null
  return (
    <ul className="addresses">
      {domains.map((d) => (
        <li key={d.key}>
          <a href={d.url} target="_blank" rel="noreferrer">
            <Globe />
            {d.domain}
          </a>
          {d.tone === 'paused' && <small>{t('已暫停')}</small>}
        </li>
      ))}
      {ports.map((p) => (
        <li key={p}>
          {p === crate.web ? (
            <a href={`http://localhost:${p}`} target="_blank" rel="noreferrer">
              <Globe />
              localhost:{p}
            </a>
          ) : (
            <span className="port">localhost:{p}</span>
          )}
        </li>
      ))}
    </ul>
  )
}

/** 像網站、還沒有網域的，可以直接建立一個，再到設定頁改。 */
function useAddDomain(crate: Crate): MenuItem[] {
  const { state, own, boxes, run, isBusy, refresh } = useApp()
  if (!crate.web || crate.state === 'stopped' || domainsOf(crate, { own, boxes }).length > 0) return []
  const key = `domain:${crate.engine}:${crate.name}`
  const add = async () => {
    let saved: Site | undefined
    const domain = domainFor(crate)
    const site: Site = { ...structuredClone(state!.defaults.site), type: 'proxy', domains: [domain], targets: [`localhost:${crate.web}`], scheme: 'http' }
    if (!(await run(key, async () => (saved = await api.createSite({ site })), { done: t('已新增{domain}', domain) }))) return
    await refresh()
    navigate(`/site/${saved!.id}`)
  }
  return [{ label: t('建立網域'), icon: <Globe />, disabled: isBusy(key), run: () => void add() }]
}

/** 一個 container 能做的事，入口和詳細畫面都一樣。icons 是按鈕只有圖示。 */
export function useCrate(crate: Crate, onDone: () => void, icons = false) {
  const { state, own, boxes } = useApp()
  const copy = useCopy()
  const need = needOf(crate)
  const title = shortOf(crate)
  const { tone, text } = crateStatus(crate.state)
  const add = useAdd(crate, title)
  const note = useNote(crate, title)
  const domain = useAddDomain(crate)
  const remove = useRemove(need, title, [crate], onDone)
  const copies: MenuItem[] = crate.ports.slice(0, 3).map((p) => ({ label: t('複製{what}', `localhost:${p}`), icon: <CopyPlus />, run: () => void copy(`localhost:${p}`) }))
  return {
    title, tone, text, note: note.text,
    spelled: tone === 'moving' || tone === 'bad', // 在跑和沒在跑的看圓點和按鈕就知道
    groups: groupsWith(crate, state?.host.state?.groups ?? []),
    domains: domainsOf(crate, { own, boxes }),
    actions: <CrateActions small icons={icons} readOnly={crate.own} need={need} state={crate.state} onDone={onDone} more={crate.own ? [] : [[...note.items, ...add.items, ...domain, ...copies], remove.items]} />,
    dialogs: (
      <>
        {note.dialog}
        {add.dialog}
        {remove.dialog}
      </>
    ),
  }
}

/** 從檔案建立的才有的操作。 */
function useStack(stack: StackState | undefined, onDone: () => void) {
  const { run, isBusy } = useApp()
  const [asking, setAsking] = useState<'log' | 'drop' | 'pull'>()
  if (!stack) return { change: [], leave: [], act: async () => {}, busy: false, dialog: null }
  const key = `stack:${stack.id}`
  const act = (action: 'apply' | 'build' | 'cancel') => run(key, () => api.host.actStack(stack.id, action)).then(onDone)
  const change: MenuItem[] = [
    { label: t('設定'), icon: <Settings />, run: () => navigate(`/containers/${stack.id}`) },
    ...(stack.builds ? [{ label: t('重新建置'), icon: <Hammer />, run: () => void act('build') }] : []),
    { label: t('下載新版 image'), icon: <Download />, run: () => setAsking('pull') },
    { label: t('檢視建置 log'), icon: <ScrollText />, run: () => setAsking('log') },
  ]
  const leave: MenuItem[] = [{ label: t('從清單移除'), icon: <ListX />, run: () => setAsking('drop') }]
  const close = () => setAsking(undefined)
  const dialog = asking === 'log' ? <StackLog stack={stack} onClose={close} /> : asking === 'drop' ? <DropStack stack={stack} onClose={close} onDone={onDone} /> : asking === 'pull' ? <PullStack stack={stack} onClose={close} onDone={onDone} /> : null
  return { change, leave, act, busy: isBusy(key), dialog }
}

export interface BundleProps {
  bundle: Bundle
  /** docker 或 podman 問不到，沒有列出來不代表還沒建立。 */
  unknown?: boolean
  onDone: () => void
}

/** 一個 compose 專案，或從檔案建立的 container，能做的事和現在怎樣。 */
export function useBundle({ bundle, unknown = false, onDone }: BundleProps) {
  const { state, run } = useApp()
  const { title, file, whole, crates, stack } = bundle
  const now = bundleState(crates)
  const doing = stack?.doing ?? ''
  const add = useAdd(whole, title)
  const note = useNote(whole, title)
  const remove = useRemove(whole, title, crates, onDone)
  const own = useStack(stack, onDone)
  const partial = now.up && now.down
  const none = crates.length === 0
  const showFolder: MenuItem = { label: t('開啟資料夾'), icon: <Folder />, run: () => void run(`folder:${bundle.key}`, () => (stack ? api.host.actStack(stack.id, 'folder') : api.host.containerFolder(whole!))) }
  const working = (
    <>
      <Button tone="quiet" className="btn-small" onClick={own.change.at(-1)?.run}>
        {t('檢視 log')}
      </Button>
      {doing === 'pull' ? (
        <Button className="btn-small" aria-label={t('取消下載{name}的 image', title)} busy={own.busy} onClick={() => void own.act('cancel')}>
          {t('取消')}
        </Button>
      ) : (
        doing !== 'renew' && (
          <Button className="btn-small" aria-label={t('停止{name}', title)} busy={own.busy} onClick={() => void own.act('cancel')}>
            {!own.busy && <Square />}
            {t('停止')}
          </Button>
        )
      )}
      <span className="icon-btn blank" aria-hidden="true" />
    </>
  )
  const line = doing && stack!.line && stack!.pulls.length === 0 ? stack!.line : file.split(',')[0]!
  return {
    none, line,
    /** 只有一部分在執行，旁邊的數字看得出來。 */
    partial: !doing && partial && now.tone === 'on',
    note: note.text,
    tone: doing ? ('moving' as const) : now.tone,
    text: doing ? doingText(doing) : none ? (unknown ? t('無法取得狀態') : t('尚未建立')) : now.text,
    spelled: doing !== '' || none || now.tone === 'moving' || now.tone === 'bad' || (whole !== undefined && partial),
    groups: whole ? groupsWith(whole, state?.host.state?.groups ?? []) : [],
    actions: whole && (doing ? working : (
      <>
        {stack?.changed && (
          <Button tone="fill" className="btn-small" aria-label={t('套用{name}的修改', title)} busy={own.busy} onClick={() => void own.act('apply')}>
            {t('套用')}
          </Button>
        )}
        <CrateActions need={whole} state={none ? 'missing' : now.up ? 'running' : 'stopped'} partial={partial} small onDone={onDone} more={[own.change, [...note.items, ...add.items, showFolder], [...own.leave, ...(none ? [] : remove.items)]]} />
      </>
    )),
    dialogs: (
      <>
        {note.dialog}
        {add.dialog}
        {remove.dialog}
        {own.dialog}
      </>
    ),
    /** 正在下載、失敗、改過還沒套用。 */
    news: (
      <>
        {doing && stack!.pulls.length > 0 && <PullList pulls={stack!.pulls} />}
        {stack?.wrong && !doing && <StackNote stack={stack} onDone={onDone} />}
        {stack?.changed && !doing && <Notice mild title={t('檔案或設定已修改，套用後生效。')} />}
        {stack?.gone && <Notice title={rich('找不到{folder}，可能已刪除或移動。', { folder: <code>{stack.source}</code> })} />}
      </>
    ),
  }
}
