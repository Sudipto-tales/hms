import { useQueryClient } from '@tanstack/react-query'
import { Ban, CircleX, FileText, Plus, Receipt, Save, Star, Trash2, TriangleAlert } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useNavigate, useParams } from 'react-router'
import { fmtDate } from '../../../lib/date.ts'
import { inr, rupeesOf, toPaise } from '../../../lib/money.ts'
import { Button, IconButton } from '../../../ui/Button.tsx'
import { Badge, CardHead, Note } from '../../../ui/display.tsx'
import { Field, Select, Switch } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { Page } from '../../../ui/Page.tsx'
import { Failed, Loading, NoAccess } from '../../../ui/states.tsx'
import { CARD } from '../../../ui/styles.ts'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { hospital } from '../api.ts'
import { can, useHospital, useMe } from '../session.ts'
import { BillView } from './BillingPage.tsx'
import { CHOICE_GROUPS, compute, usePatientBills, useServices, type Charge, type Choices, type PatientBills, type Template } from './billing.ts'
import { BillSheet, type Shown } from './templates.tsx'

/** Doc i17 bill builder: step 1 tick the charges, step 2 choose what prints, live preview. No demo screen: built from the kit. */
export default function BuilderPage() {
  const { t } = useTranslation()
  const { id = '' } = useParams()
  const me = useMe()
  const { name } = useHospital()
  const q = usePatientBills(id)
  const crumbs: [string, string?][] = [[name, '/'], [t('hshell.billing'), '/billing'], [q.data?.patient.name ?? t('bills.builder')]]
  if (!can(me, 'invoice:create')) return <Page title={t('bills.builder')} crumbs={crumbs}><div className={CARD}><NoAccess /></div></Page>
  return (
    <Page title={t('bills.builder')} sub={q.data ? `${q.data.patient.name} · ${q.data.patient.mrn}` : undefined} crumbs={crumbs}>
      {!q.data ? <div className={CARD}>{q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />}</div> : <Builder d={q.data} />}
    </Page>
  )
}

