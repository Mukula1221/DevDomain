import { ArrowLeft, ChevronRight } from 'lucide-react'
import { type FormEvent, type ReactNode, type Ref, useEffect, useRef, useState } from 'react'
import type { Status } from '../lib/items'
import { list, t } from '../lib/lang'
import type { FieldErrors } from '../lib/problems'
import { same } from '../lib/same'
import { Link } from '../router'
import { Button } from './controls'

/** 圖示和名稱。 */
export const Brand = () => (
  <>
    <svg viewBox="0 0 32 32" aria-hidden="true">
      <path d="M8 10h9a6 6 0 0 1 6 6v6" />
      <circle cx="8" cy="10" r="4.5" />
      <circle cx="23" cy="23" r="4.5" className="solid" />
    </svg>
    DevDomain
  </>
)

/** 狀態的圓點。旁邊沒有文字時，要用 label 說給看不到顏色的人聽。 */
export function Dot({ tone, label }: { tone: Status['tone']; label?: string }) {
  return <span className="dot" data-tone={tone} role={label ? 'img' : undefined} aria-label={label} aria-hidden={label ? undefined : true} />
}

/** 展開和收合時慢慢變高變矮，收完才拿掉裡面的東西。剛打開頁面就是展開的不播動畫。 */
export function Slide({ open, children }: { open: boolean; children: ReactNode }) {
  const [at, setAt] = useState<'open' | 'moving' | 'shut'>(open ? 'open' : 'shut')
  if (at === (open ? 'shut' : 'open')) setAt('moving')
  if (!open && at === 'shut') return null
  return (
    <div className="slide" data-open={open || undefined} data-moving={at === 'moving' || undefined} inert={!open} onTransitionEnd={(e) => e.target === e.currentTarget && setAt(open ? 'open' : 'shut')}>
      <div>{children}</div>
    </div>
  )
}

export const Loading = () => <div className="skeleton" role="status" aria-label={t('讀取中')} />

/** 使用者寫的說明。line 是清單上的，只留一行，滑過去看全部。 */
export const About = ({ text = '', line }: { text?: string; line?: boolean }) =>
  text && (
    <p className="about" data-line={line || undefined} dir="auto" title={line ? text : undefined}>
      {text}
    </p>
  )

export const Empty = ({ children }: { children: ReactNode }) => <div className="empty">{children}</div>

interface HeadProps {
  title: ReactNode
  /** 使用者寫的說明。 */
  note?: string
  /** 標題下面那一行。 */
  below?: ReactNode
  children?: ReactNode
}

/** 每一頁最上面：標題、狀態、右邊的動作。手機寬度時左邊那一欄看不到，所以有返回。 */
export function Head({ title, note, below, children }: HeadProps) {
  return (
    <header className="head">
      <Link to="/" className="back">
        <ArrowLeft />
        {t('清單')}
      </Link>
      <div className="head-title">
        <h1>{title}</h1>
        <About text={note} />
        {below}
      </div>
      {children && <div className="head-actions">{children}</div>}
    </header>
  )
}

interface FoldProps {
  title: string
  /** 裡面有什麼，不用打開就看得到。 */
  note?: string
  /** 改過幾項，寫在標題旁邊。 */
  changed?: number
  /** 裡面有欄位要修改，會自己打開。 */
  broken?: boolean
  children: ReactNode
}

/** 可以收合的一列，平常收起來。 */
export function Fold({ title, note, changed = 0, broken = false, children }: FoldProps) {
  const [open, setOpen] = useState(broken)
  useEffect(() => {
    if (broken) setOpen(true)
  }, [broken])
  return (
    <details className="section" open={open} onToggle={(e) => setOpen(e.currentTarget.open)}>
      <summary>
        <div>
          <span>
            <ChevronRight />
            <span>
              {title}
              {changed > 0 && <small>{t('已修改{n}項', changed)}</small>}
            </span>
          </span>
          {note && <small>{note}</small>}
        </div>
      </summary>
      {children}
    </details>
  )
}

