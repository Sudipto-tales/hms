import { CircleX, FileBadge, Landmark, Printer, Wallet, CalendarX, type LucideIcon } from 'lucide-react'
import { useRef, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { fmtDate } from '../../../lib/date.ts'
import { inr, rupeesOf, today } from '../../../lib/money.ts'
import { printSheet } from '../../../lib/print.ts'
import { Button } from '../../../ui/Button.tsx'
import { Note } from '../../../ui/display.tsx'
import { Field, Select, Switch } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { Failed, Loading } from '../../../ui/states.tsx'
import type { Tone } from '../../../ui/styles.ts'
import { hospital } from '../api.ts'
import { DOUBLE_CLICK, showMonth, useSave } from '../hr/hr.ts'
import { firstMonth, startMonths, useSalary, wholeRupees, type Detail, type Line, type Person, type Slip } from './payroll.ts'
import { SlipSheet } from './Slip.tsx'

type Close = { onClose: () => void }
const grid = 'grid gap-4 sm:grid-cols-2'
const Problem = ({ text }: { text: string }) => (text ? <div className="mt-4"><Note tone="rose" icon={CircleX}>{text}</Note></div> : null)

export function SlipDialog({ slip, month, onClose }: Close & { slip: Slip; month: string }) {
  const { t } = useTranslation()
  const sheet = useRef<HTMLDivElement>(null)
  return (
    <Modal title={t('payroll.slip')} sub={`${slip.name} · ${showMonth(month)}`} icon={FileBadge} tone="sky" size="max-w-xl" onClose={onClose}
      foot={<Button icon={Printer} onClick={() => printSheet(sheet.current, 'A4')}>{t('payroll.print')}</Button>}>
      <div ref={sheet}><SlipSheet slip={slip} month={month} /></div>
    </Modal>
  )
}

/** One step of the run, with what it does. */
export function StepDialog({ title, ok, done, icon, tone, path, body, children, onClose }: Close & {
  title: string; ok: string; done: string; icon: LucideIcon; tone: Tone; path: string; body?: unknown; children: ReactNode
}) {
  const { submit, save } = useSave(onClose)
  const send = () => save(async () => {
    const held = new Promise((r) => setTimeout(r, DOUBLE_CLICK))
    // A refusal brings new figures in: the second click of a pair must not accept them unread.
    await hospital.post(path, body).catch(async (e: unknown) => { await held; throw e })
    return [done]
  }, icon, tone)
  return (
    <Modal title={title} icon={icon} tone={tone} ok={ok} submit={submit} onClose={onClose} onSubmit={send}>
      <div className="space-y-2 text-sm text-slate-600 dark:text-slate-300">{children}</div>
      <Problem text={submit.error || submit.fields.net || ''} />
    </Modal>
  )
}

/** HR's own count of unpaid days, instead of attendance's. */
export function LopDialog({ line, month, onClose }: Close & { line: Line; month: string }) {
  const { t } = useTranslation()
  const { submit, save } = useSave(onClose)
  const [days, setDays] = useState(String(line.lopHalves / 2))
  const [reason, setReason] = useState(line.reason)
  const put = (halves: number | null) => save(async () => {
    await hospital.put('/payroll/lop', { month, userId: line.userId, halves, reason: halves === null ? '' : reason.trim() })
    return [t('payroll.lopSaved'), line.name]
  }, CalendarX, 'amber')
  const send = () => {
    const bad: Record<string, string> = {}, halves = Number(days) * 2
    if (!days.trim() || !Number.isInteger(halves) || halves < 0 || halves > line.days * 2) bad.halves = t('payroll.err.halves', { n: line.days })
    if (reason.trim().length < 3) bad.reason = t('payroll.err.reason')
    if (Object.keys(bad).length) return submit.fail(bad)
    put(halves)
  }
  return (
    <Modal title={t('payroll.lopTitle', { name: line.name })} sub={showMonth(month)} icon={CalendarX} tone="amber" submit={submit} onSubmit={send} onClose={onClose}>
      <p className="mb-4 text-sm text-slate-600 dark:text-slate-300">{t('payroll.lopCounted', { n: line.countedHalves / 2, absent: line.absentHalves / 2 })}</p>
      <div className={grid}>
        <Field label={t('payroll.unpaid')} required inputMode="decimal" value={days} onChange={(e) => setDays(e.target.value)} error={submit.fields.halves} hint={t('payroll.halfHint')} />
        <Field label={t('payroll.reason')} required maxLength={200} value={reason} onChange={(e) => setReason(e.target.value)} error={submit.fields.reason} />
      </div>
      {line.reason && <div className="mt-4"><Button disabled={submit.busy} onClick={() => put(null)}>{t('payroll.lopReset')}</Button></div>}
      <Problem text={submit.error} />
    </Modal>
  )
}

/** Opens once the person's pay is loaded, so the fields start with it. */
export function PayDialog({ person, kind, onClose }: Close & { person: Person; kind: 'salary' | 'details' }) {
  const q = useSalary(person.userId)
  if (!q.data) return <Modal title={person.name} icon={Wallet} onClose={onClose} foot={false}>{q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />}</Modal>
  const Body = kind === 'salary' ? SalaryForm : DetailsForm
  return <Body id={person.userId} d={q.data} onClose={onClose} />
}

function SalaryForm({ id, d, onClose }: Close & { id: string; d: Detail }) {
  const { t } = useTranslation()
  const { submit, save } = useSave(onClose)
  const now = today().slice(0, 7), last = d.history[0]
  const [f, setF] = useState({ from: firstMonth(now, d), basic: last ? rupeesOf(last.basic) : '', hra: last ? rupeesOf(last.hra) : '', special: last ? rupeesOf(last.special) : '', pf: last?.pf ?? true, esi: last?.esi ?? true })
  const set = (k: 'from' | 'basic' | 'hra' | 'special') => (e: { target: { value: string } }) => setF({ ...f, [k]: e.target.value })
  const basic = wholeRupees(f.basic), hra = wholeRupees(f.hra), special = wholeRupees(f.special), gross = basic + hra + special
  const send = () => {
    const bad: Record<string, string> = {}
    if (!(basic > 0)) bad.basic = t('payroll.err.basic')
    if (Number.isNaN(hra)) bad.hra = t('payroll.err.rupees')
    if (Number.isNaN(special)) bad.special = t('payroll.err.rupees')
    if (Object.keys(bad).length) return submit.fail(bad)
    save(async () => { await hospital.put(`/salaries/${id}`, { ...f, basic, hra, special }); return [t('payroll.salarySaved'), t('payroll.fromMonth', { name: d.name, month: showMonth(f.from) })] }, Wallet, 'emerald')
  }
  return (
    <Modal title={t('payroll.salaryOf', { name: d.name })} sub={d.code} icon={Wallet} tone="emerald" submit={submit} onSubmit={send} onClose={onClose}>
      <div className={grid}>
        <Select label={t('payroll.from')} full value={f.from} onChange={set('from')} error={submit.fields.from} hint={t('payroll.fromHint')} options={startMonths(now, d.from).map((m) => [m, showMonth(m)])} />
        <Field label={t('payroll.basicRs')} required inputMode="numeric" value={f.basic} onChange={set('basic')} error={submit.fields.basic} hint={t('payroll.basicHint')} />
        <Field label={t('payroll.hraRs')} inputMode="numeric" value={f.hra} onChange={set('hra')} error={submit.fields.hra} />
        <Field label={t('payroll.specialRs')} inputMode="numeric" value={f.special} onChange={set('special')} error={submit.fields.special} />
        <p className="self-end pb-2 text-sm">{t('payroll.gross')}: <b className="tabular-nums">{Number.isNaN(gross) ? '—' : inr(gross)}</b></p>
      </div>
      <div className="mt-4 space-y-3">
        {(['pf', 'esi'] as const).map((k) => <div key={k} className="flex items-center justify-between gap-3 text-sm"><span>{t(`payroll.${k}On`)}</span><Switch on={f[k]} onChange={(on) => setF({ ...f, [k]: on })} label={t(`payroll.${k}On`)} /></div>)}
      </div>
      {d.history.length > 0 && <div className="mt-5 border-t border-slate-100 pt-4 dark:border-slate-800"><p className="mb-2 text-xs font-semibold uppercase text-slate-400">{t('payroll.history')}</p>
        <ul className="space-y-1 text-sm">{d.history.map((h) => <li key={h.from} className="flex justify-between"><span>{showMonth(h.from)}</span><span className="tabular-nums">{inr(h.basic + h.hra + h.special)}</span></li>)}</ul></div>}
      <Problem text={submit.error} />
    </Modal>
  )
}

function DetailsForm({ id, d, onClose }: Close & { id: string; d: Detail }) {
  const { t } = useTranslation()
  const { submit, save } = useSave(onClose)
  const p = d.profile
  const [f, setF] = useState({ pan: p.pan, uan: p.uan, esiNo: p.esiNo, bankName: p.bankName, ifsc: p.ifsc, account: '', again: '', lastDay: p.lastDay, openingGross: p.openingGross ? rupeesOf(p.openingGross) : '', openingTds: p.openingTds ? rupeesOf(p.openingTds) : '' })
  const on = (k: keyof typeof f) => ({ value: f[k], onChange: (e: { target: { value: string } }) => setF({ ...f, [k]: e.target.value }), error: submit.fields[k] })
  const digits = (s: string) => s.replace(/\s/g, '')
  const send = () => {
    const bad: Record<string, string> = {}
    const gross = wholeRupees(f.openingGross), tds = wholeRupees(f.openingTds), bank = !!(f.bankName.trim() || f.ifsc.trim() || f.account.trim())
    if (f.pan.trim() && !/^[A-Z]{5}\d{4}[A-Z]$/i.test(f.pan.trim())) bad.pan = t('payroll.err.pan')
    if (f.uan.trim() && !/^\d{12}$/.test(digits(f.uan))) bad.uan = t('payroll.err.uan')
    if (f.esiNo.trim() && !/^\d{10}$/.test(digits(f.esiNo))) bad.esiNo = t('payroll.err.esiNo')
    if (bank && !f.bankName.trim()) bad.bankName = t('payroll.err.bankName')
    if (bank && !/^[A-Z]{4}0[A-Z0-9]{6}$/i.test(f.ifsc.trim())) bad.ifsc = t('payroll.err.ifsc')
    if (f.account.trim() ? !/^\d{9,18}$/.test(digits(f.account)) : bank && !p.last4) bad.account = t('payroll.err.account')
    if (!bad.account && digits(f.account) !== digits(f.again)) bad.again = t('payroll.err.again')
    if (Number.isNaN(gross)) bad.openingGross = t('payroll.err.rupees')
    if (Number.isNaN(tds)) bad.openingTds = t('payroll.err.rupees')
    else if (tds > gross) bad.openingTds = t('payroll.err.tds')
    if (Object.keys(bad).length) return submit.fail(bad)
    const { again: _, ...rest } = f
    save(async () => { await hospital.put(`/salaries/${id}/profile`, { ...rest, openingGross: gross, openingTds: tds }); return [t('payroll.detailsSaved'), d.name] }, Landmark, 'sky')
  }
  return (
    <Modal title={t('payroll.detailsOf', { name: d.name })} sub={d.joined ? t('payroll.joined', { date: fmtDate(d.joined) }) : d.code} icon={Landmark} tone="sky" size="max-w-2xl" submit={submit} onSubmit={send} onClose={onClose}>
      <div className={grid}>
        <Field label={t('payroll.pan')} mono maxLength={10} autoComplete="off" {...on('pan')} />
        <Field label={t('payroll.uan')} mono inputMode="numeric" maxLength={16} autoComplete="off" {...on('uan')} />
        <Field label={t('payroll.esiNo')} mono inputMode="numeric" maxLength={14} autoComplete="off" {...on('esiNo')} />
        <Field label={t('payroll.lastDay')} type="date" hint={t('payroll.lastDayHint')} {...on('lastDay')} />
        <Field label={t('payroll.bankName')} maxLength={100} {...on('bankName')} />
        <Field label={t('payroll.ifsc')} mono maxLength={11} autoComplete="off" {...on('ifsc')} />
        <Field label={t('payroll.account')} mono inputMode="numeric" maxLength={22} autoComplete="off" hint={p.last4 ? t('payroll.accountKeep', { last4: p.last4 }) : undefined} {...on('account')} />
        <Field label={t('payroll.again')} mono inputMode="numeric" maxLength={22} autoComplete="off" onPaste={(e) => e.preventDefault()} {...on('again')} />
        <Field label={t('payroll.openingGross')} inputMode="numeric" hint={t('payroll.openingHint', { from: d.year, to: String(d.year + 1).slice(2) })} {...on('openingGross')} />
        <Field label={t('payroll.openingTds')} inputMode="numeric" {...on('openingTds')} />
      </div>
      <Problem text={submit.error} />
    </Modal>
  )
}
