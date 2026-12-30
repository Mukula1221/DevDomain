import { X } from 'lucide-react'
import { type KeyboardEvent, type ReactNode, useEffect, useEffectEvent, useId, useRef, useState } from 'react'
import { useCopy } from '../hooks'
import { t } from '../lib/lang'
import type { useSubmit } from '../hooks'
import { useApp } from '../state'
import { Button, IconButton } from './controls'

interface DialogProps {
  title: string
  children: ReactNode
  /** 沒有就不能關，例如要先登入。 */
  onClose?: () => void
  wide?: boolean
  footer?: ReactNode
}

/** 開著的視窗，最上面的排最後。 */
const opened: HTMLDialogElement[] = []

interface FormDialogProps extends Omit<DialogProps, 'footer' | 'onClose'>, Pick<ReturnType<typeof useSubmit>, 'form' | 'busy' | 'errors'> {
  /** 主要按鈕上的字。 */
  submit: string
  onSubmit: () => void
  onClose: () => void
}

/** 填好按下去才送出的對話框。form、busy、errors 來自 useSubmit。 */
export function FormDialog({ title, wide, submit, form, busy, errors, children, onSubmit, onClose }: FormDialogProps) {
  const id = useId()
  return (
    <Dialog
      title={title}
      wide={wide}
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>{t('取消')}</Button>
          <Button tone="fill" type="submit" form={id} busy={busy}>
            {submit}
          </Button>
        </>
      }
    >
      <form
        id={id}
        ref={form}
        className="form"
        noValidate
        onSubmit={(e) => {
          e.preventDefault()
          e.stopPropagation() // 不擋的話，外面正在填的網域也會送出
          onSubmit()
        }}
      >
        {errors.other && (
          <p className="form-error" role="alert" tabIndex={-1}>
            {errors.other}
          </p>
        )}
        {children}
      </form>
    </Dialog>
  )
}

/** 用瀏覽器內建的 dialog，焦點會自動留在裡面。關掉後回到原本的按鈕。 */
export function Dialog({ title, children, onClose, wide, footer }: DialogProps) {
  const ref = useRef<HTMLDialogElement>(null)
  const titleId = useId()
  const close = useEffectEvent(() => onClose?.())
  useEffect(() => {
    const d = ref.current
    if (!d) return
    const before = document.activeElement as HTMLElement | null
    d.showModal()
    opened.push(d)
    d.querySelector<HTMLElement>('[data-first], .dialog-content input:not([type=radio])')?.focus()
    // 連按 Esc 時，瀏覽器從第二次開始會直接關掉視窗，擋不住，所以自己處理
    const onKey = (e: globalThis.KeyboardEvent) => {
      if (e.key !== 'Escape' || e.isComposing || opened.at(-1) !== d) return
      e.preventDefault()
      close()
    }
    document.addEventListener('keydown', onKey)
    return () => {
      document.removeEventListener('keydown', onKey)
      opened.splice(opened.indexOf(d), 1)
      d.close()
      // 到這裡時 React 已經先把視窗拿掉，瀏覽器不會自己把焦點還回去
      before?.focus({ preventScroll: true })
    }
  }, [])
  return (
    <dialog
      ref={ref}
      className="dialog"
      data-wide={wide || undefined}
      aria-labelledby={titleId}
      onMouseDown={(e) => {
        if (e.target !== ref.current) return
        e.preventDefault() // 不擋的話，瀏覽器會再把焦點移到點到的地方
        onClose?.()
      }}
    >
      <div className="dialog-body">
        <header>
          <h2 id={titleId}>{title}</h2>
          {onClose && (
            <IconButton label={t('關閉')} onClick={onClose}>
              <X />
            </IconButton>
          )}
        </header>
        <div className="dialog-content">{children}</div>
        {footer && <footer>{footer}</footer>}
      </div>
    </dialog>
  )
}

