import { X } from 'lucide-react'
import { type KeyboardEvent, type ReactNode, useEffect, useEffectEvent, useId, useRef, useState } from 'react'
import { useUnsaved } from '../router'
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

/** 開著的視窗，最上面的排最後。 */
const opened: HTMLDialogElement[] = []

/** 用瀏覽器內建的 dialog，焦點會自動留在裡面。關掉後回到原本的按鈕。 */
export function Dialog({ title, children, onClose, kind = 'box', footer }: DialogProps) {
  const ref = useRef<HTMLDialogElement>(null)
  const titleId = useId()
  const close = useEffectEvent(onClose)
  useEffect(() => {
    const d = ref.current
    if (!d) return
    const before = document.activeElement as HTMLElement | null
    const root = document.documentElement
    if (opened.length === 0) root.style.setProperty('--scrollbar', `${window.innerWidth - root.clientWidth}px`)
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
      className={`dialog dialog-${kind}`}
      aria-labelledby={titleId}
      onMouseDown={(e) => {
        if (e.target !== ref.current) return
        e.preventDefault() // 不擋的話，瀏覽器會再把焦點移到點到的地方
        onClose()
      }}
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

/** 有還沒存的修改，還是要離開嗎。 */
export function Discard({ onStay, onLeave }: { onStay: () => void; onLeave: () => void }) {
  return (
    <Confirm
      title="要放棄修改嗎？"
      text="改的內容還沒有儲存。"
      confirm="放棄修改"
      busyKey=""
      onClose={onStay}
      onConfirm={async () => {
        onLeave()
        return false
      }}
    />
  )
}

/** 編輯視窗用的。有還沒存的修改時，關掉、換頁、重新整理都會先問。回傳關掉用的函式，還有要放進視窗裡的詢問。 */
export function useDiscard(dirty: boolean, onClose: () => void): [close: () => void, question: ReactNode] {
  const [asking, setAsking] = useState(false)
  useUnsaved(dirty)
  return [() => (dirty ? setAsking(true) : onClose()), asking && <Discard onStay={() => setAsking(false)} onLeave={onClose} />]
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
