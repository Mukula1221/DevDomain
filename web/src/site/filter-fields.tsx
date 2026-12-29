import { Plus, Trash2 } from 'lucide-react'
import { useEffect, useState } from 'react'
import { api } from '../lib/api'
import { activeFilters } from '../lib/captures'
import type { Item } from '../lib/items'
import { failures, limitKeys, networks, optionLabels } from '../lib/labels'
import { t } from '../lib/lang'
import { tabPath } from '../lib/places'
import type { FieldErrors } from '../lib/problems'
import { bytes } from '../lib/requests'
import type { Options, Replace } from '../lib/types'
import { Link } from '../router'
import { useApp } from '../state'
import { Button, Check, CheckField, Field, IconButton, NumberInput, Select, Text } from '../ui/controls'
import { TextList } from '../ui/lists'

/** 標題下面那幾個標籤：假回應、模擬網路這些會改變結果的，開著就寫出來，按了去設定。 */
export function ActiveFilters({ items }: { items: Item[] }) {
  const marks = new Map<string, Item>()
  for (const item of items) for (const text of item.site ? activeFilters(item.site.options) : []) if (!marks.has(text)) marks.set(text, item)
  if (marks.size === 0) return null
  return (
    <p className="marks">
      {[...marks].map(([text, item]) => (
        <Link key={text} className="chip" to={tabPath(item, 'try')}>
          {text}
        </Link>
      ))}
    </p>
  )
}

interface FilterProps {
  options: Options
  errors: FieldErrors
  onChange: (part: Partial<Options>) => void
}

type Named<T> = { [K in keyof Options]: Options[K] extends T ? K : never }[keyof Options]

const errorOf = (errors: FieldErrors, name: keyof Options) => errors[`options.${name}`]
/** 沒有打開時收起來。裡面有錯的話還是要看得到，不然存不進去又找不到是哪裡。 */
const shows = (on: boolean, errors: FieldErrors, names: (keyof Options)[]) => on || names.some((name) => errorOf(errors, name))

function TextOption({ name, placeholder, tip, options, errors, onChange }: FilterProps & { name: Named<string>; placeholder?: string; tip?: string }) {
  return (
    <Field label={optionLabels()[name]} tip={tip} error={errorOf(errors, name)}>
      {(p) => <Text {...p} className={name === 'mirrorTarget' || name === 'limitHeader' ? undefined : 'input-short'} value={options[name]} placeholder={placeholder} autoCapitalize="none" onChange={(v) => onChange({ [name]: v })} />}
    </Field>
  )
}

function PathsOption({ name, options, errors, onChange }: FilterProps & { name: 'networkPaths' | 'limitPaths' | 'cachePaths' | 'mirrorPaths' }) {
  return (
    <Field label={optionLabels()[name]} tip={t('例如 /api 或 *.js。')} error={errorOf(errors, name)}>
      {(p) => <TextList {...p} label={t('路徑')} placeholder={t('全部｜路徑')} add={t('再加一個路徑')} values={options[name]} onChange={(v) => onChange({ [name]: v })} />}
    </Field>
  )
}

const networkKeys = ['network', 'networkDelay', 'networkJitter', 'networkDownload', 'networkUpload', 'networkFail', 'networkFailStatus', 'networkPaths'] as const satisfies (keyof Options)[]

