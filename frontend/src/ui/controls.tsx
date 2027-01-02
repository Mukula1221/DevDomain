import { Search } from 'lucide-react'
import { type ButtonHTMLAttributes, type InputHTMLAttributes, type ReactNode, type SelectHTMLAttributes, useId, useState } from 'react'
import { amountOf, inUnit, type Unit, unitName } from '../lib/amounts'
import { t } from '../lib/lang'

interface ButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  tone?: 'fill' | 'plain' | 'danger' | 'quiet'
  busy?: boolean
  /** 對話框打開時先把焦點放在這裡。 */
  'data-first'?: string
}

export function Button({ tone = 'plain', busy = false, className = '', disabled, children, type = 'button', ...rest }: ButtonProps) {
  return (
    <button type={type} className={`btn btn-${tone} ${className}`} disabled={disabled || busy} aria-busy={busy || undefined} {...rest}>
      {busy && <span className="spin" aria-hidden="true" />}
      {children}
    </button>
  )
}

/** 樣子跟按鈕一樣的連結，會開新分頁。 */
export function OpenButton({ url, tone = 'plain', label, className = '', children }: { url: string; tone?: ButtonProps['tone']; label?: string; className?: string; children: ReactNode }) {
  return (
    <a className={`btn btn-${tone} ${className}`} href={url} target="_blank" rel="noreferrer" aria-label={label}>
      {children}
    </a>
  )
}

export function IconButton({ label, children, className = '', ...rest }: ButtonHTMLAttributes<HTMLButtonElement> & { label: string }) {
  return (
    <button type="button" className={`icon-btn ${className}`} aria-label={label} title={label} {...rest}>
      {children}
    </button>
  )
}

/** lucide 的暫停是兩個空心的細框，螢幕縮放 125% 時粗細不一、中間發灰，所以自己畫。 */
export const PauseIcon = () => <span className="pause" aria-hidden="true" />

interface FieldProps {
  label: string
  /** 名稱下面的說明。 */
  tip?: ReactNode
  error?: string
  /** 設定的參數名稱，別的畫面可以用 ?setting= 帶使用者過來。 */
  name?: string
  /** 只有一格時用函式，按名稱就會跳到那一格。好幾格，或只是給人看的，直接放內容。 */
  children: ReactNode | ((props: { id: string; 'aria-invalid'?: true; 'aria-describedby'?: string }) => ReactNode)
}

/** 一列設定：左邊是名稱，右邊是要填的。 */
export function Field({ label, tip, error, name, children }: FieldProps) {
  const id = useId()
  const [nameId, tipId, errorId] = [`${id}-name`, `${id}-tip`, `${id}-error`]
  const about = [tip && tipId, error && errorId].filter(Boolean).join(' ') || undefined
  const one = typeof children === 'function'
  return (
    <div className="field" data-setting={name} data-invalid={error ? '' : undefined} {...(!one && { role: 'group', 'aria-labelledby': nameId, 'aria-describedby': about })}>
      <div className="field-name">
        {one ? <label htmlFor={id}>{label}</label> : <span id={nameId}>{label}</span>}
        {tip && <small id={tipId}>{tip}</small>}
      </div>
      <div className="field-value">
        {one ? children({ id, 'aria-describedby': about, ...(error && { 'aria-invalid': true as const }) }) : children}
        {error && (
          <p className="error" id={errorId}>
            {error}
          </p>
        )}
      </div>
    </div>
  )
}

type TextProps = Omit<InputHTMLAttributes<HTMLInputElement>, 'value' | 'onChange'> & { value: string; onChange: (v: string) => void }

export function Text({ value, onChange, className = '', ...rest }: TextProps) {
  return <input className={`input ${className}`} dir={value ? 'auto' : undefined} value={value} onChange={(e) => onChange(e.target.value)} autoComplete="off" spellCheck={false} {...rest} />
}

/** 一列設定，只有一格文字。時間和大小都很短，格子不用拉滿，wide 才拉滿。 */
export function TextField({ label, tip, error, wide, ...rest }: Omit<TextProps, 'id'> & Pick<FieldProps, 'label' | 'tip' | 'error'> & { wide?: boolean }) {
  return (
    <Field label={label} tip={tip} error={error}>
      {(p) => <Text {...p} className={wide ? undefined : 'input-short'} autoCapitalize="none" {...rest} />}
    </Field>
  )
}

