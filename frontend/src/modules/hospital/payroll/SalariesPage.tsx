import { Landmark, Wallet } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { fmtDate } from '../../../lib/date.ts'
import { inr } from '../../../lib/money.ts'
import { Button } from '../../../ui/Button.tsx'
import { Badge, Table } from '../../../ui/display.tsx'
import { Segmented } from '../../../ui/form.tsx'
import { Page } from '../../../ui/Page.tsx'
import { Failed, Loading, NoAccess } from '../../../ui/states.tsx'
import { CARD } from '../../../ui/styles.ts'
import { can, useHospital, useMe } from '../session.ts'
import { PayDialog } from './dialogs.tsx'
import { useSalaries, type Person } from './payroll.ts'

export default function SalariesPage() {
  const { t } = useTranslation()
  const me = useMe()
  const { name } = useHospital()
  const crumbs: [string, string?][] = [[name, '/'], [t('hshell.payroll'), '/payroll'], [t('hshell.salaries')]]
  if (!can(me, 'payroll:read')) return <Page title={t('hshell.salaries')} crumbs={crumbs}><div className={CARD}><NoAccess /></div></Page>
  return <Page title={t('hshell.salaries')} sub={t('payroll.salariesSub')} crumbs={crumbs}><List /></Page>
}

function List() {
  const { t } = useTranslation()
  const me = useMe()
  const q = useSalaries()
  const [show, setShow] = useState<'all' | 'missing'>('all')
  const [find, setFind] = useState('')
  const [dialog, setDialog] = useState<{ kind: 'salary' | 'details'; person: Person } | null>(null)
  if (!q.data) return <div className={CARD}>{q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />}</div>
  const people = q.data.people, missing = people.filter((p) => !p.salary)
  const needle = find.trim().toLowerCase()
  const list = (show === 'all' ? people : missing).filter((p) => !needle || `${p.name} ${p.code}`.toLowerCase().includes(needle))
  const edit = (p: Person) => can(me, 'payroll:process') && (p.userId !== me.user.id || me.user.admin)
  const amount = (p: Person, k: 'basic' | 'hra' | 'special') => (p.salary ? inr(p.salary[k]) : '—')
  return (
    <div className={`fade-in ${CARD}`}>
      <div className="flex flex-wrap items-center gap-3 border-b border-slate-100 px-4 py-3 dark:border-slate-800">
        <input type="search" className="field max-w-xs" aria-label={t('hr.search')} placeholder={t('hr.search')} maxLength={60} value={find} onChange={(e) => setFind(e.target.value)} />
        <Segmented label={t('hr.show')} value={show} onChange={setShow} options={[['all', t('hr.all'), people.length], ['missing', t('payroll.noSalary'), missing.length]]} />
      </div>
      <Table rows={list} rowKey={(p) => p.userId} minWidth="980px" empty={t('payroll.noMatch')} columns={[
        { head: t('hr.employee'), cell: (p) => <><span className="font-medium">{p.name}</span> {!p.employed && <Badge>{t('payroll.left')}</Badge>}<span className="block text-xs text-slate-500">{p.code} · {t(`staff.jobs.${p.jobType}`)}{p.lastDay && ` · ${t('payroll.until', { date: fmtDate(p.lastDay) })}`}</span></> },
        ...(['basic', 'hra', 'special'] as const).map((k) => ({ head: t(`payroll.${k}`), right: true, className: 'tabular-nums text-slate-500', cell: (p: Person) => amount(p, k) })),
        { head: t('payroll.gross'), right: true, className: 'tabular-nums font-semibold', cell: (p) => (p.salary ? inr(p.salary.basic + p.salary.hra + p.salary.special) : <Badge tone="amber">{t('payroll.noSalary')}</Badge>) },
        { head: t('payroll.covered'), cell: (p) => <span className="inline-flex gap-1">{p.salary?.pf && <Badge tone="sky">{t('payroll.short.pf')}</Badge>}{p.salary?.esi && <Badge tone="violet">{t('payroll.short.esi')}</Badge>}</span> },
        { head: t('payroll.bankCol'), cell: (p) => <span className="text-xs">{p.last4 ? `••${p.last4}` : <span className="text-amber-600">{t('payroll.noBank')}</span>}{!p.hasPan && <span className="block text-amber-600">{t('payroll.noPan')}</span>}</span> },
        { head: t('hr.actions'), right: true, className: 'pr-5', cell: (p) => edit(p) && <span className="inline-flex gap-2">
          <Button size="h-8 px-3" icon={Wallet} onClick={() => setDialog({ kind: 'salary', person: p })} aria-label={t('payroll.salaryOf', { name: p.name })}>{t('payroll.salary')}</Button>
          <Button size="h-8 px-3" icon={Landmark} onClick={() => setDialog({ kind: 'details', person: p })} aria-label={t('payroll.detailsOf', { name: p.name })}>{t('payroll.details')}</Button></span> },
      ]} />
      {dialog && <PayDialog person={dialog.person} kind={dialog.kind} onClose={() => setDialog(null)} />}
    </div>
  )
}