interface ConfirmProps {
  title: string
  children: ReactNode
  confirm: string
  busyKey: string
  /** 不會弄丟東西的動作用一般的按鈕。 */
  safe?: boolean
  onConfirm: () => Promise<boolean>
  onClose: () => void
}

export function Confirm({ title, children, confirm, busyKey, safe, onConfirm, onClose }: ConfirmProps) {
  const { isBusy } = useApp()
  return (
    <Dialog
      title={title}
      onClose={onClose}
      footer={
        <>
          <Button data-first="" onClick={onClose}>
            {t('取消')}
          </Button>
          <Button tone={safe ? 'fill' : 'danger'} busy={isBusy(busyKey)} onClick={async () => (await onConfirm()) && onClose()}>
            {confirm}
          </Button>
        </>
      }
    >
      {children}
    </Dialog>
  )
}

/** 有還沒存的修改，還是要離開嗎。 */
export function Discard({ onStay, onLeave }: { onStay: () => void; onLeave: () => void }) {
  return (
    <Confirm
      title={t('要放棄修改嗎？')}
      confirm={t('放棄修改')}
      busyKey=""
      onClose={onStay}
      onConfirm={async () => {
        onLeave()
        return false
      }}
    >
      <p>{t('修改的內容尚未儲存。')}</p>
    </Confirm>
  )
}

export interface MenuItem {
  label: string
  icon: ReactNode
  danger?: boolean
  disabled?: boolean
  run: () => void
}

interface MenuProps {
  label: string
  /** 按鈕的內容。 */
  children: ReactNode
  /** 用陣列分組，中間會畫一條線。 */
  items: MenuItem[][]
  className?: string
  /** 往上展開，用在畫面最下面的。 */
  up?: boolean
  align?: 'start' | 'end'
  disabled?: boolean
}

export function Menu({ label, children, items, className = 'icon-btn', up, align = 'end', disabled }: MenuProps) {
  const [open, setOpen] = useState(false)
  const root = useRef<HTMLDivElement>(null)
  const id = useId()
  const groups = items.filter((g) => g.length > 0)

  useEffect(() => {
    if (!open) return
    root.current?.querySelector<HTMLElement>('[role=menuitem]:enabled')?.focus()
    const outside = (e: PointerEvent) => {
      if (!root.current?.contains(e.target as Node)) setOpen(false)
    }
    document.addEventListener('pointerdown', outside)
    return () => document.removeEventListener('pointerdown', outside)
  }, [open])

  const close = () => {
    setOpen(false)
    root.current?.querySelector<HTMLElement>('button')?.focus()
  }
  const onKeyDown = (e: KeyboardEvent) => {
    const all = [...(root.current?.querySelectorAll<HTMLElement>('[role=menuitem]:enabled') ?? [])]
    const at = all.indexOf(document.activeElement as HTMLElement)
    const go = (i: number) => {
      e.preventDefault()
      all[(i + all.length) % all.length]?.focus()
    }
    if (e.key === 'Escape') {
      e.stopPropagation()
      e.preventDefault() // 不擋的話，瀏覽器會把外面的視窗也關掉
      close()
    } else if (e.key === 'ArrowDown') go(at + 1)
    else if (e.key === 'ArrowUp') go(at - 1)
    else if (e.key === 'Home') go(0)
    else if (e.key === 'End') go(all.length - 1)
    else if (e.key === 'Tab') setOpen(false)
  }

  if (groups.length === 0) return null
  return (
    <div className="menu" ref={root}>
      <button type="button" className={className} aria-label={label} title={className === 'icon-btn' ? label : undefined} aria-haspopup="menu" aria-expanded={open} aria-controls={open ? id : undefined} disabled={disabled} onClick={() => setOpen(!open)}>
        {children}
      </button>
      {open && (
        <div role="menu" id={id} aria-label={label} data-up={up || undefined} data-align={align} onKeyDown={onKeyDown}>
          {groups.map((group, i) => (
            <div role="group" key={i}>
              {group.map((item) => (
                <button
                  key={item.label}
                  type="button"
                  role="menuitem"
                  tabIndex={-1}
                  disabled={item.disabled}
                  className={item.danger ? 'danger' : undefined}
                  onClick={() => {
                    close()
                    item.run()
                  }}
                >
                  {item.icon}
                  {item.label}
                </button>
              ))}
            </div>
          ))}
        </div>
      )}
    </div>
  )
}