function Builder({ d }: { d: PatientBills }) {
  const { t } = useTranslation()
  const me = useMe()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const submit = useSubmit()
  const { name } = useHospital()
  const branch = me.branch
  const open = d.charges.filter((c) => c.status === 'unbilled' && c.branchId === branch)
  const [key, setKey] = useState(() => crypto.randomUUID())
  const [opened] = useState(() => new Date().toISOString())
  const [ticked, setTicked] = useState<Set<string>>(() => new Set(open.map((c) => c.id)))
  const [off, setOff] = useState<Record<string, string>>({})
  const [note, setNote] = useState('')
  const [choices, setChoices] = useState<Choices>({ ...d.defaults.choices, diagnosis: false })
  const [template, setTemplate] = useState<Template>(d.defaults.template)
  const [dialog, setDialog] = useState<{ kind: 'add' } | { kind: 'cancel'; c: Charge } | { kind: 'view'; id: string } | { kind: 'preset' } | null>(null)
  const picked = open.filter((c) => ticked.has(c.id))
  const discount = (c: Charge) => (off[c.id] ? toPaise(off[c.id]) : 0)
  const tot = compute(picked.map((c) => ({ ...c, discountPaise: Number.isNaN(discount(c)) ? 0 : discount(c) })), d.rounding !== 'none')
  const left = open.filter((c) => !ticked.has(c.id)).reduce((s, c) => s + c.qty * c.ratePaise, 0)
  const dx = [...new Set(picked.map((c) => (c.visitId ? d.diagnoses[c.visitId] : '')).filter(Boolean))].join('; ')
  const refresh = () => qc.invalidateQueries({ queryKey: ['bills'] })

  const preview: Shown = {
    number: t('bills.previewNo'), title: tot.title, subtotalPaise: tot.subtotal, discountPaise: tot.discount, taxPaise: tot.tax, cgstPaise: tot.cgst, sgstPaise: tot.sgst, igstPaise: 0,
    roundPaise: tot.round, totalPaise: tot.total, status: 'due', paidPaise: 0, refundedPaise: 0, duePaise: tot.total, discountNote: note, choices, template, diagnosis: choices.diagnosis ? dx : '', createdAt: opened,
    header: { hospital: { name, legalName: '', address: '', phone: '', email: '', gstin: '', regNo: '' }, branch: me.branches?.find((b) => b.id === branch)?.name ?? '',
      patient: { name: d.patient.name, mrn: d.patient.mrn, age: d.patient.age, sex: d.patient.sex, phone: '', address: '' } },
    lines: picked.map((c, i) => ({ chargeId: c.id, description: c.description, code: c.code, qty: c.qty, ratePaise: c.ratePaise, discountPaise: tot.lines[i] ? c.qty * c.ratePaise - tot.lines[i].amountPaise : 0,
      exempt: c.exempt, taxBp: c.taxBp, taxPaise: tot.lines[i]?.taxPaise ?? 0, amountPaise: tot.lines[i]?.amountPaise ?? 0, day: fmtDate(c.visitAt.slice(0, 10)), department: c.department, doctor: c.doctor })),
  }

  const issue = () => {
    const bad: Record<string, string> = {}
    if (!picked.length) bad.charges = t('bills.err.none')
    picked.forEach((c) => {
      const p = discount(c)
      if (Number.isNaN(p) || p < 0) bad[`off.${c.id}`] = t('bills.err.amount')
      else if (p > c.qty * c.ratePaise) bad[`off.${c.id}`] = t('bills.err.tooMuch')
    })
    if (tot.discount > 0 && !note.trim()) bad.discountNote = t('bills.err.why')
    if (Object.keys(bad).length) return submit.fail(bad)
    void submit.run(async () => {
      const r = await hospital.post<{ id: string; number: string }>('/bills', { key, patientId: d.patient.id, discountNote: note.trim(), choices, template,
        charges: picked.map((c) => ({ id: c.id, discountPaise: discount(c) || 0 })) })
      toast(t('bills.issuedToast', { number: r.number }), inr(tot.total), 'emerald', Receipt)
      setKey(crypto.randomUUID())
      setOff({})
      setNote('')
      await refresh()
      setDialog({ kind: 'view', id: r.id })
    }, (err) => {
      if (err.code === 'already_billed') { void refresh(); return false }
    })
  }

  const f = submit.fields
  return (
    <div className="fade-in grid gap-5 lg:grid-cols-5">
      <div className="space-y-5 lg:col-span-3">
        <div className={CARD}>
          <CardHead title={t('bills.step1')} sub={t('bills.step1Sub')} right={d.can.add ? <Button kind="soft" icon={Plus} onClick={() => setDialog({ kind: 'add' })}>{t('bills.addService')}</Button> : undefined} />
          {open.length === 0 && <p className="px-5 py-8 text-center text-sm text-slate-500">{t('bills.nothingOpen')}</p>}
          <ul className="divide-y divide-slate-100 dark:divide-slate-800">
            {open.map((c) => (
              <li key={c.id} className="flex flex-wrap items-center gap-3 px-5 py-3">
                <input type="checkbox" className="h-4 w-4 accent-teal-600" aria-label={t('bills.tick', { what: c.description })} checked={ticked.has(c.id)}
                  onChange={(e) => { const s = new Set(ticked); if (e.target.checked) s.add(c.id); else s.delete(c.id); setTicked(s) }} />
                <span className="min-w-0 flex-1"><span className="block truncate text-sm font-medium">{c.description}</span>
                  <span className="block truncate text-xs text-slate-500">{[fmtDate(c.visitAt.slice(0, 10)), c.department, c.code ? `${t('bills.hsn')} ${c.code}` : '', c.exempt ? t('bills.exempt') : `GST ${c.taxBp / 100}%`].filter(Boolean).join(' · ')}</span></span>
                {d.can.discount && ticked.has(c.id) && (
                  <input className={`field !h-8 w-24 text-right ${f[`off.${c.id}`] ? 'invalid' : ''}`} inputMode="decimal" placeholder={t('bills.discountPh')} aria-label={t('bills.discountFor', { what: c.description })}
                    value={off[c.id] ?? ''} onChange={(e) => setOff({ ...off, [c.id]: e.target.value })} />
                )}
                <span className="w-24 text-right text-sm font-semibold tabular-nums">{c.qty > 1 ? `${c.qty} × ` : ''}{inr(c.ratePaise)}</span>
                {d.can.cancel && <IconButton icon={Ban} label={t('bills.cancelCharge', { what: c.description })} onClick={() => setDialog({ kind: 'cancel', c })} />}
                {f[`off.${c.id}`] && <span className="w-full text-right text-xs font-medium text-rose-600">{f[`off.${c.id}`]}</span>}
              </li>
            ))}
          </ul>
          {f.charges && <p className="px-5 pb-3 text-xs font-medium text-rose-600">{f.charges}</p>}
          <div className="space-y-1 border-t border-slate-100 px-5 py-4 text-sm dark:border-slate-800">
            {left > 0 && <p className="text-amber-700 dark:text-amber-400">{t('bills.notOnBill', { amount: inr(left) })}</p>}
            {tot.discount > 0 && <Field label={t('bills.discountWhy')} required maxLength={200} value={note} onChange={(e) => setNote(e.target.value)} error={f.discountNote} />}
            <dl className="ml-auto w-64 space-y-1 text-right text-xs">
              <div className="flex justify-between"><dt className="text-slate-500">{t('bills.subtotal')}</dt><dd>{inr(tot.subtotal)}</dd></div>
              {tot.discount > 0 && <div className="flex justify-between"><dt className="text-slate-500">{t('bills.discount')}</dt><dd>−{inr(tot.discount)}</dd></div>}
              <div className="flex justify-between"><dt className="text-slate-500">GST</dt><dd>{tot.tax ? inr(tot.tax) : t('bills.exempt')}</dd></div>
              {tot.round !== 0 && <div className="flex justify-between"><dt className="text-slate-500">{t('bills.roundOff')}</dt><dd>{rupeesOf(tot.round)}</dd></div>}
              <div className="flex justify-between border-t border-slate-200 pt-1 text-sm font-bold dark:border-slate-700"><dt>{t('bills.total')}</dt><dd>{inr(tot.total)}</dd></div>
            </dl>
          </div>
        </div>
        <History d={d} branch={branch ?? ''} onView={(id) => setDialog({ kind: 'view', id })} />
      </div>
      <div className="space-y-5 lg:col-span-2">
        <div className={CARD}>
          <CardHead title={t('bills.step2')} sub={t('bills.step2Sub')} />
          <div className="space-y-4 p-5">
            {d.presets.length > 0 && (
              <Select label={t('bills.preset')} value="" onChange={(e) => { const p = d.presets.find((x) => x.id === e.target.value); if (p) { setChoices({ ...p.choices, diagnosis: false }); setTemplate(p.template) } }}
                options={[['', t('bills.choosePreset')], ...d.presets.map((p): [string, string] => [p.id, p.isDefault ? `${p.name} ★` : p.name])]} />
            )}
            <ChoicesEditor choices={choices} template={template} onChange={(c, tp) => { setChoices(c); setTemplate(tp) }} canDiagnosis={d.can.diagnosis && !!dx} />
            <div className="flex flex-wrap gap-2"><Button icon={Save} onClick={() => setDialog({ kind: 'preset' })}>{t('bills.savePreset')}</Button>
              {d.can.presets && d.presets.length > 0 && <PresetAdmin d={d} />}</div>
          </div>
        </div>
        <div className={`${CARD} p-4`}><p className="mb-2 text-xs font-semibold uppercase tracking-wider text-slate-500">{t('bills.preview')}</p>{picked.length ? <BillSheet b={preview} /> : <p className="py-6 text-center text-sm text-slate-500">{t('bills.err.none')}</p>}</div>
        {submit.error && <Note tone="rose" icon={CircleX}>{submit.error}</Note>}
        <div className="sticky bottom-3 flex justify-end gap-2 rounded-2xl border border-slate-200 bg-white/90 p-3 shadow-lg backdrop-blur dark:border-slate-700 dark:bg-slate-900/90">
          <Button onClick={() => navigate('/billing')}>{t('common.cancel')}</Button>
          <Button kind="primary" icon={Receipt} disabled={submit.busy} onClick={issue}>{t('bills.issue', { amount: inr(tot.total) })}</Button>
        </div>
      </div>
      {dialog?.kind === 'add' && <AddDialog patient={d.patient.id} onClose={() => setDialog(null)} onAdded={(id) => { setTicked(new Set([...ticked, id])); void refresh() }} />}
      {dialog?.kind === 'cancel' && <CancelDialog c={dialog.c} onClose={() => setDialog(null)} onDone={() => void refresh()} />}
      {dialog?.kind === 'preset' && <PresetDialog choices={choices} template={template} onClose={() => setDialog(null)} onDone={() => void refresh()} />}
      {dialog?.kind === 'view' && <BillView id={dialog.id} onClose={() => setDialog(null)} />}
    </div>
  )
}

