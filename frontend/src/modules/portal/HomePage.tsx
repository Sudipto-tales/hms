import { CalendarCheck, CalendarPlus, CircleX, Clock, FlaskRound, Pill, Receipt, Trash2, UserPlus, UserRoundPlus, type LucideIcon } from 'lucide-react'
import { useEffect, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'
import { inr } from '../../lib/money.ts'
import { Button } from '../../ui/Button.tsx'
import { Badge, Card, CardHead, Note } from '../../ui/display.tsx'
import { Field, Select } from '../../ui/form.tsx'
import { Modal } from '../../ui/Modal.tsx'
import { CARD, initials, TONES, type Tone } from '../../ui/styles.ts'
import { toast } from '../../ui/toast.ts'
import { useSubmit } from '../../ui/useSubmit.ts'
import { useHospital } from '../hospital/session.ts'
import { BookDialog } from './BookDialog.tsx'
import { Loaded } from './parts.tsx'
import { dueOf, mrnOf, portal, RELATIONS, shortDay, splitVisits, timeOf, useBills, useHas, useLab, useMe, usePerson, useRxs, useScans, useSession, useVisits, type Me, type Person } from './portal.ts'

/** demo pages-people renderPortalHome. */
export default function HomePage() {
  const { t } = useTranslation()
  const me = useMe()
  const { name } = useHospital()
  const { person: p } = usePerson()
  const go = useNavigate()
  const [booking, setBooking] = useState(false)
  const visitsOn = useHas('appointments'), labOn = useHas('lab'), scansOn = useHas('radiology'), billsOn = useHas('billing'), rxOn = useHas('prescriptions')
  const visits = useVisits(visitsOn), lab = useLab(labOn), scans = useScans(scansOn), bills = useBills(billsOn), rxs = useRxs(rxOn)
  useEffect(() => { document.title = `${t('portal.nav.home')} · ${name}` }, [t, name])

  const next = visits.data && splitVisits(visits.data.appointments).upcoming[0]
  const orders = lab.data?.orders ?? [], studies = scans.data?.studies ?? []
  const ready = orders.filter((o) => o.ready.length).length + studies.filter((s) => s.ready).length
  const pending = orders.filter((o) => !o.ready.length).length + studies.filter((s) => !s.ready).length
  const due = dueOf(bills.data?.bills ?? [])
  const show = (q: { data?: unknown; isError: boolean }, text: ReactNode) => (q.data ? text : q.isError ? t('portal.unavailable') : t('common.loading'))
  const reports = { data: (!labOn || lab.data) && (!scansOn || scans.data), isError: lab.isError || scans.isError }
  return (
    <div className="space-y-5">
      <div className="overflow-hidden rounded-2xl bg-gradient-to-br from-teal-600 to-teal-500 p-6 text-white shadow-card">
        <p className="text-sm text-teal-100">{t('portal.hero.line', { hospital: name })}</p>
        <h1 className="mt-1 text-2xl font-bold">{t('portal.hero.hello', { name: p.name.split(' ')[0] })}</h1>
        <p className="mt-1 text-sm text-teal-50">{[t('portal.hero.mrn', { mrn: p.mrn }), p.blood, p.payer || t('portal.hero.selfPay')].filter(Boolean).join(' · ')}</p>
        <div className="mt-5 flex flex-wrap gap-2">
          {visitsOn && !me.readOnly && <button type="button" className="inline-flex h-10 items-center gap-2 rounded-xl bg-white px-4 text-sm font-bold text-teal-700 hover:bg-teal-50" onClick={() => setBooking(true)}><CalendarPlus className="h-4 w-4" />{t('portal.hero.book')}</button>}
          {(labOn || scansOn) && <button type="button" className="inline-flex h-10 items-center gap-2 rounded-xl bg-white/15 px-4 text-sm font-semibold hover:bg-white/25" onClick={() => void go('/reports')}><FlaskRound className="h-4 w-4" />{t('portal.hero.reports')}</button>}
        </div>
      </div>
      <div className="grid gap-4 md:grid-cols-3">
        {visitsOn && <Shortcut icon={CalendarCheck} tone="teal" label={t('portal.tiles.next')} onClick={() => void go('/appointments')}>{show(visits, next ? `${shortDay(next.startsAt)}, ${timeOf(next.startsAt)} · ${next.doctor}` : t('portal.tiles.none'))}</Shortcut>}
        {(labOn || scansOn) && <Shortcut icon={FlaskRound} tone="sky" label={t('portal.tiles.reports')} onClick={() => void go('/reports')}>{show(reports, t('portal.tiles.ready', { ready, pending }))}</Shortcut>}
        {billsOn && <Shortcut icon={Receipt} tone={due ? 'rose' : 'emerald'} label={t('portal.tiles.bills')} onClick={() => void go('/bills')}>{show(bills, due ? t('portal.tiles.toPay', { amount: inr(due) }) : t('portal.tiles.allPaid'))}</Shortcut>}
      </div>
      <div className="grid gap-5 lg:grid-cols-2">
        {rxOn && <Loaded q={rxs}>{(d) => {
          const rx = d.prescriptions.find((x) => x.lines.length)
          return (
            <Card>
              <CardHead title={t('portal.medicines')} sub={rx && t('portal.medicinesFrom', { number: rx.number, doctor: rx.doctor })} />
              {rx ? <ul className="divide-y divide-slate-100 dark:divide-slate-800">{rx.lines.map((l, i) => (
                <li key={i} className="flex items-center gap-3 px-5 py-3"><span className={`grid h-9 w-9 place-items-center rounded-xl ${TONES.violet}`}><Pill className="h-4 w-4" /></span>
                  <div className="flex-1 text-sm"><p className="font-medium">{l.drug}</p><p className="text-xs text-slate-500">{[l.frequency, l.duration, l.note].filter(Boolean).join(' · ')}</p></div></li>
              ))}</ul> : <p className="px-5 py-8 text-center text-sm text-slate-500">{t('portal.noMedicines')}</p>}
            </Card>
          )
        }}</Loaded>}
        <Family />
      </div>
      {booking && <BookDialog onClose={() => setBooking(false)} />}
    </div>
  )
}

function Shortcut({ icon: Icon, tone, label, onClick, children }: { icon: LucideIcon; tone: Tone; label: string; onClick: () => void; children: ReactNode }) {
  return (
    <button type="button" onClick={onClick} className={`${CARD} p-5 text-left transition hover:-translate-y-0.5`}>
      <span className={`grid h-10 w-10 place-items-center rounded-xl ${TONES[tone]}`}><Icon className="h-4 w-4" /></span>
      <p className="mt-3 text-xs text-slate-500">{label}</p><p className="font-semibold">{children}</p>
    </button>
  )
}

const avatar = (name: string, tone: Tone) => <span className={`grid h-9 w-9 shrink-0 place-items-center rounded-xl text-xs font-bold ${TONES[tone]}`}>{initials(name)}</span>

function Family() {
  const { t } = useTranslation()
  const me = useMe()
  const { signIn } = useSession()
  const { person, choose } = usePerson()
  const [adding, setAdding] = useState(false)
  const [unlinking, setUnlinking] = useState<Person | null>(null)
  const { busy, error, run } = useSubmit()
  const reload = async () => signIn(await portal.get<Me>('/auth/me'))
  const withdraw = (id: string) => void run(async () => {
    await portal.del(`/links/${id}`)
    await reload()
    toast(t('portal.withdrawn'))
  })
  return (
    <Card>
      <CardHead title={t('portal.family')} right={!me.readOnly && <Button kind="soft" size="h-8 px-3" icon={UserPlus} onClick={() => setAdding(true)}>{t('portal.addFamily')}</Button>} />
      <ul className="divide-y divide-slate-100 dark:divide-slate-800">
        {me.people.map((p) => (
          <li key={p.id} className="flex items-center gap-3 px-5 py-3">{avatar(p.name, p.id === person.id ? 'teal' : 'amber')}
            <div className="min-w-0 flex-1 text-sm"><p className="truncate font-medium">{p.name}</p><p className="truncate text-xs text-slate-500">{p.relation ? t(`portal.relations.${p.relation}`) : t('portal.you')} · {p.mrn}</p></div>
            {p.id === person.id ? <Badge tone="teal">{t('portal.active')}</Badge> : <Button size="h-8 px-3" aria-label={t('portal.switchName', { name: p.name })} onClick={() => choose(p.id)}>{t('portal.switchBtn')}</Button>}
            {p.linkId && !me.readOnly && <Button size="h-8 px-2.5" icon={Trash2} aria-label={t('portal.unlinkOf', { name: p.name })} title={t('portal.unlink')} onClick={() => setUnlinking(p)} />}
          </li>
        ))}
        {me.requests.map((r) => (
          <li key={r.id} className="flex items-center gap-3 px-5 py-3"><span className={`grid h-9 w-9 shrink-0 place-items-center rounded-xl ${TONES[r.status === 'pending' ? 'slate' : 'rose']}`}>{r.status === 'pending' ? <Clock className="h-4 w-4" /> : <CircleX className="h-4 w-4" />}</span>
            <div className="min-w-0 flex-1 text-sm"><p className="font-medium">{t(`portal.relations.${r.relation}`)} · {r.mrn}</p><p className="text-xs text-slate-500">{t(r.status === 'pending' ? 'portal.waiting' : 'portal.refused')}</p></div>
            {r.status === 'pending' && !me.readOnly && <Button size="h-8 px-3" disabled={busy} aria-label={t('portal.withdrawOf', { mrn: r.mrn })} onClick={() => withdraw(r.id)}>{t('portal.withdraw')}</Button>}
          </li>
        ))}
      </ul>
      {error && <div className="p-4"><Note tone="rose" icon={CircleX}>{error}</Note></div>}
      {adding && <AddDialog reload={reload} onClose={() => setAdding(false)} />}
      {unlinking && <UnlinkDialog person={unlinking} reload={reload} onClose={() => setUnlinking(null)} />}
    </Card>
  )
}

function AddDialog({ reload, onClose }: { reload: () => Promise<void>; onClose: () => void }) {
  const { t } = useTranslation()
  const submit = useSubmit()
  const [mrn, setMrn] = useState('')
  const [relation, setRelation] = useState('')
  const send = () => {
    const bad: Record<string, string> = {}
    if (!mrnOf(mrn)) bad.mrn = t('portal.badMrn')
    if (!relation) bad.relation = t('portal.err.relation')
    if (Object.keys(bad).length) return submit.fail(bad)
    void submit.run(async () => {
      await portal.post('/links', { mrn: mrnOf(mrn), relation })
      await reload()
      toast(t('portal.asked'), t('portal.askedText'))
      onClose()
    })
  }
  return (
    <Modal title={t('portal.addFamily')} sub={t('portal.addSub')} icon={UserRoundPlus} submit={submit} onSubmit={send} ok={t('portal.askOk')} onClose={onClose}>
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label={t('portal.mrn')} required mono maxLength={21} autoCapitalize="characters" hint={t('portal.mrnHint')} value={mrn} onChange={(e) => setMrn(e.target.value)} error={submit.fields.mrn} />
        <Select label={t('portal.relation')} required value={relation} onChange={(e) => setRelation(e.target.value)} error={submit.fields.relation} options={[['', t('portal.chooseRelation')], ...RELATIONS.map((r): [string, string] => [r, t(`portal.relations.${r}`)])]} />
      </div>
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}

function UnlinkDialog({ person, reload, onClose }: { person: Person; reload: () => Promise<void>; onClose: () => void }) {
  const { t } = useTranslation()
  const submit = useSubmit()
  const send = () => void submit.run(async () => {
    await portal.del(`/links/${person.linkId}`)
    await reload()
    toast(t('portal.unlinked'), person.name)
    onClose()
  })
  return (
    <Modal title={t('portal.unlinkTitle', { name: person.name })} icon={Trash2} tone="rose" danger ok={t('portal.unlink')} submit={submit} onSubmit={send} onClose={onClose}>
      <p className="text-sm text-slate-600 dark:text-slate-300">{t('portal.unlinkText')}</p>
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}
