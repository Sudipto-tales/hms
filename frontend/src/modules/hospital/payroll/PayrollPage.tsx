import { BadgeCheck, Banknote, CalendarX, CircleCheck, CircleMinus, Download, FileText, Hourglass, Info, Pencil, Play, Send, Settings2, TriangleAlert, Undo2, Wallet } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'
import { fmtDateTime } from '../../../lib/date.ts'
import { saveFile } from '../../../lib/download.ts'
import { inr, today } from '../../../lib/money.ts'
import { Button, IconButton } from '../../../ui/Button.tsx'
import { Badge, Note, Table, Tile } from '../../../ui/display.tsx'
import { Page } from '../../../ui/Page.tsx'
import { Failed, Loading, NoAccess } from '../../../ui/states.tsx'
import { CARD } from '../../../ui/styles.ts'
import { toast } from '../../../ui/toast.ts'
import { hospital } from '../api.ts'
import { NoteDialog } from '../hr/dialogs.tsx'
import { showMonth, useAct } from '../hr/hr.ts'
import { can, useHospital, useMe } from '../session.ts'
import { LopDialog, SlipDialog, StepDialog } from './dialogs.tsx'
import { STEPS, deductions, paidDays, sum, useMonth, type Line, type Month } from './payroll.ts'

type Dialog = { kind: 'process' | 'approve' | 'publish' | 'back' } | { kind: 'slip' | 'lop'; line: Line }
const money = 'tabular-nums'
const names = (list: { name: string }[]) => list.map((x) => x.name).join(', ')

/** demo renderPayroll */
export default function PayrollPage() {
  const { t } = useTranslation()
  const me = useMe()
  const go = useNavigate()
  const { name } = useHospital()
  const [month, setMonth] = useState('')
  const q = useMonth(month)
  const crumbs: [string, string?][] = [[name, '/'], [t('hshell.payroll')]]
  if (!can(me, 'payroll:read')) return <Page title={t('hshell.payroll')} crumbs={crumbs}><div className={CARD}><NoAccess /></div></Page>
  return (
    <Page title={t('hshell.payroll')} sub={t('payroll.sub')} crumbs={crumbs} actions={<>
      <Button icon={Wallet} onClick={() => void go('/salaries')}>{t('hshell.salaries')}</Button>
      <Button icon={Settings2} onClick={() => void go('/payroll/settings')}>{t('payroll.rates')}</Button></>}>
      {q.data ? <Run key={q.data.month} m={q.data} onMonth={setMonth} /> : <div className={CARD}>{q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />}</div>}
    </Page>
  )
}