function History({ d, branch, onView }: { d: PatientBills; branch: string; onView: (id: string) => void }) {
  const { t } = useTranslation()
  const done = d.charges.filter((c) => c.status !== 'unbilled' || c.branchId !== branch)
  if (!done.length) return null
  return (
    <div className={CARD}>
      <CardHead title={t('bills.history')} sub={t('bills.historySub')} />
      <ul className="divide-y divide-slate-100 text-sm dark:divide-slate-800">
        {done.map((c) => (
          <li key={c.id} className="flex flex-wrap items-center gap-3 px-5 py-2.5">
            <span className="min-w-0 flex-1"><span className="block truncate">{c.description}</span>
              <span className="block truncate text-xs text-slate-500">{c.status === 'cancelled' ? t('bills.cancelledBy', { who: c.cancelledBy, why: c.cancelReason, date: fmtDate((c.cancelledAt ?? '').slice(0, 10)) }) : fmtDate(c.visitAt.slice(0, 10))}</span></span>
            <span className="tabular-nums">{inr(c.qty * c.ratePaise)}</span>
            {c.status === 'billed' && c.billId ? <button type="button" className="font-mono text-xs font-semibold text-teal-700 hover:underline dark:text-teal-300" onClick={() => onView(c.billId!)}>{c.billNumber}</button>
              : c.status === 'cancelled' ? <Badge tone="slate">{t('bills.cancelled')}</Badge> : <Badge tone="amber">{t('bills.otherBranch')}</Badge>}
          </li>
        ))}
      </ul>
    </div>
  )
}

