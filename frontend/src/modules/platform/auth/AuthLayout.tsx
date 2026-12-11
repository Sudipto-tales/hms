import { Check, Lock, ShieldHalf } from 'lucide-react'
import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'

export function AuthLayout({ children }: { children: ReactNode }) {
  const { t } = useTranslation()
  return (
    <div className="grid min-h-screen bg-slate-50 lg:grid-cols-2 dark:bg-slate-950">
      <div className="relative hidden overflow-hidden bg-gradient-to-br from-slate-900 via-slate-900 to-teal-900 p-12 text-white lg:flex lg:flex-col">
        <div className="pointer-events-none absolute -right-24 -top-24 h-96 w-96 rounded-full bg-teal-500/10" />
        <div className="pointer-events-none absolute -bottom-32 left-10 h-80 w-80 rounded-full bg-cyan-400/10" />
        <div className="relative flex items-center gap-3">
          <span className="grid h-10 w-10 place-items-center rounded-xl bg-gradient-to-br from-teal-400 to-cyan-600"><ShieldHalf className="h-5 w-5" /></span>
          <div><p className="font-bold">{t('brand.name')}</p><p className="text-xs text-slate-400">{t('brand.console')}</p></div>
        </div>
        <div className="relative mt-auto max-w-md">
          <p className="inline-flex items-center gap-1.5 rounded-full bg-white/10 px-3 py-1 text-xs font-semibold text-teal-200"><Lock className="h-3.5 w-3.5" />{window.location.hostname}</p>
          <h1 className="mt-4 text-3xl font-bold leading-tight">{t('login.heading')}</h1>
          <ul className="mt-6 space-y-3 text-sm text-slate-300">
            {(['login.point1', 'login.point2', 'login.point3'] as const).map((k) => <li key={k} className="flex gap-2"><Check className="h-4 w-4 shrink-0 text-teal-400" />{t(k)}</li>)}
          </ul>
          <p className="mt-10 text-xs text-slate-500">{t('login.foot')}</p>
        </div>
      </div>
      <main className="grid place-items-center p-6">
        <div className="w-full max-w-sm">
          <div className="mb-8 flex items-center gap-3 lg:hidden">
            <span className="grid h-10 w-10 place-items-center rounded-xl bg-gradient-to-br from-teal-500 to-cyan-700 text-white"><ShieldHalf className="h-5 w-5" /></span>
            <p className="font-bold text-slate-900 dark:text-white">{t('brand.full')}</p>
          </div>
          {children}
        </div>
      </main>
    </div>
  )
}
