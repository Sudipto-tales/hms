import { Check, Download, Inbox, Settings2, Smartphone, UserCheck, X } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { saveFile } from '../../../lib/download.ts'
import { today } from '../../../lib/money.ts'
import { Button } from '../../../ui/Button.tsx'
import { Badge, Table } from '../../../ui/display.tsx'
import { Segmented } from '../../../ui/form.tsx'
import { Page } from '../../../ui/Page.tsx'
import { Empty, Failed, Loading, NoAccess } from '../../../ui/states.tsx'
import { BAR, CARD } from '../../../ui/styles.ts'
import { toast } from '../../../ui/toast.ts'
import { hospital } from '../api.ts'
import { can, useHospital, useMe } from '../session.ts'
import { FixDialog, MarkDialog, NoteDialog, RulesDialog } from './dialogs.tsx'
import { DAY_TONE, showDay, useAct, useCorrections, useRegister, type Correction, type DayStatus, type Row } from './hr.ts'

const TILES: DayStatus[] = ['present', 'late', 'half', 'leave', 'absent']
type Dialog = { kind: 'fix'; row: Row } | { kind: 'mark' } | { kind: 'rules' } | { kind: 'reject'; c: Correction }

/** demo renderAttendance */
export default function AttendancePage() {
  const { t } = useTranslation()
  const me = useMe()
  const { name } = useHospital()
  const crumbs: [string, string?][] = [[name, '/'], [t('hshell.attendance')]]
  if (!can(me, 'attendance:read')) return <Page title={t('hshell.attendance')} crumbs={crumbs}><div className={CARD}><NoAccess /></div></Page>
  return <Page title={t('hshell.attendance')} sub={t('hr.attendanceSub')} crumbs={crumbs}><Loaded /></Page>
}

function Loaded() {
  const { t } = useTranslation()
  const me = useMe()
  const may = { mark: can(me, 'attendance:record'), fix: can(me, 'attendance:approve') }
  const [tab, setTab] = useState<'register' | 'corrections'>('register')
  const [day, setDay] = useState(today)
  const [dialog, setDialog] = useState<Dialog | null>(null)
  const { busy, act } = useAct()
  const corrections = useCorrections(may.fix)
  const register = useRegister(day)
  const rows = register.data?.rows ?? []
  const waiting = corrections.data?.corrections.filter((c) => c.status === 'pending').length
  const close = () => setDialog(null)
  const download = () => act(async () => {
    saveFile(await hospital.file(`/attendance/export?month=${day.slice(0, 7)}`), `attendance-${day.slice(0, 7)}.csv`)
    toast(t('hr.exported'), '', 'teal', Download)
  }, t('hr.exportFailed'))
  return (
    <div className="fade-in space-y-5">
      <div className="flex flex-wrap items-center gap-2">
        {may.fix && <Segmented label={t('hr.show')} value={tab} onChange={setTab} options={[['register', t('hr.register')], ['corrections', t('hr.corrections'), waiting]]} />}
        <span className="flex-1" />
        <Button icon={Settings2} onClick={() => setDialog({ kind: 'rules' })}>{t('hr.rules')}</Button>
        <Button icon={Download} disabled={busy || !day} onClick={() => void download()}>{t('hr.export')}</Button>
        {may.mark && <Button kind="primary" icon={UserCheck} disabled={!register.data} onClick={() => setDialog({ kind: 'mark' })}>{t('hr.mark')}</Button>}
      </div>
      {tab === 'register' ? <Register day={day} setDay={setDay} query={register} onFix={may.fix ? (row) => setDialog({ kind: 'fix', row }) : undefined} /> : <Corrections onReject={(c) => setDialog({ kind: 'reject', c })} />}
      {dialog?.kind === 'fix' && <FixDialog row={dialog.row} onClose={close} />}
      {dialog?.kind === 'mark' && <MarkDialog day={day} rows={rows.filter((r) => !r.in && !r.mark && (r.status === 'absent' || r.status === 'waiting'))} onClose={close} />}
      {dialog?.kind === 'rules' && <RulesDialog onClose={close} />}
      {dialog?.kind === 'reject' && <NoteDialog title={t('hr.rejectTitle', { name: dialog.c.name })} label={t('hr.noteFor')} ok={t('hr.reject')} done={t('hr.rejected')} danger
        path={`/attendance/corrections/${dialog.c.id}/decide`} body={(note) => ({ approve: false, note })} onClose={close} />}
    </div>
  )
}