/** 模擬很慢或不穩的網路。關掉時填過的數字會留著。 */
export function NetworkFields(props: FilterProps) {
  const { options: o, errors, onChange } = props
  const ready = networks()
  const same = (n: (typeof ready)[number]) => n.networkDelay === o.networkDelay && n.networkDownload === o.networkDownload && n.networkUpload === o.networkUpload
  const pick = (name: string) => {
    const { name: _, ...numbers } = ready.find((n) => n.name === name) ?? { name, networkDelay: '', networkDownload: '', networkUpload: '' }
    onChange(numbers)
  }
  const flip = (network: boolean) => {
    const empty = !o.networkDelay && !o.networkDownload && !o.networkUpload && o.networkFail === 0
    const { name: _, ...numbers } = ready[1]! // 什麼都沒填的話，打開也不會有感覺
    onChange({ network, ...(network && empty && numbers) })
  }
  const reasons = failures().some(([v]) => v === `${o.networkFailStatus}`) ? failures() : [...failures(), [`${o.networkFailStatus}`, t('回應{status}', o.networkFailStatus)] as const]
  return (
    <>
      <CheckField checked={o.network} label={optionLabels().network} tip={t('延遲、速度、失敗的比例。')} onChange={flip} />
      {shows(o.network, errors, [...networkKeys]) && (
        <>
          <Field label={t('現成的')}>{(p) => <Select {...p} value={ready.find(same)?.name ?? ''} options={[['', t('自己填')] as const, ...ready.map((n) => [n.name, n.name] as const)]} onChange={pick} />}</Field>
          <TextOption {...props} name="networkDelay" placeholder={t('不延遲')} />
          <TextOption {...props} name="networkJitter" placeholder={t('每次都一樣')} />
          <TextOption {...props} name="networkDownload" placeholder={t('不限')} tip={t('每秒多少，例如 200KB。整個網域一起算。')} />
          <TextOption {...props} name="networkUpload" placeholder={t('不限')} />
          <Field label={optionLabels().networkFail} error={errorOf(errors, 'networkFail')}>
            {(p) => (
              <div className="with-suffix">
                <NumberInput {...p} min={0} max={100} value={o.networkFail} onChange={(networkFail) => onChange({ networkFail })} />
                <span>%</span>
              </div>
            )}
          </Field>
          <Field label={optionLabels().networkFailStatus} error={errorOf(errors, 'networkFailStatus')}>
            {(p) => <Select {...p} value={`${o.networkFailStatus}`} options={reasons} onChange={(v) => onChange({ networkFailStatus: Number(v) })} />}
          </Field>
          <PathsOption {...props} name="networkPaths" />
        </>
      )}
    </>
  )
}

const limitFields = ['limit', 'limitCount', 'limitPer', 'limitBy', 'limitHeader', 'limitPaths'] as const satisfies (keyof Options)[]

/** 同一個來源在一段時間內最多可以送幾次。 */
export function LimitFields(props: FilterProps) {
  const { options: o, errors, onChange } = props
  return (
    <>
      <CheckField checked={o.limit} label={optionLabels().limit} tip={t('超過的回 429，不會送到伺服器。')} onChange={(limit) => onChange({ limit })} />
      {shows(o.limit, errors, [...limitFields]) && (
        <>
          <Field label={optionLabels().limitCount} error={errorOf(errors, 'limitCount')}>
            {(p) => <NumberInput {...p} min={1} value={o.limitCount} onChange={(limitCount) => onChange({ limitCount })} />}
          </Field>
          <TextOption {...props} name="limitPer" placeholder="1m" />
          <Field label={optionLabels().limitBy} error={errorOf(errors, 'limitBy')}>
            {(p) => <Select {...p} value={o.limitBy} options={limitKeys()} onChange={(limitBy) => onChange({ limitBy })} />}
          </Field>
          {(o.limitBy === 'header' || errorOf(errors, 'limitHeader')) && <TextOption {...props} name="limitHeader" placeholder="X-User" />}
          <PathsOption {...props} name="limitPaths" />
        </>
      )}
    </>
  )
}

/** 存了多少，和清空的按鈕。 */
function CacheUsage({ site }: { site: string }) {
  const { run, isBusy } = useApp()
  const [used, setUsed] = useState<{ entries: number; bytes: number }>()
  useEffect(() => {
    let stopped = false
    api.cacheUsage(site).then(
      (now) => stopped || setUsed(now),
      () => {}, // 只是說明，問不到就不寫
    )
    return () => {
      stopped = true
    }
  }, [site])
  if (!used) return null
  const clear = () => run('clear-cache', async () => (await api.clearCache(site), setUsed({ entries: 0, bytes: 0 })), { done: t('已清空快取') })
  return (
    <Field label={t('現在存的')}>
      <div className="row">
        <span>{used.entries === 0 ? t('還沒有') : t('{n}個，{size}', used.entries, bytes(used.bytes))}</span>
        {used.entries > 0 && (
          <Button className="btn-small" busy={isBusy('clear-cache')} onClick={clear}>
            {t('清空')}
          </Button>
        )}
      </div>
    </Field>
  )
}

