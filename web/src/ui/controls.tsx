import { type ButtonHTMLAttributes, type InputHTMLAttributes, type ReactNode, type SelectHTMLAttributes, useId } from 'react'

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

/** 名詞需要解釋時，滑過去或用鍵盤移過去才顯示。 */
function Term({ tip, children }: { tip?: string; children: ReactNode }) {
  const id = useId()
  if (!tip) return <>{children}</>
  return (
    <span className="term" tabIndex={0} aria-describedby={id}>
      {children}
      <span role="tooltip" id={id}>
        {tip}
      </span>
    </span>
  )
}

interface FieldProps {
  label: string
  tip?: string
  error?: string
  wide?: boolean
  children: (props: { id: string; 'aria-invalid'?: true; 'aria-describedby'?: string }) => ReactNode
}

export function Field({ label, tip, error, wide, children }: FieldProps) {
  const id = useId()
  const errorId = `${id}-error`
  return (
    <div className={`field${wide ? ' field-wide' : ''}`} data-invalid={error ? '' : undefined}>
      <label htmlFor={id}>
        <Term tip={tip}>{label}</Term>
      </label>
      {children(error ? { id, 'aria-invalid': true, 'aria-describedby': errorId } : { id })}
      {error && (
        <p className="error" id={errorId}>
          {error}
        </p>
      )}
    </div>
  )
}

type TextProps = Omit<InputHTMLAttributes<HTMLInputElement>, 'value' | 'onChange'> & { value: string; onChange: (v: string) => void }

export function Text({ value, onChange, className = '', ...rest }: TextProps) {
  return <input className={`input ${className}`} dir={value ? 'auto' : undefined} value={value} onChange={(e) => onChange(e.target.value)} autoComplete="off" spellCheck={false} {...rest} />
}

/** 數字欄位清空時先留著空白，不要馬上跳回 0，使用者才改得動。 */
export function NumberInput({ value, onChange, ...rest }: Omit<TextProps, 'value' | 'onChange'> & { value: number; onChange: (v: number) => void }) {
  return <input className="input input-short" type="number" inputMode="numeric" value={Number.isNaN(value) ? '' : value} onChange={(e) => onChange(e.target.valueAsNumber)} {...rest} />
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

export function Check({ checked, label, tip, onChange }: { checked: boolean; label: string; tip?: string; onChange: (on: boolean) => void }) {
  const id = useId()
  return (
    <div className="check">
      <input id={id} type="checkbox" checked={checked} onChange={(e) => onChange(e.target.checked)} />
      <label htmlFor={id}>
        <Term tip={tip}>{label}</Term>
      </label>
    </div>
  )
}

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
export function CodeInput({ value, onChange, ...rest }: { value: string; onChange: (v: string) => void; id?: string; placeholder?: string; 'aria-invalid'?: true; 'aria-describedby'?: string }) {
  const lines = Math.max(value.split('\n').length, 4)
  return (
    <div className="code-input">
      <pre aria-hidden="true">{Array.from({ length: lines }, (_, i) => i + 1).join('\n')}</pre>
      <textarea value={value} onChange={(e) => onChange(e.target.value)} rows={lines} spellCheck={false} autoComplete="off" wrap="off" {...rest} />
    </div>
  )
}
