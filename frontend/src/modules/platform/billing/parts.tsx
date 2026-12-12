import { useTranslation } from 'react-i18next'
import { Badge } from '../../../ui/display.tsx'
import { SUB, type SubStatus } from './billing.ts'

export function SubBadge({ status }: { status: SubStatus }) {
  const { t } = useTranslation()
  const [tone, icon] = SUB[status]
  return <Badge tone={tone} icon={icon}>{t(`subs.status.${status}`)}</Badge>
}
