import { useEffect, useState } from 'react'
import type { Unit } from '../lib/amounts'
import { api } from '../lib/api'
import { activeFilters } from '../lib/captures'
import type { Item } from '../lib/items'
import { failures, limitKeys, networks, optionLabels } from '../lib/labels'
import { t } from '../lib/lang'
import { tabPath } from '../lib/places'
import type { FieldErrors } from '../lib/problems'
import { bytes } from '../lib/requests'
import type { Options } from '../lib/types'
import { Link } from '../router'
import { useApp } from '../state'
import { AmountField, Button, Check, CheckField, Field, NumberInput, Select, Text, TextField } from '../ui/controls'
import { TextList } from '../ui/lists'
import { RuleList } from './rule-list'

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
  return <TextField label={optionLabels()[name]} tip={tip} error={errorOf(errors, name)} wide={name === 'mirrorTarget' || name === 'limitHeader'} value={options[name]} placeholder={placeholder} onChange={(v) => onChange({ [name]: v })} />
}

/** 時間和大小，填數字再選單位。 */
function AmountOption({ name, options, errors, onChange, ...rest }: FilterProps & { name: Named<string>; units: readonly Unit[]; usual?: string; none?: string; tip?: string }) {
  return <AmountField {...rest} label={optionLabels()[name]} error={errorOf(errors, name)} value={options[name]} onChange={(v) => onChange({ [name]: v })} />
}

function PathsOption({ name, options, errors, onChange }: FilterProps & { name: 'networkPaths' | 'limitPaths' | 'cachePaths' | 'mirrorPaths' }) {
  return (
    <Field label={optionLabels()[name]} tip={t('例如 /api 或 *.js。')} error={errorOf(errors, name)}>
      {(p) => <TextList {...p} label={t('路徑')} placeholder={t('全部｜路徑')} add={t('新增路徑')} values={options[name]} onChange={(v) => onChange({ [name]: v })} />}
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
      <CheckField checked={o.network} label={optionLabels().network} tip={t('設定延遲、頻寬和失敗率。')} onChange={flip} />
      {shows(o.network, errors, [...networkKeys]) && (
        <>
          <Field label={t('預設組合')}>{(p) => <Select {...p} value={ready.find(same)?.name ?? ''} options={[['', t('自訂')] as const, ...ready.map((n) => [n.name, n.name] as const)]} onChange={pick} />}</Field>
          <AmountOption {...props} name="networkDelay" units={['ms', 's']} none={t('不延遲')} />
          <AmountOption {...props} name="networkJitter" units={['ms', 's']} usual="100ms" none={t('固定')} />
          <AmountOption {...props} name="networkDownload" units={['KB', 'MB']} none={t('不限')} tip={t('每秒上限，整個網域共用。')} />
          <AmountOption {...props} name="networkUpload" units={['KB', 'MB']} none={t('不限')} />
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
      <CheckField checked={o.limit} label={optionLabels().limit} tip={t('超過上限的請求會收到 429。')} onChange={(limit) => onChange({ limit })} />
      {shows(o.limit, errors, [...limitFields]) && (
        <>
          <Field label={optionLabels().limitCount} error={errorOf(errors, 'limitCount')}>
            {(p) => <NumberInput {...p} min={1} value={o.limitCount} onChange={(limitCount) => onChange({ limitCount })} />}
          </Field>
          <AmountOption {...props} name="limitPer" units={['s', 'm', 'h']} />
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
  const clear = () => run('clear-cache', async () => (await api.clearCache(site), setUsed({ entries: 0, bytes: 0 })), { done: t('已清除快取') })
  return (
    <Field label={t('目前用量')}>
      <div className="row">
        <span>{used.entries === 0 ? t('無') : t('{n}筆，{size}', used.entries, bytes(used.bytes))}</span>
        {used.entries > 0 && (
          <Button className="btn-small" busy={isBusy('clear-cache')} onClick={clear}>
            {t('清除')}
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
      <CheckField checked={o.cache} label={optionLabels().cache} tip={t('存下 GET 請求的回應並重複使用。按 Ctrl+F5 可重新取得。')} onChange={(cache) => onChange({ cache })} />
      {shows(o.cache, errors, [...cacheFields]) && (
        <>
          <AmountOption {...props} name="cacheFor" units={['s', 'm', 'h', 'd']} />
          <CheckField checked={o.cacheObey} label={optionLabels().cacheObey} tip={t('不快取伺服器禁止快取的內容。')} onChange={(cacheObey) => onChange({ cacheObey })} />
          <CheckField checked={o.cacheLogin} label={optionLabels().cacheLogin} tip={t('依使用者分別快取。未啟用時，不快取包含 cookie 的請求。')} onChange={(cacheLogin) => onChange({ cacheLogin })} />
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
      <CheckField checked={o.mirror} label={optionLabels().mirror} tip={t('將請求同時送往另一個伺服器，不影響原本的回應。')} onChange={(mirror) => onChange({ mirror })} />
      {shows(o.mirror, errors, [...mirrorFields]) && (
        <>
          <TextOption {...props} name="mirrorTarget" placeholder="6000" tip={t('本機 port，或其他主機的位址。')} />
          <AmountOption {...props} name="mirrorTimeout" units={['s', 'm']} />
          <PathsOption {...props} name="mirrorPaths" />
        </>
      )}
    </>
  )
}

/** 把回應裡的某段文字換成別的。照順序換，後面的看得到前面換好的。 */
export const ReplaceFields = ({ options: { replace }, errors, onChange }: FilterProps) => (
  <RuleList
    title={optionLabels().replace}
    tip={t('取代回應中的文字，由上而下依序套用。')}
    values={replace}
    columns={[
      [t('尋找'), (r) => <code>{r.from}</code>],
      [t('取代為'), (r) => <code>{r.to}</code>],
      [t('比對方式'), (r) => (r.regex ? t('正規表示式') : t('文字'))],
    ]}
    nameOf={(r) => r.from}
    fresh={() => ({ off: false, from: '', to: '', regex: false })}
    isReady={(r) => r.from !== ''}
    titles={[t('新增取代文字'), t('編輯取代文字')]}
    field="replace"
    errors={errors}
    edit={(r, change, error) => (
      <div className="stacked">
        <Field label={t('尋找')} error={error('from')}>
          {(p) => <Text {...p} className="mono" value={r.from} autoCapitalize="none" onChange={(from) => change({ from })} />}
        </Field>
        <Field label={t('取代為')}>{(p) => <Text {...p} className="mono" value={r.to} autoCapitalize="none" onChange={(to) => change({ to })} />}</Field>
        <Check checked={r.regex} label={t('使用正規表示式')} onChange={(regex) => change({ regex })} />
      </div>
    )}
    onChange={(list) => onChange({ replace: list })}
  />
)