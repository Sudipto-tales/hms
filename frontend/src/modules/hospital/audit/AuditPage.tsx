import { useTranslation } from 'react-i18next'
import { AuditLog } from '../../../ui/AuditLog.tsx'
import { Page } from '../../../ui/Page.tsx'
import { NoAccess } from '../../../ui/states.tsx'
import { hospital } from '../api.ts'
import { can, useMe } from '../session.ts'

const KINDS = ['login.', 'password.', 'reset.', 'staff.', 'role.', 'support_session.', 'subscription.', 'terms.', 'audit.'] as const

export default function AuditPage() {
  const { t } = useTranslation()
  const me = useMe()
  const crumbs: [string, string?][] = [[t('hshell.overview'), '/'], [t('audit.title')]]
  if (!can(me, 'audit:view')) return <Page title={t('audit.title')} crumbs={crumbs}><NoAccess /></Page>
  return (
    <Page title={t('audit.title')} sub={t('audit.hospitalSub')} crumbs={crumbs}>
      <AuditLog api={hospital} scope="hospital" file="audit-log.csv" canExport={!me.persona} kinds={KINDS.map((k) => [k, t(`audit.hkinds.${k.slice(0, -1) as 'login'}`)])} />
    </Page>
  )
}