/** 說明最多幾個字，跟後端一樣。 */
export const NOTE_MAX = 100

/** 說明。寫目前幾個字，太長時馬上就說。 */
export function NoteField({ value, error, onChange }: { value: string; error?: string; onChange: (v: string) => void }) {
  const count = [...value.trim()].length
  return (
    <Field label={t('說明｜欄位')} error={count > NOTE_MAX ? t('說明最多{n}個字', NOTE_MAX) : error}>
      {(p) => (
        <div className="note-input">
          <textarea {...p} className="input" rows={2} dir={value ? 'auto' : undefined} value={value} placeholder={t('選填')} onChange={(e) => onChange(e.target.value.replace(/\s*[\r\n]+\s*/g, ' '))} />
          <small data-over={count > NOTE_MAX || undefined}>
            {count} / {NOTE_MAX}
          </small>
        </div>
      )}
    </Field>
  )
}

/** 清單上面的搜尋。 */
export const SearchBox = ({ label, value, onChange }: { label: string; value: string; onChange: (v: string) => void }) => (
  <label className="search">
    <Search aria-hidden="true" />
    <input type="search" aria-label={label} placeholder={t('搜尋')} value={value} onChange={(e) => onChange(e.target.value)} />
  </label>
)

/** 數字欄位清空時先留著空白，不要馬上跳回 0，使用者才改得動。 */
export function NumberInput({ value, onChange, ...rest }: Omit<TextProps, 'value' | 'onChange'> & { value: number; onChange: (v: number) => void }) {
  return <input className="input input-short" type="number" inputMode="numeric" value={Number.isNaN(value) ? '' : value} onChange={(e) => onChange(e.target.valueAsNumber)} {...rest} />
}

interface AmountProps extends Omit<TextProps, 'value' | 'onChange'> {
  /** 30s、5MB 這種寫法。 */
  value: string
  /** 可以選的單位，小的在前面。 */
  units: readonly Unit[]
  /** 平常是多少。留空就是用這個，格子裡寫淡淡的字。有 none 的話，是從 none 換過來時先填的。 */
  usual?: string
  /** 不用填數字的選項，例如「不限」，存成 off。 */
  none?: string
  off?: string
  onChange: (v: string) => void
}

/** 從 none 換過來時先填的數字。 */
const starts: Record<Unit, number> = { ms: 500, s: 30, m: 30, h: 24, d: 7, KB: 500, MB: 10, GB: 1 }

/** 數字加單位，例如 30 秒、5 MB。 */
export function Amount({ value = '', units, usual = '', none, off = '', onChange, ...rest }: AmountProps) {
  const [kept, setKept] = useState<Unit>() // 數字刪掉之後，單位要留著，不然重新填的數字會變成別的單位
  const blank = none === undefined && value === ''
  const now = amountOf(value, units)
  const { n, unit } = blank ? { n: NaN, unit: kept ?? (amountOf(usual, units).unit || units[0]!) } : none !== undefined && value === off ? { n: NaN, unit: '' as const } : now
  const fill = (n: number, unit: Unit) => {
    setKept(unit)
    onChange(Number.isNaN(n) && none === undefined && usual ? '' : `${Number.isNaN(n) ? '' : n}${unit}`)
  }
  const pick = (next: Unit) => fill(unit ? n : amountOf(usual, units).unit === next ? inUnit(usual, next) : starts[next], next)
  return (
    <div className="row row-tight">
      {unit && <NumberInput {...rest} min={0} step="any" placeholder={blank && usual ? `${inUnit(usual, unit)}` : undefined} value={n} onChange={(n) => fill(n, unit)} />}
      <Select
        {...(unit ? { 'aria-label': t('單位') } : (rest as object))}
        className="input-short"
        value={unit}
        options={[...(none === undefined ? [] : [['', none] as const]), ...units.map((u) => [u, unitName(u)] as const)]}
        onChange={(u) => (u ? pick(u) : onChange(off))}
      />
    </div>
  )
}

/** 一列設定，只有一格數字加單位。 */
export function AmountField({ label, tip, error, name, ...rest }: Omit<AmountProps, 'id' | 'name'> & Pick<FieldProps, 'label' | 'tip' | 'error' | 'name'>) {
  return (
    <Field label={label} tip={tip} error={error} name={name}>
      {(p) => <Amount {...p} {...rest} />}
    </Field>
  )
}

