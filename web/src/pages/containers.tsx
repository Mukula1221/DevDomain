import { LayoutGrid } from 'lucide-react'
import { useState } from 'react'
import { useFoundRow } from '../hooks'
import { afterFold, type Bundle, bundlesOf, bundlesWith, type CrateFilter, locate } from '../lib/bundles'
import { engineName } from '../lib/crates'
import { t } from '../lib/lang'
import type { Containers } from '../lib/types'
import type { Usages } from '../lib/usage'
import { useRemembered } from '../preferences'
import { Link, useSearch } from '../router'
import { CrateCard, crateFilters } from '../site/crate-cards'
import { BundlePane, CratePane, CrateTree } from '../site/crate-pane'
import { Asleep, useCrates, whileBuilding } from '../site/crates'
import { EditStack } from '../site/stack-form'
import { Notice } from '../site/status'
import { useUsages } from '../site/usages'
import { useApp } from '../state'
import { SearchBox, Segmented } from '../ui/controls'
import { Empty, Head, Loading } from '../ui/page'

interface ViewProps {
  found: Containers
  usages?: Usages
  look: (distro?: string) => unknown
}

/** 哪幾塊收起來，入口和詳細畫面左邊的清單一起記。 */
function useFolds(all: Bundle[]) {
  const [remembered, remember] = useRemembered('crates-folded', '')
  const folded = remembered.split(',')
  return { folded, fold: ({ id }: Bundle, on: boolean) => remember(afterFold(all, folded, id, on).join()) }
}

const Lost = ({ lost }: Pick<Containers, 'lost'>) =>
  lost.map(({ engine, silent, why }) => (
    <Notice key={engine} title={silent ? t('{engine}沒有回應，以下是上次取得的狀態。', engineName(engine)) : t('無法連線到{engine}：{why}', engineName(engine), why)} />
  ))

const nothing: Usages = { now: {}, past: {} }

/** 入口：一個 compose 專案一張卡片，再來是不屬於 compose 的。關著的 WSL 在最後，打開才看得到裡面有哪些。 */
export function CratesView({ found: { containers, engines, asleep, stacks, lost }, usages = nothing, look }: ViewProps) {
  const [query, setQuery] = useState('')
  const [only, setOnly] = useState<CrateFilter>('all')
  const all = bundlesOf(containers, stacks)
  const shown = bundlesWith(all, query, only)
  const { folded, fold } = useFolds(all)
  if (all.length + asleep.length + lost.length === 0) return <Empty>{engines.length === 0 ? t('docker 和 podman 都未執行') : t('尚無 container')}</Empty>
  return (
    <>
      <Lost lost={lost} />
      {all.length > 0 && (
        <div className="toolbar">
          <SearchBox label={t('搜尋 container')} value={query} onChange={setQuery} />
          <Segmented label={t('狀態')} value={only} options={crateFilters()} onChange={setOnly} />
        </div>
      )}
      {shown.length > 0 ? (
        <ul className="crate-cards">
          {shown.map((b) => (
            <CrateCard key={b.key} bundle={b} usages={usages} unknown={!engines.includes(b.whole?.engine ?? '')} headless={all.length === 1 && !b.find} folded={query.trim() === '' && folded.includes(b.id)} onFold={(on) => fold(b, on)} onDone={() => void look()} />
          ))}
        </ul>
      ) : (
        all.length > 0 && <Empty>{t('沒有符合條件的 container。')}</Empty>
      )}
      <Asleep distros={asleep} onWake={look} />
    </>
  )
}

/** 詳細：左邊是清單，右邊是選到的那一個。 */
export function CrateDetail({ find, found: { containers, engines, stacks, lost }, usages = nothing, look }: ViewProps & { find: string }) {
  const [query, setQuery] = useState('')
  const all = bundlesOf(containers, stacks)
  const { folded, fold } = useFolds(all)
  const at = locate(all, find)
  const shown = bundlesWith(all, query, 'all')
  const done = () => void look()
  return (
    <>
      <Lost lost={lost} />
      <div className="crate-split">
        <nav aria-label={t('Containers｜頁面的名稱')}>
          <SearchBox label={t('搜尋 container')} value={query} onChange={setQuery} />
          {query.trim() !== '' && shown.length === 0 && <p className="fine">{t('沒有符合條件的 container。')}</p>}
          <CrateTree bundles={shown} chosen={at?.crate ? find : (at?.bundle.find ?? '')} folded={query.trim() === '' ? folded : []} onFold={fold} />
        </nav>
        {!at ? <Empty>{t('找不到這個 container，可能已刪除。')}</Empty> : at.crate ? <CratePane key={find} crate={at.crate} bundle={at.bundle} usages={usages} onDone={done} /> : <BundlePane key={find} bundle={at.bundle} unknown={!engines.includes(at.bundle.whole?.engine ?? '')} usages={usages} onDone={done} />}
      </div>
    </>
  )
}

/** 從檔案建立的，修改設定。 */
function StackPage({ id }: { id: string }) {
  return (
    <>
      <title>{`${t('Containers｜頁面的名稱')} - DevDomain`}</title>
      <Head title={t('修改 container')} />
      <div className="body">
        <EditStack key={id} id={id} />
      </div>
    </>
  )
}

export const ContainersPage = ({ id }: { id: string }) => (id ? <StackPage id={id} /> : <AllContainers />)

function AllContainers() {
  const { host } = useApp().state!
  const { found, wrong, look } = useCrates({ on: host.online, every: whileBuilding })
  const find = new URLSearchParams(useSearch()).get('find')
  const usages = useUsages(host.online)
  useFoundRow(found !== undefined && !find)
  return (
    <>
      <title>{`${t('Containers｜頁面的名稱')} - DevDomain`}</title>
      <Head title={t('Containers｜頁面的名稱')}>
        {find && (
          <Link className="btn btn-plain" to="/containers">
            <LayoutGrid />
            {t('全部 container')}
          </Link>
        )}
        {host.online && (
          <Link className="btn btn-plain" to="/new?kind=container">
            {t('新增')}
          </Link>
        )}
      </Head>
      <div className="body">
        {!host.online ? <Empty>{t('背景程式恢復執行後會重新顯示，設定不受影響。')}</Empty> : (
          <>
            {wrong && <p className="form-error">{wrong}</p>}
            {found ? find ? <CrateDetail find={find} found={found} usages={usages} look={look} /> : <CratesView found={found} usages={usages} look={look} /> : !wrong && <Loading />}
          </>
        )}
      </div>
    </>
  )
}