const cacheFields = ['cache', 'cacheFor', 'cacheObey', 'cacheLogin', 'cachePaths'] as const satisfies (keyof Options)[]

/** site 是存過的網域的編號，還沒存過是空白。 */
export function CacheFields({ site, ...props }: FilterProps & { site: string }) {
  const { options: o, errors, onChange } = props
  return (
    <>
      <CheckField checked={o.cache} label={optionLabels().cache} tip={t('存下 GET 的回應，下次直接回。按 Ctrl+F5 會重新問。')} onChange={(cache) => onChange({ cache })} />
      {shows(o.cache, errors, [...cacheFields]) && (
        <>
          <TextOption {...props} name="cacheFor" placeholder="5m" />
          <CheckField checked={o.cacheObey} label={optionLabels().cacheObey} tip={t('伺服器說不能存的就不存。')} onChange={(cacheObey) => onChange({ cacheObey })} />
          <CheckField checked={o.cacheLogin} label={optionLabels().cacheLogin} tip={t('每個人分開存。沒有勾的話，帶 cookie 的都不存。')} onChange={(cacheLogin) => onChange({ cacheLogin })} />
          <PathsOption {...props} name="cachePaths" />
          {site && <CacheUsage site={site} />}
        </>
      )}
    </>
  )
}

const mirrorFields = ['mirror', 'mirrorTarget', 'mirrorTimeout', 'mirrorPaths'] as const satisfies (keyof Options)[]

/** 每個請求多送一份到別的伺服器，例如新舊兩版一起跑。 */
export function MirrorFields(props: FilterProps) {
  const { options: o, errors, onChange } = props
  return (
    <>
      <CheckField checked={o.mirror} label={optionLabels().mirror} tip={t('每個請求多送一份，使用者看到的還是原本的回應。結果在「連線」看。')} onChange={(mirror) => onChange({ mirror })} />
      {shows(o.mirror, errors, [...mirrorFields]) && (
        <>
          <TextOption {...props} name="mirrorTarget" placeholder="6000" tip={t('伺服器的 port，或別台電腦的位址。')} />
          <TextOption {...props} name="mirrorTimeout" placeholder="30s" />
          <PathsOption {...props} name="mirrorPaths" />
        </>
      )}
    </>
  )
}

/** 把回應裡的某段文字換成別的。照順序換，後面的看得到前面換好的。 */
export function ReplaceFields({ options: { replace }, errors, onChange }: FilterProps) {
  const change = (list: Replace[]) => onChange({ replace: list })
  const set = (i: number, part: Partial<Replace>) => change(replace.map((old, j) => (j === i ? { ...old, ...part } : old)))
  return (
    <Field label={optionLabels().replace} tip={t('只換文字類的回應，照順序換。')}>
      <div className="stack">
        {replace.map((r, i) => {
          const error = errors[`options.replace[${i}].from`]
          return (
            <div key={i} className="replace-row">
              <div className="row row-tight header-row">
                <input type="checkbox" checked={!r.off} aria-label={t('使用第{number}條', i + 1)} onChange={(e) => set(i, { off: !e.target.checked })} />
                <Text aria-label={t('原本的文字')} placeholder={t('原本的文字')} value={r.from} aria-invalid={error ? true : undefined} onChange={(from) => set(i, { from })} />
                <Text aria-label={t('換成')} placeholder={t('換成')} value={r.to} onChange={(to) => set(i, { to })} />
                <IconButton label={t('移除第{number}條', i + 1)} onClick={() => change(replace.filter((_, j) => j !== i))}>
                  <Trash2 />
                </IconButton>
              </div>
              <Check checked={r.regex} label={t('正規表示式')} onChange={(regex) => set(i, { regex })} />
              {error && <p className="error">{error}</p>}
            </div>
          )
        })}
        <Button tone="quiet" className="add" onClick={() => change([...replace, { off: false, from: '', to: '', regex: false }])}>
          <Plus />
          {t('加一條')}
        </Button>
      </div>
    </Field>
  )
}
