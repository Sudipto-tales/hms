import { GitBranch, HardDrive, KeyRound, type LucideIcon } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import type { Limits } from './plans.ts'

export function LimitList({ limits, className = '' }: { limits: Limits; className?: string }) {
  const { t } = useTranslation()
  const row = (Icon: LucideIcon, text: string) => <li className="flex gap-2"><Icon className="h-4 w-4 text-slate-400" />{text}</li>
  const n = (v: number | null) => v?.toLocaleString('en-IN') ?? t('plans.unlimited')
  return (
    <ul className={`space-y-1.5 text-[13px] text-slate-600 dark:text-slate-300 ${className}`}>
      {row(GitBranch, t('plans.branches', { n: n(limits.branches) }))}
      {row(KeyRound, t('plans.users', { n: n(limits.users) }))}
      {row(HardDrive, t('plans.storage', { n: limits.storageGb === null ? t('plans.unlimited') : `${n(limits.storageGb)} GB` }))}
    </ul>
  )
}
