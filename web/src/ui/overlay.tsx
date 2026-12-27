import { X } from 'lucide-react'
import { type KeyboardEvent, type ReactNode, useEffect, useId, useRef, useState } from 'react'
import { useApp } from '../state'
import { Button, IconButton } from './controls'

interface DialogProps {
  title: string
  children: ReactNode
  onClose: () => void
  /** drawer 從右邊滑出來，用在內容比較長的編輯。 */
  kind?: 'box' | 'drawer'
  footer?: ReactNode
}

/** 用瀏覽器內建的 dialog，焦點會自動留在裡面，關掉後回到原本的按鈕。 */
export function Dialog({ title, children, onClose, kind = 'box', footer }: DialogProps) {
  const ref = useRef<HTMLDialogElement>(null)
  const titleId = useId()
  useEffect(() => {
    const d = ref.current
    const root = document.documentElement
    if (!document.querySelector('dialog[open]')) root.style.setProperty('--scrollbar', `${window.innerWidth - root.clientWidth}px`)
    if (d && !d.open) d.showModal()
    d?.querySelector<HTMLElement>('[data-first], .dialog-content input:not([type=radio])')?.focus()
    return () => d?.close()
  }, [])
  return (
    <dialog
      ref={ref}
      className={`dialog dialog-${kind}`}
      aria-labelledby={titleId}
      onCancel={(e) => {
        e.preventDefault()
        onClose()
      }}
      onMouseDown={(e) => e.target === ref.current && onClose()}
    >
      <div className="dialog-body">
        <header>
          <h2 id={titleId}>{title}</h2>
          <IconButton label="關閉" onClick={onClose}>
            <X />
          </IconButton>
        </header>
        <div className="dialog-content">{children}</div>
        {footer && <footer>{footer}</footer>}
      </div>
    </dialog>
  )
}

interface ConfirmProps {
  title: string
  text: string
  confirm: string
  busyKey: string
  onConfirm: () => Promise<boolean>
  onClose: () => void
}

export function Confirm({ title, text, confirm, busyKey, onConfirm, onClose }: ConfirmProps) {
  const { isBusy } = useApp()
  return (
    <Dialog
      title={title}
      onClose={onClose}
      footer={
        <>
          <Button data-first="" onClick={onClose}>
            取消
          </Button>
          <Button tone="danger" busy={isBusy(busyKey)} onClick={async () => (await onConfirm()) && onClose()}>
            {confirm}
          </Button>
        </>
      }
    >
      <p>{text}</p>
    </Dialog>
  )
}

export interface MenuItem {
  label: string
  icon: ReactNode
  danger?: boolean
  run: () => void
}

export function Menu({ label, icon, items }: { label: string; icon: ReactNode; items: MenuItem[] }) {
  const [open, setOpen] = useState(false)
  const root = useRef<HTMLDivElement>(null)
  const id = useId()

  useEffect(() => {
    if (!open) return
    root.current?.querySelector<HTMLElement>('[role=menuitem]')?.focus()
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
    const all = [...(root.current?.querySelectorAll<HTMLElement>('[role=menuitem]') ?? [])]
    const at = all.indexOf(document.activeElement as HTMLElement)
    const go = (i: number) => {
      e.preventDefault()
      all[(i + all.length) % all.length]?.focus()
    }
    if (e.key === 'Escape') close()
    else if (e.key === 'ArrowDown') go(at + 1)
    else if (e.key === 'ArrowUp') go(at - 1)
    else if (e.key === 'Home') go(0)
    else if (e.key === 'End') go(all.length - 1)
    else if (e.key === 'Tab') setOpen(false)
  }

  return (
    <div className="menu" ref={root}>
      <IconButton label={label} aria-haspopup="menu" aria-expanded={open} aria-controls={open ? id : undefined} onClick={() => setOpen(!open)}>
        {icon}
      </IconButton>
      {open && (
        <div role="menu" id={id} aria-label={label} onKeyDown={onKeyDown}>
          {items.map((item) => (
            <button
              key={item.label}
              type="button"
              role="menuitem"
              tabIndex={-1}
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
      )}
    </div>
  )
}

export function Toasts() {
  const { toasts, dismiss } = useApp()
  return (
    <div className="toasts" role="status" aria-live="polite">
      {toasts.map((t) => (
        <div key={t.id} className={`toast toast-${t.tone}`}>
          <span>{t.text}</span>
          {t.action && (
            <button
              type="button"
              onClick={() => {
                dismiss(t.id)
                t.action?.run()
              }}
            >
              {t.action.label}
            </button>
          )}
          <IconButton label="關閉" onClick={() => dismiss(t.id)}>
            <X />
          </IconButton>
        </div>
      ))}
    </div>
  )
}

/** 可以整段複製的指令。 */
export function Copyable({ text, label }: { text: string; label: string }) {
  const { notify } = useApp()
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(text)
      notify('已複製')
    } catch {
      notify('複製不了，請自己選取文字', 'bad')
    }
  }
  return (
    <div className="copyable">
      <pre tabIndex={0} aria-label={label}>
        {text}
      </pre>
      <Button onClick={copy} aria-label={`複製${label}`}>
        複製
      </Button>
    </div>
  )
}
