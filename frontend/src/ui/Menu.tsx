import type { LucideIcon } from 'lucide-react'
import { useEffect, useRef, useState, type CSSProperties, type ReactNode } from 'react'
import { createPortal } from 'react-dom'

type Props = { label: string; trigger: ReactNode; className?: string; width?: string; children: (close: () => void) => ReactNode }

/** Placed on the page itself, not inside its parent, so a scrolling table can't cut it off. */
export function Menu({ label, trigger, className = '', width = 'w-56', children }: Props) {
  const button = useRef<HTMLButtonElement>(null)
  const panel = useRef<HTMLDivElement>(null)
  const [place, setPlace] = useState<CSSProperties | null>(null)
  const open = !!place

  function toggle() {
    if (open) return setPlace(null)
    const r = button.current!.getBoundingClientRect()
    const right = Math.max(16, window.innerWidth - r.right)
    const below = r.bottom < window.innerHeight - 260
    setPlace(below ? { right, top: r.bottom + 8 } : { right, bottom: window.innerHeight - r.top + 8 })
  }
  const close = () => {
    setPlace(null)
    button.current?.focus()
  }

  useEffect(() => {
    if (!open) return
    panel.current?.querySelector<HTMLElement>('[role=menuitem]')?.focus()
    const outside = (e: Event) => {
      const n = e.target as Node
      if (!panel.current?.contains(n) && !button.current?.contains(n)) setPlace(null)
    }
    const gone = () => setPlace(null)
    document.addEventListener('mousedown', outside)
    window.addEventListener('scroll', outside, true)
    window.addEventListener('resize', gone)
    return () => {
      document.removeEventListener('mousedown', outside)
      window.removeEventListener('scroll', outside, true)
      window.removeEventListener('resize', gone)
    }
  }, [open])

  function keys(e: React.KeyboardEvent) {
    if (e.key === 'Escape') {
      e.stopPropagation()
      return close()
    }
    if (e.key === 'Tab') return setPlace(null)
    if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp') return
    e.preventDefault()
    const items = [...panel.current!.querySelectorAll<HTMLElement>('[role=menuitem]')]
    const at = items.indexOf(document.activeElement as HTMLElement)
    items.at((at + (e.key === 'ArrowDown' ? 1 : -1)) % items.length)?.focus()
  }

  return (
    <>
      <button ref={button} type="button" className={className} aria-label={label} aria-haspopup="menu" aria-expanded={open} onClick={toggle}>{trigger}</button>
      {place && createPortal(
        <div ref={panel} role="menu" aria-label={label} style={place} onKeyDown={keys} className={`dropdown fixed z-[80] ${width} max-w-[calc(100vw-2rem)] rounded-2xl border border-slate-200 bg-white p-1.5 shadow-xl dark:border-slate-700 dark:bg-slate-800`}>
          <Items close={close}>{children}</Items>
        </div>,
        document.body,
      )}
    </>
  )
}

function Items({ close, children }: { close: () => void; children: Props['children'] }) {
  return children(close)
}

export function MenuItem({ icon: Icon, danger, onClick, children }: { icon?: LucideIcon; danger?: boolean; onClick: () => void; children: ReactNode }) {
  return (
    <button type="button" role="menuitem" tabIndex={-1} onClick={onClick} className={`flex w-full items-center gap-3 rounded-xl p-2.5 text-left text-[13px] font-medium outline-none hover:bg-slate-50 focus:bg-slate-50 dark:hover:bg-slate-700/50 dark:focus:bg-slate-700/50 ${danger ? 'text-rose-600 dark:text-rose-400' : ''}`}>
      {Icon && <Icon className="h-4 w-4 shrink-0" />}
      {children}
    </button>
  )
}