interface GroupProps<T> {
  title: string
  /** 裡面有什麼。沒有寫就列出欄位的名稱。 */
  note?: string
  /** 這一組有哪些欄位，用來算改了幾項、有沒有欄位要修改。 */
  keys: readonly (keyof T & string)[]
  /** 錯誤的欄位名稱跟 keys 不一樣的，例如存的是 passwordHash，後端說的是 password。 */
  also?: readonly string[]
  values: T
  defaults: T
  /** 錯誤的欄位名稱前面那一段，例如 options. */
  at: string
  errors: FieldErrors
  names?: Partial<Record<keyof T, string>>
  /** 裡面還有別處來的欄位，那幾個有沒有要修改的。 */
  broken?: boolean
  /** 平常看不到的欄位，不用列在 note。 */
  later?: readonly (keyof T)[]
  children: ReactNode
}

/** 收合的一組設定。網域、port 轉送和「設定」頁都用這個。 */
export function Group<T extends object>({ title, note, keys, also = [], values, defaults, at, errors, names, broken: more = false, later = [], children }: GroupProps<T>) {
  const about = note ?? (names && list(keys.filter((k) => !later.includes(k)).flatMap((k) => names[k] ?? [])))
  const broken = more || Object.keys(errors).some((e) => [...keys, ...also].some((k) => e === at + k || e.startsWith(`${at + k}[`)))
  return (
    <Fold title={title} note={about} changed={keys.filter((k) => !same(values[k], defaults[k])).length} broken={broken}>
      {children}
    </Fold>
  )
}

interface TabItem {
  to: string
  title: string
  current: boolean
  badge?: ReactNode
}

export function Tabs({ label, items }: { label: string; items: TabItem[] }) {
  const nav = useRef<HTMLElement>(null)
  const open = items.find((x) => x.current)?.to
  // 畫面窄時放不下全部的分頁，要看得到現在在哪一個
  useEffect(() => {
    nav.current?.querySelector('[aria-current]')?.scrollIntoView({ block: 'nearest', inline: 'nearest' }) // 新版 Chrome 會回傳 Promise，不能當成 effect 的回傳值
  }, [open])
  return (
    <nav ref={nav} className="tabs" aria-label={label}>
      {items.map((t) => (
        <Link key={t.to} to={t.to} aria-current={t.current ? 'page' : undefined}>
          {t.title}
          {t.badge}
        </Link>
      ))}
    </nav>
  )
}

interface FormProps {
  form: Ref<HTMLFormElement>
  dirty: boolean
  busy: boolean
  errors: FieldErrors
  /** 還沒存過的，一開始就要有「新增」和「取消」。 */
  adding?: boolean
  /** 新增的按鈕要寫什麼。 */
  submit?: string
  children: ReactNode
  onSubmit: () => void
  onDiscard: () => void
}

/** 可以儲存的一頁。改過了，右下角才會出現儲存的按鈕。 */
export function Form({ form, dirty, busy, errors, adding, submit = t('新增'), children, onSubmit, onDiscard }: FormProps) {
  const active = dirty || adding
  const send = (e: FormEvent) => {
    e.preventDefault()
    onSubmit()
  }
  return (
    <form ref={form} className="form" onSubmit={send} noValidate>
      {errors.other && (
        <p className="form-error" role="alert" tabIndex={-1}>
          {errors.other}
        </p>
      )}
      {children}
      <div className="save-bar" data-show={active || undefined}>
        {!adding && <span>{t('有未儲存的修改')}</span>}
        <Button disabled={!active} onClick={onDiscard}>
          {adding ? t('取消') : t('放棄修改')}
        </Button>
        <Button tone="fill" type="submit" disabled={!active} busy={busy}>
          {adding ? submit : t('儲存')}
        </Button>
      </div>
    </form>
  )
}
