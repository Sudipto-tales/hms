import { ArrowUpRight, Ban, Blocks, Building2, CircleCheck, Globe, Hospital, LayoutGrid, List, LoaderCircle, Pencil, Plus, Search, Wrench, type LucideIcon } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { fmtDate } from '../../../lib/date.ts'
import { Button, IconButton } from '../../../ui/Button.tsx'
import { Badge, Table } from '../../../ui/display.tsx'
import { Segmented, Switch } from '../../../ui/form.tsx'
import { Page } from '../../../ui/Page.tsx'
import { Empty, Failed, Loading, NoAccess } from '../../../ui/states.tsx'
import { CARD, initials, type Tone } from '../../../ui/styles.ts'
import { useCan } from '../session.ts'
import { StatusDialog } from './StatusDialog.tsx'
import { TenantForm } from './TenantForm.tsx'
import { hostOf, useTenants, type Tenant } from './tenants.ts'

const STATE: Record<Tenant['status'], [Tone, LucideIcon]> = {
  provisioning: ['amber', LoaderCircle], setup: ['sky', Wrench], live: ['emerald', CircleCheck], inactive: ['rose', Ban],
}

type Open = { what: 'add' } | { what: 'edit' | 'switch'; tenant: Tenant }
type Row = { tenant: Tenant; manage: boolean; open: (o: Open) => void }

export default function TenantsPage() {
  const { t } = useTranslation()
  const view = useCan('console:view')
  const manage = useCan('tenant:manage')
  const [open, setOpen] = useState<Open | null>(null)

  return (
    <Page
      title={t('tenants.title')} sub={t('tenants.sub')} crumbs={[[t('shell.platform'), '/'], [t('tenants.title')]]}
      actions={manage && <Button kind="primary" icon={Plus} size="h-10 px-4" onClick={() => setOpen({ what: 'add' })}>{t('tenants.add')}</Button>}
    >
      <div className={CARD}>{view ? <Tenants manage={manage} open={setOpen} /> : <NoAccess />}</div>
      {open?.what === 'add' && <TenantForm onClose={() => setOpen(null)} />}
      {open?.what === 'edit' && <TenantForm tenant={open.tenant} onClose={() => setOpen(null)} />}
      {open?.what === 'switch' && <StatusDialog tenant={open.tenant} onClose={() => setOpen(null)} />}
    </Page>
  )
}

function Tenants({ manage, open }: Omit<Row, 'tenant'>) {
  const { t } = useTranslation()
  const { data, isError, refetch } = useTenants()
  const [q, setQ] = useState('')
  const [status, setStatus] = useState('all')
  const [view, setView] = useState<'grid' | 'list'>('grid')

  if (!data) return isError ? <Failed onRetry={() => void refetch()} /> : <Loading />
  if (!data.length) {
    return <Empty icon={Building2} tone="teal" title={t('tenants.none')} text={manage ? t('tenants.noneText') : undefined} />
  }
  const find = q.trim().toLowerCase()
  const shown = data.filter((x) => `${x.name} ${x.slug}`.toLowerCase().includes(find) && (status === 'all' || (x.status === 'inactive') === (status === 'inactive')))
  const label = (Icon: LucideIcon, text: string) => <><Icon className="h-3.5 w-3.5" />{text}</>

  return (
    <>
      <div className="flex flex-wrap items-center gap-2 border-b border-slate-100 px-4 py-3 dark:border-slate-800">
        <div className="relative min-w-[200px] flex-1 sm:max-w-xs">
          <Search className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-slate-400" />
          <input type="search" value={q} onChange={(e) => setQ(e.target.value)} placeholder={t('tenants.search')} className="adm-select w-full !pl-9" aria-label={t('tenants.searchLabel')} />
        </div>
        <select className="adm-select" value={status} onChange={(e) => setStatus(e.target.value)} aria-label={t('tenants.status')}>
          <option value="all">{t('tenants.anyStatus')}</option>
          <option value="active">{t('tenants.active')}</option>
          <option value="inactive">{t('tenants.deactivated')}</option>
        </select>
        <span className="flex-1" />
        <span className="text-xs text-slate-500">{t('tenants.count', { shown: shown.length, all: data.length })}</span>
        <Segmented label={t('tenants.view')} value={view} onChange={setView} options={[['grid', label(LayoutGrid, t('tenants.grid'))], ['list', label(List, t('tenants.list'))]]} />
      </div>
      {view === 'list'
        ? <Rows tenants={shown} manage={manage} open={open} />
        : (
          <div className="grid gap-4 p-4 sm:grid-cols-2 xl:grid-cols-3">
            {shown.map((x) => <TenantCard key={x.id} tenant={x} manage={manage} open={open} />)}
            {!shown.length && <p className="col-span-full py-12 text-center text-sm text-slate-500">{t('tenants.noMatch')}</p>}
          </div>
        )}
    </>
  )
}

const Logo = ({ name, size = 'h-11 w-11 text-sm' }: { name: string; size?: string }) => (
  <span className={`grid ${size} shrink-0 place-items-center rounded-xl bg-gradient-to-br from-teal-500 to-cyan-700 font-bold text-white shadow-sm`} aria-hidden>{initials(name)}</span>
)

function StateBadge({ tenant: { status } }: { tenant: Tenant }) {
  const { t } = useTranslation()
  const [tone, icon] = STATE[status]
  return <Badge tone={tone} icon={icon}>{t(`tenants.states.${status}`)}</Badge>
}