/** The print choices; locked details are listed so the biller knows they always print. */
export function ChoicesEditor({ choices, template, onChange, canDiagnosis }: { choices: Choices; template: Template; onChange: (c: Choices, t: Template) => void; canDiagnosis: boolean }) {
  const { t } = useTranslation()
  const set = (k: keyof Choices, v: boolean) => onChange({ ...choices, [k]: v }, template)
  return (
    <div className="space-y-4">
      <Select label={t('bills.design')} value={template} onChange={(e) => onChange(choices, e.target.value as Template)} options={[['classic', t('bills.tpl.classic')], ['minimal', t('bills.tpl.minimal')], ['modern', t('bills.tpl.modern')]]} />
      <Select label={t('bills.items')} value={choices.group} onChange={(e) => onChange({ ...choices, group: e.target.value as Choices['group'] }, template)}
        options={[['detail', t('bills.group.detail')], ['department', t('bills.group.department')], ['day', t('bills.group.day')]]} />
      {CHOICE_GROUPS.map((g) => (
        <fieldset key={g.key}><legend className="mb-1.5 text-xs font-semibold uppercase tracking-wider text-slate-500">{t(`bills.groups.${g.key}` as 'bills.groups.patient')}</legend>
          <div className="grid grid-cols-2 gap-2">{g.items.map((k) => <Switch key={k} on={choices[k] as boolean} onChange={(v) => set(k, v)} label={t(`bills.choice.${k}` as 'bills.choice.phone')} />)}</div></fieldset>
      ))}
      <fieldset><legend className="mb-1.5 text-xs font-semibold uppercase tracking-wider text-slate-500">{t('bills.groups.medical')}</legend>
        {canDiagnosis ? <Switch on={choices.diagnosis} onChange={(v) => set('diagnosis', v)} label={t('bills.choice.diagnosis')} /> : <p className="text-xs text-slate-500">{t('bills.noDiagnosis')}</p>}
        {choices.diagnosis && <div className="mt-2"><Note tone="amber" icon={TriangleAlert}>{t('bills.diagnosisWarn')}</Note></div>}</fieldset>
      <p className="text-xs text-slate-500"><FileText className="mr-1 inline h-3.5 w-3.5" />{t('bills.locked')}</p>
    </div>
  )
}

