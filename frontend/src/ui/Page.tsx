import { Fragment, useEffect, type ReactNode } from 'react'
import { ChevronRight } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'

type Props = { title: string; sub?: ReactNode; crumbs: [label: string, to?: string][]; actions?: ReactNode; children: ReactNode }

export function Page({ title, sub, crumbs, actions, children }: Props) {
  const { t } = useTranslation()
  useEffect(() => { document.title = `${title} · HMS` }, [title])
  return (
    <>
      <div className="mb-6 flex flex-wrap items-end justify-between gap-4">
        <div className="min-w-0">
          <nav className="mb-1.5 flex items-center gap-1.5 text-[13px] text-slate-500 dark:text-slate-400" aria-label={t('shell.crumbs')}>
            {crumbs.map(([label, to], i) => (
              <Fragment key={label}>
                {i > 0 && <ChevronRight className="h-3.5 w-3.5" />}
                {to ? <Link to={to} className="hover:text-teal-700 dark:hover:text-teal-400">{label}</Link> : <span className="font-medium text-slate-700 dark:text-slate-300">{label}</span>}
              </Fragment>
            ))}
          </nav>
          <h1 className="text-2xl font-bold tracking-tight text-slate-900 sm:text-[28px] dark:text-white">{title}</h1>
          {sub && <p className="mt-1 text-sm text-slate-500 dark:text-slate-400">{sub}</p>}
        </div>
        {actions && <div className="flex flex-wrap items-center gap-2">{actions}</div>}
      </div>
      <section>{children}</section>
    </>
  )
}
