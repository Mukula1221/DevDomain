import { X } from 'lucide-react'
import { type KeyboardEvent, type ReactNode, type RefObject, useEffect, useEffectEvent, useId, useLayoutEffect, useRef, useState } from 'react'
import { useCopy } from '../hooks'
import { focusStill, seen } from '../lib/focus'
import { t } from '../lib/lang'
import { DownloadToast, useDownloads } from '../site/downloads'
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

/** 打開之後要不要往上。下面放不下的話，整頁會被撐長，多出一條滾動條。上面也放不下就照舊往下。 */
export const opensUp = (at: { top: number; bottom: number }, height: number, bottom: number, top = 0): boolean => at.bottom + height > bottom && at.top - height > top

/** 關掉的動畫多久，跟 controls.css 的 .menu 一樣。 */
const LEAVE = 120

/** 關掉之後先留在畫面上，讓動畫做完。left 是正在關。 */
function useLeaving(open: boolean): { shown: boolean; left: boolean } {
  const [shown, setShown] = useState(open)
  if (open && !shown) setShown(true)
  useEffect(() => {
    if (open || !shown) return
    const timer = setTimeout(() => setShown(false), LEAVE)
    return () => clearTimeout(timer)
  }, [open, shown])
  return { shown: open || shown, left: !open && shown }
}

/** 打開的那一塊跟按鈕中間空多少。 */
const APART = 8

/** 打開的那一塊往上還是往下。還沒量好是 undefined，這時候先放游標的話，瀏覽器會把頁面捲到它原本的位置。 */
function useUpward(open: boolean, root: RefObject<HTMLDivElement | null>, always = false): boolean | undefined {
  const [up, setUp] = useState<boolean>()
  useLayoutEffect(() => {
    if (!open) return setUp(undefined) // 下次打開時可能已經捲到別的地方，要重新量
    const [button, box] = [root.current?.firstElementChild, root.current?.lastElementChild as HTMLElement | null | undefined]
    if (!button || !box) return
    const { top, bottom } = seen(button)
    setUp(always || opensUp(button.getBoundingClientRect(), box.offsetHeight + APART, bottom, top)) // 剛出現時有放大的動畫，用 getBoundingClientRect 量會矮一點
  }, [open, root, always])
  return up
}

export function Menu({ label, children, items, className = 'icon-btn', up, align = 'end', disabled }: MenuProps) {
  const [open, setOpen] = useState(false)
  const root = useRef<HTMLDivElement>(null)
  const id = useId()
  const groups = items.filter((g) => g.length > 0)
  const { shown, left } = useLeaving(open)
  const upward = useUpward(shown, root, up)
  const placed = open && upward !== undefined

  useEffect(() => {
    if (!placed) return
    focusStill(root.current?.querySelector<HTMLElement>('[role=menuitem]:enabled'), root.current?.lastElementChild)
    const outside = (e: PointerEvent) => {
      if (!root.current?.contains(e.target as Node)) setOpen(false)
    }
    document.addEventListener('pointerdown', outside)
    return () => document.removeEventListener('pointerdown', outside)
  }, [placed])

  const close = () => {
    setOpen(false)
    focusStill(root.current?.querySelector<HTMLElement>('button'))
  }
  const onKeyDown = (e: KeyboardEvent) => {
    const all = [...(root.current?.querySelectorAll<HTMLElement>('[role=menuitem]:enabled') ?? [])]
    const at = all.indexOf(document.activeElement as HTMLElement)
    const go = (i: number) => {
      e.preventDefault()
      focusStill(all[(i + all.length) % all.length])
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
      {shown && (
        <div role="menu" id={id} aria-label={label} inert={left} data-left={left || undefined} data-up={upward || undefined} data-align={align} onKeyDown={onKeyDown}>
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
  const { shown, left } = useLeaving(open)
  const upward = useUpward(shown, root)
  const placed = open && upward !== undefined
  useEffect(() => {
    if (!placed) return
    focusStill(root.current?.querySelector<HTMLElement>('.panel :is(select, input)'), root.current?.lastElementChild)
    const outside = (e: PointerEvent) => {
      if (!root.current?.contains(e.target as Node)) setOpen(false)
    }
    document.addEventListener('pointerdown', outside)
    return () => document.removeEventListener('pointerdown', outside)
  }, [placed])
  const close = () => {
    setOpen(false)
    focusStill(root.current?.querySelector('button'))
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
      {shown && (
        <div className="panel" role="dialog" id={id} aria-label={label} inert={left} data-left={left || undefined} data-up={upward || undefined}>
          {children(close)}
        </div>
      )}
    </div>
  )
}

export function Toasts() {
  const { toasts, dismiss } = useApp()
  const { jobs, hide } = useDownloads()
  const box = useRef<HTMLDivElement>(null)
  const shown = useRef(new Set<string>())
  // 進度一直在變，只看有哪幾個
  const keys = [...toasts.map((x) => `${x.id}${x.tone}`), ...jobs.map((s) => s.id)].join()
  // 有新的，或有開著的視窗時重新打開，才會疊在視窗上面。平常不重開，不然改一個字也會再跳一次
  useEffect(() => {
    const now = keys.split(',').filter(Boolean).map((key) => key.replace(/^(\d+)(ok|bad|busy)$/, '$1'))
    const again = now.some((key) => !shown.current.has(key)) || document.querySelector('dialog[open]') !== null
    if (again || now.length === 0) box.current?.hidePopover()
    if (again && now.length > 0) box.current?.showPopover()
    shown.current = new Set(now)
  }, [keys])
  return (
    <div className="toasts" role="status" aria-live="polite" popover="manual" ref={box}>
      {jobs.map((stack) => (
        <DownloadToast key={stack.id} stack={stack} onHide={() => hide(stack.id)} />
      ))}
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
          {toast.progress && <progress max={1} value={toast.progress.total > 0 ? toast.progress.done / toast.progress.total : undefined} aria-label={toast.text} />}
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
