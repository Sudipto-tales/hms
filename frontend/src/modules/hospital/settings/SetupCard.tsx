import { Building2, Check, ChevronDown, GitBranch, IndianRupee, LayoutGrid, ListChecks, Receipt, type LucideIcon } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { store } from '../../../lib/store.ts'
import { useHospital } from '../session.ts'
import { useSetup } from './settings.ts'

const ICONS: Record<string, LucideIcon> = { 'building-2': Building2, receipt: Receipt, 'git-branch': GitBranch, 'layout-grid': LayoutGrid, 'indian-rupee': IndianRupee }
const OPEN = 'hms-setup-open'

/** Demo admin.js checklistHTML: the Tenant Admin's setup steps, ticked from real data. Hidden once all are done. */
export function SetupCard() {
  const { t } = useTranslation()
  const { name } = useHospital()
  const { data: steps } = useSetup(true)
  const [open, setOpen] = useState(store.get(OPEN) !== 'no')
  if (!steps?.length || steps.every((s) => s.done)) return null
  const done = steps.filter((s) => s.done).length
  const next = steps.findIndex((s) => !s.done)
  const pct = Math.round(done / steps.length * 100)
  const left = steps.filter((s) => s.required && !s.done).length
  const toggle = () => { store.set(OPEN, open ? 'no' : 'yes'); setOpen(!open) }

  return (
    <div className="mb-5 overflow-hidden rounded-2xl border border-teal-200 bg-gradient-to-br from-teal-50 via-white to-white shadow-card dark:border-teal-500/20 dark:from-teal-500/10 dark:via-slate-900 dark:to-slate-900">
      <div className="flex flex-wrap items-center gap-4 px-5 py-4">
        <span className="grid h-11 w-11 shrink-0 place-items-center rounded-xl bg-teal-600 text-white shadow-sm"><ListChecks className="h-5 w-5" /></span>
        <div className="min-w-0 flex-1">
          <p className="font-semibold text-slate-900 dark:text-white">{t('setup.title', { name })}</p>
          <p className="text-[13px] text-slate-500 dark:text-slate-400">{left ? t('setup.left', { count: left }) : t('setup.requiredDone')}</p>
        </div>
        <div className="flex items-center gap-3">
          <div className="w-36">
            <div className="mb-1 flex justify-between text-xs"><span className="font-semibold text-slate-700 dark:text-slate-200">{t('setup.done', { done, of: steps.length })}</span><span className="text-slate-400">{pct}%</span></div>
            <div className="h-2 overflow-hidden rounded-full bg-teal-100 dark:bg-slate-800" role="progressbar" aria-valuenow={pct} aria-valuemin={0} aria-valuemax={100} aria-label={t('setup.progress')}>
              <div className="h-full rounded-full bg-teal-600 transition-all duration-700" style={{ width: `${pct}%` }} />
            </div>
          </div>
          <button type="button" className="rounded-lg p-2 text-slate-500 hover:bg-white/70 dark:hover:bg-slate-800" onClick={toggle} aria-expanded={open} aria-label={t('setup.toggle')}>
            <ChevronDown className={`h-4 w-4 transition-transform duration-300 ${open ? 'rotate-180' : ''}`} />
          </button>
        </div>
      </div>
      {open && (
        <ol className="grid gap-3 border-t border-teal-100 p-4 sm:grid-cols-2 lg:grid-cols-3 2xl:grid-cols-6 dark:border-slate-800">
          {steps.map((s, i) => {
            const Icon = s.done ? Check : ICONS[s.icon] ?? ListChecks
            const isNext = i === next
            return (
              <li key={s.key}>
                <Link to={s.nav} className={`flex h-full w-full items-start gap-3 rounded-xl border bg-white p-3 text-left transition hover:-translate-y-0.5 hover:shadow-md dark:bg-slate-900 ${isNext ? 'border-amber-300 ring-4 ring-amber-400/15 dark:border-amber-500/40' : 'border-slate-200 dark:border-slate-700'}`}>
                  <span className={`grid h-8 w-8 shrink-0 place-items-center rounded-lg ${s.done ? 'bg-emerald-50 text-emerald-600 dark:bg-emerald-500/10' : isNext ? 'bg-amber-50 text-amber-600 dark:bg-amber-500/10' : 'bg-slate-100 text-slate-500 dark:bg-slate-800'}`}><Icon className="h-4 w-4" /></span>
                  <span className="min-w-0">
                    <span className={`block text-[11px] font-semibold uppercase tracking-wider ${isNext ? 'text-amber-600' : 'text-slate-400'}`}>
                      {isNext ? t('setup.next') : s.done ? t('setup.stepDone') : t('setup.step', { n: i + 1 })}{s.required ? '' : ` · ${t('setup.optional')}`}
                    </span>
                    <span className="block text-sm font-semibold text-slate-900 dark:text-white">{s.title}</span>
                    <span className="block text-xs text-slate-500 dark:text-slate-400">{s.sub}</span>
                  </span>
                </Link>
              </li>
            )
          })}
        </ol>
      )}
    </div>
  )
}