interface PopoverProps {
  /** 按鈕和打開的那一塊叫什麼。 */
  label: string
  /** 按鈕上的圖示，名稱滑過去才看得到。 */
  button: ReactNode
  /** 按「完成」要關掉。 */
  children: (close: () => void) => ReactNode
}

/** 按鈕下面打開的一小塊，可以放表單。按 Esc 或點旁邊會關掉。 */
export function Popover({ label, button, children }: PopoverProps) {
  const [open, setOpen] = useState(false)
  const root = useRef<HTMLDivElement>(null)
  const id = useId()
  useEffect(() => {
    if (!open) return
    root.current?.querySelector<HTMLElement>('.panel :is(select, input)')?.focus()
    const outside = (e: PointerEvent) => {
      if (!root.current?.contains(e.target as Node)) setOpen(false)
    }
    document.addEventListener('pointerdown', outside)
    return () => document.removeEventListener('pointerdown', outside)
  }, [open])
  const close = () => {
    setOpen(false)
    root.current?.querySelector('button')?.focus()
  }
  return (
    <div
      className="menu"
      ref={root}
      onKeyDown={(e) => {
        if (!open || e.key !== 'Escape') return
        e.stopPropagation()
        close()
      }}
    >
      <Button className="btn-icon" aria-label={label} title={label} aria-haspopup="dialog" aria-expanded={open} aria-controls={open ? id : undefined} onClick={() => setOpen(!open)}>
        {button}
      </Button>
      {open && (
        <div className="panel" role="dialog" id={id} aria-label={label}>
          {children(close)}
        </div>
      )}
    </div>
  )
}

export function Toasts() {
  const { toasts, dismiss } = useApp()
  const box = useRef<HTMLDivElement>(null)
  const shown = useRef(0)
  // 有新的，或有開著的視窗時重新打開，才會疊在視窗上面。平常不重開，不然改一個字也會再跳一次
  useEffect(() => {
    const newest = Math.max(0, ...toasts.map((x) => x.id))
    const again = newest > shown.current || document.querySelector('dialog[open]') !== null
    if (again || toasts.length === 0) box.current?.hidePopover()
    if (again && toasts.length > 0) box.current?.showPopover()
    shown.current = Math.max(newest, shown.current)
  }, [toasts])
  return (
    <div className="toasts" role="status" aria-live="polite" popover="manual" ref={box}>
      {toasts.map((toast) => (
        <div key={toast.id} className="toast" data-tone={toast.tone}>
          {toast.tone === 'busy' && <i className="spin" aria-hidden="true" />}
          <span>{toast.text}</span>
          {toast.action && (
            <button
              type="button"
              onClick={() => {
                dismiss(toast.id)
                toast.action?.run()
              }}
            >
              {toast.action.label}
            </button>
          )}
          {toast.tone !== 'busy' && (
            <IconButton label={t('關閉')} onClick={() => dismiss(toast.id)}>
              <X />
            </IconButton>
          )}
        </div>
      ))}
    </div>
  )
}

/** 可以整段複製的指令。 */
export function Copyable({ text, label }: { text: string; label: string }) {
  const copy = useCopy()
  return (
    <div className="copyable">
      <pre tabIndex={0} aria-label={label}>
        {text}
      </pre>
      <Button onClick={() => copy(text)} aria-label={t('複製{label}', label)}>
        {t('複製')}
      </Button>
    </div>
  )
}
