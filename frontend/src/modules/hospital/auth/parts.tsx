import { ArrowLeft, CircleAlert, LoaderCircle } from 'lucide-react'
import { useEffect, useState, type ComponentProps, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'

export const INPUT = 'block w-full rounded-xl border border-slate-300 bg-white px-3.5 py-2.5 text-[15px] text-slate-900 outline-none transition placeholder:text-slate-400 focus:border-teal-500 focus:ring-4 focus:ring-teal-500/15 dark:border-slate-700 dark:bg-slate-950 dark:text-white'
export const SECONDARY = 'inline-flex h-11 w-full items-center justify-center gap-2 rounded-xl border border-slate-300 bg-white px-4 text-[15px] font-semibold text-slate-700 transition hover:bg-slate-50 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-200 dark:hover:bg-slate-800'
export const LINK = 'font-medium text-teal-700 hover:text-teal-800 hover:underline disabled:cursor-not-allowed disabled:text-slate-400 disabled:no-underline dark:text-teal-400 dark:disabled:text-slate-600'

export function Primary({ busy, className = '', disabled, children, ...rest }: ComponentProps<'button'> & { busy?: boolean }) {
  return (
    <button type="submit" disabled={busy || disabled} className={`inline-flex h-11 w-full items-center justify-center gap-2 rounded-xl bg-teal-600 px-4 text-[15px] font-semibold text-white shadow-sm transition hover:bg-teal-700 focus:outline-none focus:ring-4 focus:ring-teal-500/25 disabled:cursor-not-allowed disabled:opacity-60 ${className}`} {...rest}>
      {busy && <LoaderCircle className="h-4 w-4 animate-spin" />}
      {children}
    </button>
  )
}

export function ErrorBox({ children }: { children: ReactNode }) {
  if (!children) return null
  return <p role="alert" className="flex items-start gap-2 rounded-xl bg-rose-50 px-3 py-2.5 text-sm text-rose-700 dark:bg-rose-500/10 dark:text-rose-300"><CircleAlert className="mt-0.5 h-4 w-4 shrink-0" /><span>{children}</span></p>
}

export function Back({ onClick, children }: { onClick: () => void; children: ReactNode }) {
  return <button type="button" onClick={onClick} className="mb-5 inline-flex items-center gap-1.5 text-sm font-medium text-slate-500 hover:text-slate-800 dark:text-slate-400 dark:hover:text-white"><ArrowLeft className="h-4 w-4" />{children}</button>
}

export function Title({ children, sub }: { children: ReactNode; sub?: ReactNode }) {
  return (
    <>
      <h1 className="text-xl font-bold tracking-tight text-slate-900 dark:text-white">{children}</h1>
      {sub && <p className="mt-1 text-sm text-slate-500 dark:text-slate-400">{sub}</p>}
    </>
  )
}

export const Strong = ({ children }: { children?: ReactNode }) => <b className="whitespace-nowrap font-semibold text-slate-700 dark:text-slate-300">{children}</b>

export function Tick() {
  return <svg className="check-draw h-8 w-8" viewBox="0 0 24 24" fill="none" aria-hidden><path d="M5 12.5l4.5 4.5L19 7.5" stroke="currentColor" strokeWidth="2.6" strokeLinecap="round" strokeLinejoin="round" /></svg>
}

/** "Resend code", greyed out until the server would send another. */
export function Resend({ wait, onClick }: { wait: number; onClick: () => void }) {
  const { t } = useTranslation()
  const [left, setLeft] = useState(wait)
  useEffect(() => {
    if (left <= 0) return
    const timer = setTimeout(() => setLeft(left - 1), 1000)
    return () => clearTimeout(timer)
  }, [left])
  return <button type="button" disabled={left > 0} onClick={onClick} className={LINK}>{left > 0 ? t('hlogin.resendIn', { n: left }) : t('hlogin.resend')}</button>
}
