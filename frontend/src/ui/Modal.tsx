import { X, type LucideIcon } from 'lucide-react'
import { useEffect, useId, useRef, type ReactNode, type SubmitEvent } from 'react'
import { createPortal } from 'react-dom'
import { useTranslation } from 'react-i18next'
import { IconButton } from './Button.tsx'
import { TONES, type Tone } from './styles.ts'
import type { useSubmit } from './useSubmit.ts'

type Props = {
  title: string
  sub?: ReactNode
  icon?: LucideIcon
  tone?: Tone
  size?: string
  onClose: () => void
  /** Given together, these make the dialog a form. */
  onSubmit?: () => void
  submit?: ReturnType<typeof useSubmit>
  ok?: string
  danger?: boolean
  foot?: ReactNode | false
  children: ReactNode
}

const focusable = 'a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled])'

export function Modal({ title, sub, icon: Icon, tone = 'teal', size = 'max-w-lg', onClose, onSubmit, submit, ok, danger, foot, children }: Props) {
  const { t } = useTranslation()
  const id = useId()
  const panel = useRef<HTMLDivElement>(null)
  const busy = !!submit?.busy

  useEffect(() => {
    const before = document.activeElement as HTMLElement | null
    const p = panel.current
    ;(p?.querySelector<HTMLElement>('input, textarea, select') ?? p)?.focus()
    return () => before?.focus()
  }, [])

  const close = () => { if (!busy) onClose() }

  function keys(e: React.KeyboardEvent) {
    e.stopPropagation()
    if (e.key === 'Escape') return close()
    if (e.key !== 'Tab') return
    const all = [...panel.current!.querySelectorAll<HTMLElement>(focusable)]
    const edge = e.shiftKey ? all[0] : all.at(-1)
    if (document.activeElement !== edge && document.activeElement !== panel.current) return
    e.preventDefault()
    ;(e.shiftKey ? all.at(-1) : all[0])?.focus()
  }

  const body = (
    <>
      <div className="flex items-start gap-3 border-b border-slate-100 px-6 py-5 dark:border-slate-800">
        {Icon && <span className={`grid h-10 w-10 shrink-0 place-items-center rounded-xl ${TONES[tone]}`}><Icon className="h-5 w-5" /></span>}
        <div className="min-w-0 flex-1">
          <h3 id={id} className="text-lg font-semibold text-slate-900 dark:text-white">{title}</h3>
          {sub && <p className="text-sm text-slate-500 dark:text-slate-400">{sub}</p>}
        </div>
        <IconButton icon={X} label={t('common.close')} onClick={close} />
      </div>
      <div className="thin-scroll max-h-[70vh] overflow-y-auto px-6 py-5">{children}</div>
      {foot !== false && (
        <div className="flex flex-wrap justify-end gap-2 rounded-b-2xl border-t border-slate-100 bg-slate-50/60 px-6 py-4 dark:border-slate-800 dark:bg-slate-800/30">
          {foot ?? (
            <>
              <button type="button" onClick={close} className="h-10 rounded-xl border border-slate-200 bg-white px-4 text-sm font-semibold hover:bg-slate-50 dark:border-slate-700 dark:bg-slate-900 dark:hover:bg-slate-800">{t('common.cancel')}</button>
              {onSubmit && <button type="submit" disabled={busy} className={`h-10 rounded-xl ${danger ? 'bg-rose-600 hover:bg-rose-700' : 'bg-teal-600 hover:bg-teal-700'} px-4 text-sm font-semibold text-white disabled:cursor-not-allowed disabled:opacity-50`}>{ok ?? t('common.save')}</button>}
            </>
          )}
        </div>
      )}
    </>
  )

  const send = (e: SubmitEvent) => {
    e.preventDefault()
    onSubmit?.()
  }

  return createPortal(
    // A form stays open on an outside click, so nothing typed is lost.
    <div className="modal overlay-blur fixed inset-0 z-[70] grid place-items-center bg-slate-900/50 p-4" onMouseDown={(e) => { if (e.target === e.currentTarget && !onSubmit) close() }}>
      <div ref={panel} tabIndex={-1} role="dialog" aria-modal="true" aria-labelledby={id} onKeyDown={keys} className={`modal-panel w-full ${size} rounded-2xl bg-white shadow-2xl outline-none dark:bg-slate-900`}>
        {onSubmit ? <form ref={submit?.form} noValidate onSubmit={send}>{body}</form> : body}
      </div>
    </div>,
    document.body,
  )
}