/** 留幾份：填數字，或選「不刪除」，存成 0。usual 是換回來時先填多少。 */
export function Keeping({ value, unit, usual, onChange, ...rest }: Omit<TextProps, 'value' | 'onChange'> & { value: number; unit: string; usual: number; onChange: (v: number) => void }) {
  const all = value === 0
  return (
    <div className="row row-tight">
      {!all && <NumberInput {...rest} min={1} value={value} onChange={(n) => onChange(n || NaN)} />}
      <Select
        {...(all ? (rest as object) : { 'aria-label': t('保留方式') })}
        className="input-short"
        value={all ? '' : 'some'}
        options={[
          ['', t('不刪除')],
          ['some', unit],
        ]}
        onChange={(v) => onChange(v ? usual : 0)}
      />
    </div>
  )
}

type SelectProps<T extends string> = Omit<SelectHTMLAttributes<HTMLSelectElement>, 'value' | 'onChange'> & {
  value: T
  /** 第三個是那幾個字的語言，跟畫面不一樣時才要寫。 */
  options: readonly (readonly [value: T, text: string, lang?: string])[]
  /** 排在最下面、用線隔開的，例如新增一個。 */
  more?: readonly [T, string]
  onChange: (v: T) => void
}

export function Select<T extends string>({ value, options, more, onChange, className = '', ...rest }: SelectProps<T>) {
  return (
    <select className={`input select ${className}`} value={value} onChange={(e) => onChange(e.target.value as T)} {...rest}>
      {options.map(([v, text, lang]) => (
        <option key={v} value={v} lang={lang}>
          {text}
        </option>
      ))}
      {more && (
        <>
          <hr />
          <option value={more[0]}>{more[1]}</option>
        </>
      )}
    </select>
  )
}

interface CheckProps {
  checked: boolean
  /** 裡面只選了幾個。 */
  mixed?: boolean
  label: string
  tip?: string
  /** 移上去才看得到的說明。 */
  hint?: string
  disabled?: boolean
  onChange: (on: boolean) => void
}

export function Check({ checked, mixed = false, label, tip, hint, disabled, onChange }: CheckProps) {
  const id = useId()
  const tipId = `${id}-tip`
  return (
    <div className="check" title={hint}>
      <input id={id} type="checkbox" title={hint} ref={(box) => void (box && (box.indeterminate = mixed && !checked))} checked={checked} disabled={disabled} aria-describedby={tip && tipId} onChange={(e) => onChange(e.target.checked)} />
      <label htmlFor={id}>{label}</label>
      {tip && <small id={tipId}>{tip}</small>}
    </div>
  )
}

/** 一整列只有開和關。 */
export const CheckField = ({ checked, label, tip, onChange }: CheckProps) => (
  <Field label={label} tip={tip}>
    {(p) => <input {...p} type="checkbox" checked={checked} onChange={(e) => onChange(e.target.checked)} />}
  </Field>
)

export function Segmented<T extends string>({ label, value, options, onChange }: { label: string; value: T; options: readonly (readonly [T, ReactNode])[]; onChange: (v: T) => void }) {
  const name = useId()
  return (
    <fieldset className="segmented">
      <legend className="sr-only">{label}</legend>
      {options.map(([v, text]) => (
        <label key={v}>
          <input type="radio" name={name} checked={v === value} onChange={() => onChange(v)} />
          <span>{text}</span>
        </label>
      ))}
    </fieldset>
  )
}

/** 寫 Caddyfile 用的輸入框。左邊有行號，錯誤訊息說第幾行時才找得到。 */
export function CodeInput({ value, least = 4, onChange, ...rest }: { value: string; least?: number; onChange: (v: string) => void; id?: string; placeholder?: string; 'aria-invalid'?: true; 'aria-describedby'?: string }) {
  const lines = Math.max(value.split('\n').length, least)
  return (
    <div className="code-input">
      <pre aria-hidden="true">{Array.from({ length: lines }, (_, i) => i + 1).join('\n')}</pre>
      <textarea value={value} onChange={(e) => onChange(e.target.value)} rows={lines} spellCheck={false} autoComplete="off" wrap="off" {...rest} />
    </div>
  )
}
