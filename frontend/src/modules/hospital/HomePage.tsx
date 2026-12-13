import { LayoutDashboard } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Card } from '../../ui/display.tsx'
import { Page } from '../../ui/Page.tsx'
import { Empty } from '../../ui/states.tsx'
import { SetupCard } from './settings/SetupCard.tsx'
import { can, useHospital, useMe } from './session.ts'

export default function HomePage() {
  const { t } = useTranslation()
  const me = useMe()
  const { user } = me
  const { name } = useHospital()
  return (
    <Page title={t('hshell.dashboard')} sub={t('hshell.sub', { name: user.name })} crumbs={[[name, '/'], [t('hshell.dashboard')]]}>
      {can(me, 'settings:manage') && <SetupCard />}
      <Card><Empty icon={LayoutDashboard} tone="teal" title={t('hshell.emptyTitle')} text={t('hshell.empty')} /></Card>
    </Page>
  )
}