function Run({ m, onMonth }: { m: Month; onMonth: (month: string) => void }) {
  const { t } = useTranslation()
  const me = useMe()
  const go = useNavigate()
  const { busy, act } = useAct()
  const [dialog, setDialog] = useState<Dialog | null>(null)
  const [find, setFind] = useState('')
  const close = () => setDialog(null)
  const { lines, status } = m
  const may = (perm: string) => can(me, perm) && m.everywhere.includes(perm)
  const open = [...new Set([...m.next, ...m.runs.map((r) => r.month), m.month])].sort().reverse()
  const net = sum(lines, (l) => l.net), step = STEPS.indexOf(status as (typeof STEPS)[number])
  const needle = find.trim().toLowerCase()
  const list = lines.filter((l) => !needle || `${l.name} ${l.code}`.toLowerCase().includes(needle))
  const unbanked = lines.filter((l) => !l.last4 && l.net > 0)
  const label = showMonth(m.month)
  const at = [null, m.processed, m.approved, m.published]
  const bank = () => act(async () => {
    saveFile(await hospital.file(`/payroll/${m.month}/bank`), `salaries-${m.month}.csv`)
    toast(t('payroll.bankReady'), t('payroll.bankReadyText'), 'teal', Download)
  }, t('payroll.bankFailed'))
  return (
    <div className="fade-in space-y-5">
      <div className={`${CARD} p-5`}>
        <div className="flex flex-wrap items-center gap-4">
          <div className="min-w-0 flex-1">
            <p className="text-[11px] font-semibold uppercase tracking-wider text-slate-400">{t('payroll.run')}</p>
            <h3 className="text-lg font-semibold">{label} · {t('payroll.people', { count: lines.length })}</h3>
            <p className="text-sm text-slate-500">{t(status === 'closed' ? 'payroll.closed' : 'payroll.runSub')}</p>
          </div>
          <select className="adm-select" aria-label={t('payroll.month')} value={m.month} onChange={(e) => onMonth(e.target.value)}>{open.map((x) => <option key={x} value={x}>{showMonth(x)}</option>)}</select>
          {status === 'draft' && may('payroll:process') && <Button kind="primary" icon={Play} disabled={lines.length === 0} onClick={() => setDialog({ kind: 'process' })}>{t('payroll.process')}</Button>}
          {status === 'processed' && (may('payroll:approve') && (!m.sameBy || me.user.admin)
            ? <Button kind="primary" icon={BadgeCheck} onClick={() => setDialog({ kind: 'approve' })}>{t('payroll.approve')}</Button>
            : <Badge tone="amber" icon={Hourglass}>{t(may('payroll:approve') ? 'payroll.otherApproves' : 'payroll.waiting')}</Badge>)}
          {status === 'approved' && may('payslip:publish') && <Button kind="primary" icon={Send} onClick={() => setDialog({ kind: 'publish' })}>{t('payroll.publish')}</Button>}
          {status === 'published' && <Badge tone="emerald" icon={CircleCheck}>{t('payroll.isPublished')}</Badge>}
          {(status === 'processed' || status === 'approved') && may('payroll:process') && <Button icon={Undo2} onClick={() => setDialog({ kind: 'back' })}>{t('payroll.back')}</Button>}
          {(status === 'approved' || status === 'published') && may('payroll:process') && <Button icon={Download} disabled={busy} onClick={() => void bank()}>{t('payroll.bank')}</Button>}
        </div>
        {step >= 0 && <ol className="mt-5 grid grid-cols-4 gap-2">{STEPS.map((k, i) => (
          <li key={k} aria-current={i === step ? 'step' : undefined}>
            <div className={`h-1.5 rounded-full ${i <= step ? 'bg-teal-600' : 'bg-slate-200 dark:bg-slate-700'}`} />
            <p className={`mt-1.5 text-xs ${i <= step ? 'font-semibold text-teal-700 dark:text-teal-300' : 'text-slate-400'}`}>{t(`payroll.steps.${k}`)}</p>
            {at[i] && <p className="text-[11px] text-slate-500">{at[i].by} · {fmtDateTime(at[i].at)}</p>}
          </li>))}</ol>}
      </div>

      {!m.reviewedBy && <Note tone="amber" icon={TriangleAlert}>{t('payroll.notReviewed')}</Note>}
      {status === 'draft' && m.month === today().slice(0, 7) && <Note icon={Info}>{t('payroll.notOver')}</Note>}
      {status === 'draft' && !m.attendance && <Note icon={Info}>{t('payroll.noAttendance')}</Note>}
      {(['no_salary', 'no_last_day'] as const).map((why) => {
        const who = m.skipped.filter((x) => x.why === why)
        return who.length > 0 && <Note key={why} tone="amber" icon={TriangleAlert}>{t(`payroll.skip.${why}`, { names: names(who) })} <button type="button" className="font-semibold underline" onClick={() => void go('/salaries')}>{t('payroll.openSalaries')}</button></Note>
      })}
      {unbanked.length > 0 && <Note tone="amber" icon={TriangleAlert}>{t('payroll.unbanked', { names: names(unbanked) })}</Note>}

      <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
        <Tile icon={Wallet} tone="sky" label={t('payroll.tiles.gross')} value={inr(sum(lines, (l) => l.gross))} />
        <Tile icon={CircleMinus} tone="rose" label={t('payroll.tiles.cuts')} value={inr(sum(lines, (l) => l.lop + deductions(l)))} />
        <Tile icon={Banknote} tone="emerald" label={t('payroll.tiles.net')} value={inr(net)} />
        <Tile icon={CalendarX} tone="amber" label={t('payroll.tiles.lop')} value={lines.filter((l) => l.lopHalves > 0).length} />
      </div>
      <div className={CARD}>
        <div className="flex flex-wrap items-center gap-3 border-b border-slate-100 px-4 py-3 dark:border-slate-800">
          <input type="search" className="field max-w-xs" aria-label={t('hr.search')} placeholder={t('hr.search')} maxLength={60} value={find} onChange={(e) => setFind(e.target.value)} />
          <span className="flex-1" />
          <span className="text-xs text-slate-500">{t('payroll.employerTotal', { pf: inr(sum(lines, (l) => l.employerPf)), esi: inr(sum(lines, (l) => l.employerEsi)) })}</span>
        </div>
        <Table rows={list} rowKey={(l) => l.userId} minWidth="1040px" empty={t(needle ? 'payroll.noMatch' : 'payroll.nobody')} columns={[
          { head: t('hr.employee'), cell: (l) => <><span className="font-medium">{l.name}</span><span className="block text-xs text-slate-500">{l.code} · {t(`staff.jobs.${l.jobType}`)}</span></> },
          { head: t('payroll.days'), cell: (l) => <span className="inline-flex items-center gap-1"><span className={money}>{paidDays(l)}/{l.days}</span>{l.reason && <span title={l.reason}><Badge>{t('payroll.byHR')}</Badge></span>}
            {status === 'draft' && can(me, 'payroll:process') && (l.userId !== me.user.id || me.user.admin) && <IconButton icon={Pencil} label={t('payroll.lopOf', { name: l.name })} onClick={() => setDialog({ kind: 'lop', line: l })} />}</span> },
          { head: t('payroll.gross'), right: true, className: money, cell: (l) => inr(l.gross) },
          { head: t('payroll.lopShort'), right: true, className: money, cell: (l) => (l.lop ? <span className="text-rose-600">−{inr(l.lop)}</span> : '—') },
          ...(['pf', 'esi', 'pt', 'tds'] as const).map((k) => ({ head: t(`payroll.short.${k}`), right: true, className: `${money} text-slate-500`, cell: (l: Line) => (l[k] ? inr(l[k]) : '—') })),
          { head: t('payroll.net'), right: true, className: `${money} font-semibold`, cell: (l) => inr(l.net) },
          { head: t('hr.actions'), right: true, className: 'pr-5', cell: (l) => <IconButton icon={FileText} label={t('payroll.slipOf', { name: l.name })} onClick={() => setDialog({ kind: 'slip', line: l })} /> },
        ]} />
      </div>

      {dialog?.kind === 'slip' && <SlipDialog slip={dialog.line} month={m.month} onClose={close} />}
      {dialog?.kind === 'lop' && <LopDialog line={dialog.line} month={m.month} onClose={close} />}
      {dialog?.kind === 'process' && <StepDialog title={t('payroll.processTitle', { month: label })} ok={t('payroll.process')} done={t('payroll.processed')} icon={Play} tone="teal"
        path={`/payroll/${m.month}/process`} body={{ people: lines.length, net }} onClose={close}>
        <p>{t('payroll.processText', { people: t('payroll.people', { count: lines.length }), net: inr(net) })}</p>
        {m.skipped.length > 0 && <p className="text-amber-700 dark:text-amber-300">{t('payroll.processSkips', { names: names(m.skipped) })}</p>}</StepDialog>}
      {dialog?.kind === 'approve' && <StepDialog title={t('payroll.approveTitle', { month: label })} ok={t('payroll.approve')} done={t('payroll.approved')} icon={BadgeCheck} tone="emerald" path={`/payroll/${m.month}/approve`} onClose={close}>
        <p>{t('payroll.approveText', { people: t('payroll.people', { count: lines.length }), net: inr(net) })}</p></StepDialog>}
      {dialog?.kind === 'publish' && <StepDialog title={t('payroll.publishTitle')} ok={t('payroll.publish')} done={t('payroll.published')} icon={Send} tone="teal" path={`/payroll/${m.month}/publish`} onClose={close}>
        <p>{t('payroll.publishText')}</p></StepDialog>}
      {dialog?.kind === 'back' && <NoteDialog title={t('payroll.backTitle', { month: label })} text={t('payroll.backText')} label={t('payroll.reason')} ok={t('payroll.back')} done={t('payroll.sentBack')} danger required
        path={`/payroll/${m.month}/back`} body={(reason) => ({ reason })} onClose={close} />}
    </div>
  )
}
