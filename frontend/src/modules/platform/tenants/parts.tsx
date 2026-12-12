import { Ban, CircleCheck, Hospital, LoaderCircle, Wrench, type LucideIcon } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Badge } from '../../../ui/display.tsx'
import { initials, type Tone } from '../../../ui/styles.ts'
import type { Tenant } from './tenants.ts'

const STATE: Record<Tenant['status'], [Tone, LucideIcon]> = {
  provisioning: ['amber', LoaderCircle], setup: ['sky', Wrench], live: ['emerald', CircleCheck], inactive: ['rose', Ban],
}

export function Logo({ tenant: { name, theme }, size = 'h-11 w-11 text-sm' }: { tenant: Pick<Tenant, 'name' | 'theme'>; size?: string }) {
  if (theme?.logoUrl) return <img src={theme.logoUrl} alt="" className={`${size} shrink-0 rounded-xl bg-white object-contain shadow-sm`} />
  return (
    <span
      className={`grid ${size} shrink-0 place-items-center rounded-xl bg-gradient-to-br from-teal-500 to-cyan-700 font-bold text-white shadow-sm`}
      style={theme ? { background: `linear-gradient(135deg, ${theme.primary}, ${theme.accent})` } : undefined} aria-hidden
    >{initials(name)}</span>
  )
}

export function StateBadge({ tenant: { status } }: { tenant: Tenant }) {
  const { t } = useTranslation()
  const [tone, icon] = STATE[status]
  return <Badge tone={tone} icon={icon}>{t(`tenants.states.${status}`)}</Badge>
}

export function CategoryBadge({ tenant }: { tenant: Tenant }) {
  const { t } = useTranslation()
  return <Badge tone="violet" icon={Hospital}>{t(`tenants.categories.${tenant.category}`)}</Badge>
}
