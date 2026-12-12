import { useTranslation } from 'react-i18next'
import { AuditLog } from '../../../ui/AuditLog.tsx'
import { Page } from '../../../ui/Page.tsx'
import { NoAccess } from '../../../ui/states.tsx'
import { platform } from '../api.ts'
import { useCan } from '../session.ts'

const KINDS = ['platform.login', 'platform.team.', 'platform.tenant.', 'platform.subscription.', 'platform.payment.', 'platform.account.', 'platform.persona.', 'platform.audit.'] as const

export default function AuditPage() {
  const { t } = useTranslation()
  const view = useCan('console:view')
  const exports = useCan('audit:export')
  const crumbs: [string, string?][] = [[t('shell.platform'), '/'], [t('audit.title')]]
  if (!view) return <Page title={t('audit.title')} crumbs={crumbs}><NoAccess /></Page>
  return (
    <Page title={t('audit.title')} sub={t('audit.platformSub')} crumbs={crumbs}>
      <AuditLog api={platform} scope="platform" file="hms-platform-audit.csv" canExport={exports} kinds={KINDS.map((k) => [k, t(`audit.pkinds.${k.replace('platform.', '').replace('.', '') as 'login'}`)])} />
    </Page>
  )
}