/** The choices with a button, for reprinting an issued bill. */
export function ChoicesPanel({ initial, template, canDiagnosis, busy, ok, onDone }: { initial: Choices; template: Template; canDiagnosis: boolean; busy: boolean; ok: string; onDone: (c: Choices, t: Template) => void }) {
  const [c, setC] = useState(initial)
  const [tp, setTp] = useState(template)
  return (
    <div className="rounded-xl border border-slate-200 p-4 dark:border-slate-700">
      <ChoicesEditor choices={c} template={tp} canDiagnosis={canDiagnosis} onChange={(x, y) => { setC(x); setTp(y) }} />
      <div className="mt-3 flex justify-end"><Button kind="primary" disabled={busy} onClick={() => onDone(c, tp)}>{ok}</Button></div>
    </div>
  )
}

function AddDialog({ patient, onClose, onAdded }: { patient: string; onClose: () => void; onAdded: (id: string) => void }) {
  const { t } = useTranslation()
  const submit = useSubmit()
  const [key] = useState(() => crypto.randomUUID())
  const s = useServices(true)
  const [tariff, setTariff] = useState('')
  const [qty, setQty] = useState('1')
  const send = () => {
    const bad: Record<string, string> = {}
    if (!tariff) bad.tariffId = t('bills.err.service')
    if (!/^\d{1,3}$/.test(qty) || Number(qty) < 1) bad.qty = t('bills.err.qty')
    if (Object.keys(bad).length) return submit.fail(bad)
    void submit.run(async () => {
      const r = await hospital.post<{ id: string }>('/charges', { key, patientId: patient, tariffId: tariff, qty: Number(qty) })
      onAdded(r.id)
      onClose()
    })
  }
  return (
    <Modal title={t('bills.addService')} sub={t('bills.addSub')} icon={Plus} onClose={onClose} submit={submit} onSubmit={send} ok={t('bills.add')}>
      {!s.data ? (s.isError ? <Failed onRetry={() => void s.refetch()} /> : <Loading />) : s.data.services.length === 0 ? (
        <p className="text-sm text-slate-500">{t('bills.noServices')} <Link to="/settings?tab=prices" className="font-semibold text-teal-700 hover:underline dark:text-teal-400">{t('bills.openPrices')}</Link></p>
      ) : (
        <div className="grid gap-4 sm:grid-cols-3">
          <div className="sm:col-span-2"><Select label={t('bills.service')} required value={tariff} onChange={(e) => setTariff(e.target.value)} error={submit.fields.tariffId}
            options={[['', t('bills.chooseService')], ...s.data.services.map((x): [string, string] => [x.id, `${x.name} — ${inr(x.pricePaise)}`])]} /></div>
          <Field label={t('bills.qty')} required inputMode="numeric" maxLength={3} value={qty} onChange={(e) => setQty(e.target.value)} error={submit.fields.qty} />
        </div>
      )}
    </Modal>
  )
}

