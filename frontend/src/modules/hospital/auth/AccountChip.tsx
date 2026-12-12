import { Shield } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { initials } from '../../../ui/styles.ts'

export function AccountChip({ name, email }: { name: string; email: string }) {
  const { t } = useTranslation()
  return (
    <div className="mb-6 flex items-center gap-3 rounded-2xl border border-slate-200 bg-slate-50 p-2.5 pr-3 dark:border-slate-800 dark:bg-slate-950/60">
      <span className="grid h-10 w-10 shrink-0 place-items-center rounded-xl bg-gradient-to-br from-amber-400 to-orange-500 text-sm font-bold text-white">{initials(name)}</span>
      <div className="min-w-0 flex-1"><p className="truncate text-sm font-semibold text-slate-900 dark:text-white">{name}</p><p className="truncate text-xs text-slate-500">{email}</p></div>
      <span className="inline-flex items-center gap-1 rounded-full bg-amber-100 px-2 py-0.5 text-[11px] font-semibold text-amber-800 dark:bg-amber-500/15 dark:text-amber-300"><Shield className="h-3 w-3" />{t('hlogin.admin')}</span>
    </div>
  )
}
