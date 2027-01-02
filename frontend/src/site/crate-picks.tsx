import { ChevronRight } from 'lucide-react'
import { useState } from 'react'
import { type Bundle, bundlesOf, sameNeed } from '../lib/bundles'
import { dotted, imageOf, nameOf, shortOf, whereIs } from '../lib/crates'
import { t } from '../lib/lang'
import { withInside, withNeed } from '../lib/project-groups'
import type { Containers, Need } from '../lib/types'
import { useApp } from '../state'
import { Check, SearchBox } from '../ui/controls'
import { Asleep } from './crates'

interface PicksProps {
  found?: Containers
  wrong: string
  chosen: Need[]
  onChange: (chosen: Need[]) => void
  onWake: (distro: string) => unknown
}

/** 一個 compose 專案，按箭頭列出裡面的。勾選上面的是整個都要。 */
function Whole({ bundle: { title, file, whole, crates }, unknown, chosen, onChange }: { bundle: Bundle; unknown: boolean } & Pick<PicksProps, 'chosen' | 'onChange'>) {
  const has = (need: Need) => chosen.some((n) => sameNeed(n, need))
  const all = has(whole!)
  const some = crates.some(has)
  const [open, setOpen] = useState(some)
  return (
    <div className="nested">
      {crates.length > 0 ? (
        <button type="button" className="fold" aria-expanded={open} aria-label={t('{name}的 container', title)} onClick={() => setOpen(!open)}>
          <ChevronRight />
        </button>
      ) : (
        <span />
      )}
      <Check checked={all} mixed={some} label={title} hint={file} tip={crates.length > 0 ? t('{n}個 container', crates.length) : unknown ? t('無法取得狀態') : t('尚未建立')} onChange={(on) => onChange(withNeed(chosen, whole!, on))} />
      {open && crates.length > 0 && (
        <div className="checks files">
          {crates.map((c) => (
            <Check key={c.name} checked={all || has(c)} label={shortOf(c)} hint={c.name} tip={imageOf(c.image)} onChange={(on) => onChange(withInside(chosen, whole!, crates, c, on))} />
          ))}
        </div>
      )}
    </div>
  )
}

/** 勾選群組要用到的 container。DevDomain 自己不能選，停止群組時會把自己關掉。 */
export function CratePicks({ found, wrong, chosen, onChange, onWake }: PicksProps) {
  const from = useApp().state?.host.state?.settings.searchFrom ?? 0
  const [query, setQuery] = useState('')
  const all = bundlesOf(found?.containers ?? [], found?.stacks).filter((b) => !b.crates.some((c) => c.own && c.project))
  const wholes = all.filter((b) => b.whole)
  const loose = all.filter((b) => !b.whole).flatMap((b) => b.crates.filter((c) => !c.own))
  // docker 沒有開，或已經刪掉的，照樣列出來才能取消
  const known = [...wholes.flatMap((b) => [b.whole!, ...b.crates]), ...loose]
  const lost = chosen.filter((n) => !known.some((k) => sameNeed(k, n)))
  const words = query.trim().toLowerCase()
  const fits = (...names: string[]) => names.join(' ').toLowerCase().includes(words)
  const bundles = wholes.filter((b) => fits(b.title, ...b.crates.map((c) => c.name)))
  const singles = loose.filter((c) => fits(c.name, c.image))
  const none = wholes.length + loose.length + lost.length === 0
  const pick = (need: Need, hint: string, tip?: string) => (
    <div className="nested" key={need.engine + need.name + need.file}>
      <span />
      <Check checked={chosen.some((n) => sameNeed(n, need))} label={dotted(nameOf(need), whereIs(need.engine))} hint={hint} tip={tip} onChange={(on) => onChange(withNeed(chosen, need, on))} />
    </div>
  )
  return (
    <>
      {wholes.length + loose.length > from && <SearchBox label={t('搜尋 container')} value={query} onChange={setQuery} />}
      <div className="checks files">
        {bundles.map((b) => (
          <Whole key={b.key} bundle={b} unknown={!found?.engines.includes(b.whole!.engine)} chosen={chosen} onChange={onChange} />
        ))}
        {singles.map((c) => pick(c, c.image))}
        {lost.map((n) => pick(n, n.file, found && (found.engines.includes(n.engine) ? t('尚未建立') : t('無法取得狀態'))))}
      </div>
      {words !== '' && bundles.length + singles.length === 0 && <p className="fine">{t('沒有符合「{what}」的結果。', query.trim())}</p>}
      {wrong ? <p className="error">{wrong}</p> : found && none && found.asleep.length === 0 && <p className="fine">{found.engines.length === 0 ? t('docker 和 podman 都未執行') : t('尚無 container')}</p>}
      <Asleep distros={found?.asleep ?? []} onWake={onWake} />
    </>
  )
}