function CancelDialog({ c, onClose, onDone }: { c: Charge; onClose: () => void; onDone: () => void }) {
  const { t } = useTranslation()
  const submit = useSubmit()
  const [why, setWhy] = useState('')
  const send = () => {
    if (!why.trim()) return submit.fail({ reason: t('common.required') })
    void submit.run(async () => {
      await hospital.post(`/charges/${c.id}/cancel`, { reason: why.trim() })
      toast(t('bills.chargeCancelled'), c.description, 'slate', Trash2)
      onDone()
      onClose()
    })
  }
  return (
    <Modal title={t('bills.cancelTitle')} sub={`${c.description} · ${inr(c.qty * c.ratePaise)}`} icon={Ban} tone="rose" danger onClose={onClose} submit={submit} onSubmit={send} ok={t('bills.cancelOk')}>
      <Field label={t('bills.reason')} required maxLength={200} value={why} onChange={(e) => setWhy(e.target.value)} error={submit.fields.reason} />
      <p className="mt-2 text-xs text-slate-500">{t('bills.cancelNote')}</p>
    </Modal>
  )
}

function PresetDialog({ choices, template, onClose, onDone }: { choices: Choices; template: Template; onClose: () => void; onDone: () => void }) {
  const { t } = useTranslation()
  const submit = useSubmit()
  const [name, setName] = useState('')
  const send = () => {
    if (!name.trim()) return submit.fail({ name: t('common.required') })
    void submit.run(async () => {
      await hospital.post('/billing/presets', { name: name.trim(), choices: { ...choices, diagnosis: false }, template })
      toast(t('bills.presetSaved'), name.trim(), 'teal', Save)
      onDone()
      onClose()
    })
  }
  return (
    <Modal title={t('bills.savePreset')} sub={t('bills.presetSub')} icon={Save} onClose={onClose} submit={submit} onSubmit={send} ok={t('common.save')}>
      <Field label={t('bills.presetName')} required maxLength={40} placeholder={t('bills.presetPh')} value={name} onChange={(e) => setName(e.target.value)} error={submit.fields.name} />
    </Modal>
  )
}

/** Tenant Admin: choose the default, or delete a preset. */
function PresetAdmin({ d }: { d: PatientBills }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const [open, setOpen] = useState(false)
  const act = async (path: string, method: 'put' | 'del') => {
    await (method === 'put' ? hospital.put(path, {}) : hospital.del(path))
    await qc.invalidateQueries({ queryKey: ['bills'] })
  }
  return (
    <>
      <Button icon={Star} onClick={() => setOpen(true)}>{t('bills.presets')}</Button>
      {open && (
        <Modal title={t('bills.presets')} sub={t('bills.presetsSub')} icon={Star} onClose={() => setOpen(false)} foot={false}>
          <ul className="divide-y divide-slate-100 dark:divide-slate-800">{d.presets.map((p) => (
            <li key={p.id} className="flex items-center gap-2 py-2 text-sm"><span className="flex-1">{p.name}</span>
              {p.isDefault ? <Badge tone="teal">{t('bills.default')}</Badge> : <Button size="h-8 px-3" onClick={() => void act(`/billing/presets/${p.id}/default`, 'put')}>{t('bills.makeDefault')}</Button>}
              <IconButton icon={Trash2} label={t('bills.dropPreset', { name: p.name })} onClick={() => void act(`/billing/presets/${p.id}`, 'del')} /></li>
          ))}</ul>
        </Modal>
      )}
    </>
  )
}
