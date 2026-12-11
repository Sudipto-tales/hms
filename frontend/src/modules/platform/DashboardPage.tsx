import { LayoutDashboard } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Card } from '../../ui/display.tsx'
import { Page } from '../../ui/Page.tsx'
import { Empty } from '../../ui/states.tsx'
import { useMe } from './session.ts'

export default function DashboardPage() {
  const { t } = useTranslation()
  const { user } = useMe()
  return (
    <Page title={t('shell.dashboard')} sub={t('dashboard.sub', { name: user.name, role: t(`roles.${user.role}`) })} crumbs={[[t('shell.platform'), '/'], [t('shell.dashboard')]]}>
      <Card><Empty icon={LayoutDashboard} tone="teal" title={t('dashboard.emptyTitle')} text={t('dashboard.empty')} /></Card>
    </Page>
  )
}