function Register({ day, setDay, query, onFix }: { day: string; setDay: (d: string) => void; query: ReturnType<typeof useRegister>; onFix?: (r: Row) => void }) {
  const { t } = useTranslation()
  const [status, setStatus] = useState<DayStatus | ''>('')
  const [q, setQ] = useState('')
  const rows = query.data?.rows ?? []
  const n = (s: DayStatus) => rows.filter((r) => r.status === s).length
  const needle = q.trim().toLowerCase()
  const list = rows.filter((r) => (!status || r.status === status) && (!needle || `${r.name} ${r.code}`.toLowerCase().includes(needle)))
  return (
    <>
      <div className="grid grid-cols-2 gap-3 sm:grid-cols-5">
        {TILES.map((s) => (
          <button key={s} type="button" aria-pressed={status === s} onClick={() => setStatus(status === s ? '' : s)} className={`${CARD} p-4 text-left transition hover:-translate-y-0.5 ${status === s ? 'ring-2 ring-teal-500' : ''}`}>
            <p className="text-2xl font-bold tabular-nums">{n(s)}</p><p className="text-xs text-slate-500">{t(`hr.day.${s}`)}</p>
            <div className={`mt-2 h-1 rounded-full ${BAR[DAY_TONE[s]]}`} style={{ width: `${Math.max(8, rows.length ? (n(s) / rows.length) * 100 : 0)}%` }} />
          </button>
        ))}
      </div>
      <div className={CARD}>
        <div className="flex flex-wrap items-center gap-3 border-b border-slate-100 px-4 py-3 dark:border-slate-800">
          <input type="date" className="adm-select" aria-label={t('hr.date')} value={day} max={today()} onChange={(e) => { if (e.target.value) setDay(e.target.value) }} />
          <input type="search" className="field max-w-xs" aria-label={t('hr.search')} placeholder={t('hr.search')} maxLength={60} value={q} onChange={(e) => setQ(e.target.value)} />
        </div>
        {!query.data ? query.isError ? <Failed onRetry={() => void query.refetch()} /> : <Loading /> : (
          <Table rows={list} rowKey={(r) => r.userId} minWidth="860px" empty={t('hr.nobody')} columns={[
            { head: t('hr.employee'), cell: (r) => <><span className="font-medium">{r.name}</span><span className="block text-xs text-slate-500">{r.code} · {t(`staff.jobs.${r.jobType}`)}</span></> },
            { head: t('hr.shift'), cell: (r) => (r.shift ? `${r.shift.name} · ${r.shift.starts}–${r.shift.ends}` : '—') },
            { head: t('hr.in'), cell: (r) => <span className={`font-mono ${r.status === 'late' ? 'text-amber-600' : ''}`}>{r.in || '—'}</span> },
            { head: t('hr.out'), cell: (r) => (r.out ? <span className="font-mono">{r.out}</span> : r.noOut ? <span className="text-xs text-amber-600">{t('hr.noOut')}</span> : r.in ? <span className="text-xs text-slate-400">{t('hr.onDuty')}</span> : '—') },
            { head: t('hr.source'), cell: (r) => r.in && <span className="inline-flex items-center gap-1 text-xs text-slate-500">{r.source === 'app' ? <Smartphone className="h-3.5 w-3.5" /> : <UserCheck className="h-3.5 w-3.5" />}{t(r.source === 'app' ? 'hr.viaApp' : 'hr.viaOffice')}</span> },
            { head: t('hr.statusLabel'), cell: (r) => <span className="inline-flex flex-wrap gap-1">{r.status ? <Badge tone={DAY_TONE[r.status]}>{r.status === 'leave' && r.leave ? t('hr.onLeave', { type: r.leave }) : t(`hr.day.${r.status}`)}</Badge> : '—'}{r.corrected && <Badge>{t('hr.corrected')}</Badge>}</span> },
            { head: t('hr.actions'), right: true, className: 'pr-5', cell: (r) => onFix && <Button size="h-8 px-3" onClick={() => onFix(r)} aria-label={t('hr.correctOf', { name: r.name })}>{t('hr.correct')}</Button> },
          ]} />
        )}
        <p className="border-t border-slate-100 px-5 py-3 text-xs text-slate-500 dark:border-slate-800">{t('hr.registerFoot')}</p>
      </div>
    </>
  )
}

const times = (a: string, b: string) => (a || b ? `${a || '—'} – ${b || '—'}` : '—')

function Corrections({ onReject }: { onReject: (c: Correction) => void }) {
  const { t } = useTranslation()
  const { busy, act } = useAct()
  const q = useCorrections(true)
  if (!q.data) return <div className={CARD}>{q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />}</div>
  const list = q.data.corrections
  if (!list.length) return <div className={CARD}><Empty icon={Inbox} title={t('hr.noCorrections')} text={t('hr.noCorrectionsText')} /></div>
  const approve = (c: Correction) => act(async () => {
    await hospital.post(`/attendance/corrections/${c.id}/decide`, { approve: true, note: '' })
    toast(t('hr.approved'), c.name, 'emerald', Check)
  }, t('hr.notSaved'))
  return (
    <div className={CARD}>
      <ul className="divide-y divide-slate-100 dark:divide-slate-800">
        {list.map((c) => (
          <li key={c.id} className="flex flex-wrap items-center gap-4 px-5 py-4">
            <div className="min-w-[220px] flex-1 text-sm">
              <p className="font-medium">{c.name} <span className="font-normal text-slate-500">· {showDay(c.day)}</span></p>
              <p className="text-xs text-slate-500">{t('hr.change', { was: times(c.wasIn, c.wasOut), now: times(c.in, c.out) })}</p>
              <p className="text-xs text-slate-500">{c.reason}</p>
            </div>
            {c.status === 'pending' ? <div className="flex gap-2">
              <Button size="h-8 px-3" icon={X} disabled={busy} onClick={() => onReject(c)} aria-label={t('hr.rejectOf', { name: c.name })}>{t('hr.reject')}</Button>
              <Button kind="primary" size="h-8 px-3" icon={Check} disabled={busy} onClick={() => void approve(c)} aria-label={t('hr.approveOf', { name: c.name })}>{t('hr.approve')}</Button>
            </div> : <Badge>{t(`hr.status.${c.status}`)}</Badge>}
          </li>
        ))}
      </ul>
    </div>
  )
}