function CategoryBadge({ tenant }: { tenant: Tenant }) {
  const { t } = useTranslation()
  return <Badge tone="violet" icon={Hospital}>{t(`tenants.categories.${tenant.category}`)}</Badge>
}

function ActiveSwitch({ tenant, manage, open }: Row) {
  const { t } = useTranslation()
  return <Switch on={tenant.status !== 'inactive'} disabled={!manage || tenant.status === 'provisioning'} label={t('tenants.switchLabel', { name: tenant.name })} onChange={() => open({ what: 'switch', tenant })} />
}

function Actions({ tenant, manage, open }: Row) {
  const { t } = useTranslation()
  return (
    <>
      {manage && <IconButton icon={Pencil} label={`${t('tenants.edit')}: ${tenant.name}`} onClick={() => open({ what: 'edit', tenant })} />}
      <Link to={`/tenants/${tenant.id}/modules`} className="rounded-lg p-1.5 text-slate-400 transition hover:bg-slate-100 hover:text-slate-700 dark:hover:bg-slate-800 dark:hover:text-slate-200" aria-label={`${t('tenants.modules')}: ${tenant.name}`} title={t('tenants.modules')}><Blocks className="h-4 w-4" /></Link>
      <a href={`//${hostOf(tenant.slug)}`} target="_blank" rel="noopener noreferrer" className="rounded-lg p-1.5 text-slate-400 transition hover:bg-slate-100 hover:text-slate-700 dark:hover:bg-slate-800 dark:hover:text-slate-200" aria-label={`${t('tenants.openSite')}: ${tenant.name}`} title={t('tenants.openSite')}><ArrowUpRight className="h-4 w-4" /></a>
    </>
  )
}

function TenantCard({ tenant, manage, open }: Row) {
  const { t } = useTranslation()
  const off = tenant.status === 'inactive'
  const last = tenant.lastChange
  return (
    <article aria-label={tenant.name} className={`group relative flex flex-col rounded-2xl border p-4 transition ${off ? 'border-dashed border-slate-300 bg-slate-50/60 dark:border-slate-700 dark:bg-slate-900/40' : 'border-slate-200 hover:-translate-y-0.5 hover:shadow-md dark:border-slate-700'}`}>
      <div className="flex items-start gap-3">
        <span className={off ? 'opacity-50 grayscale' : ''}><Logo name={tenant.name} /></span>
        <div className="min-w-0 flex-1">
          <p className="truncate font-semibold text-slate-900 dark:text-white">{tenant.name}</p>
          <p className="truncate text-xs text-slate-500"><Globe className="inline h-3 w-3" /> {hostOf(tenant.slug)}</p>
        </div>
        <span className="flex flex-col items-center gap-1 text-[10px] font-semibold uppercase tracking-wide text-slate-400">
          <ActiveSwitch tenant={tenant} manage={manage} open={open} />{t(off ? 'tenants.off' : 'tenants.active')}
        </span>
      </div>
      <div className="mt-3 flex flex-wrap gap-1.5"><CategoryBadge tenant={tenant} /><StateBadge tenant={tenant} /></div>
      {off && last && (
        <p className="mt-3 rounded-lg bg-rose-50 px-2.5 py-1.5 text-[11px] text-rose-700 dark:bg-rose-500/10 dark:text-rose-300">
          <Ban className="inline h-3 w-3" /> {t('tenants.deactivatedBy', { by: last.by, at: fmtDate(last.at) })} <b>{t(`tenants.reasons.${last.reason}`)}</b>
        </p>
      )}
      <div className="mt-auto pt-4">
        <div className="flex items-center gap-2 border-t border-slate-100 pt-3 dark:border-slate-800">
          <span className="text-xs text-slate-500">{t('tenants.added')} {fmtDate(tenant.createdAt)}</span><span className="flex-1" />
          <Actions tenant={tenant} manage={manage} open={open} />
        </div>
      </div>
    </article>
  )
}

function Rows({ tenants, manage, open }: Omit<Row, 'tenant'> & { tenants: Tenant[] }) {
  const { t } = useTranslation()
  return (
    <Table
      rows={tenants} rowKey={(x) => x.id} empty={t('tenants.noMatch')}
      columns={[
        { head: t('tenants.tenant'), cell: (x) => (
          <span className={`flex items-center gap-3 ${x.status === 'inactive' ? 'opacity-70' : ''}`}>
            <Logo name={x.name} size="h-9 w-9 text-xs" />
            <span className="min-w-0"><span className="block truncate font-medium text-slate-900 dark:text-white">{x.name}</span><span className="block text-xs text-slate-500">{hostOf(x.slug)}</span></span>
          </span>
        ) },
        { head: t('tenants.category'), cell: (x) => <CategoryBadge tenant={x} /> },
        { head: t('tenants.status'), cell: (x) => <StateBadge tenant={x} /> },
        { head: t('tenants.added'), cell: (x) => <span className="text-[13px]">{fmtDate(x.createdAt)}</span> },
        { head: t('tenants.active'), cell: (x) => <ActiveSwitch tenant={x} manage={manage} open={open} /> },
        { head: '', right: true, cell: (x) => <div className="flex justify-end"><Actions tenant={x} manage={manage} open={open} /></div> },
      ]}
    />
  )
}
