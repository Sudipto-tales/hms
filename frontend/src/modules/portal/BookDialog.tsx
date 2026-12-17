import { useQueryClient } from '@tanstack/react-query'
import { CalendarCheck, CalendarPlus, CircleX } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { inr } from '../../lib/money.ts'
import { Note } from '../../ui/display.tsx'
import { Field, Select } from '../../ui/form.tsx'
import { Modal } from '../../ui/Modal.tsx'
import { toast } from '../../ui/toast.ts'
import { useSubmit } from '../../ui/useSubmit.ts'
import { Loaded } from './parts.tsx'
import { isoDay, portal, shortDay, timeOf, useDoctors, usePerson, useSlots, type Doctor, type Visit } from './portal.ts'

/** demo pages-people pt-book. visit: that booking gets a new time with the same doctor. */
export function BookDialog({ visit, onClose }: { visit?: Visit; onClose: () => void }) {
  const { t } = useTranslation()
  const { person } = usePerson()
  const doctors = useDoctors()
  const submit = useSubmit()
  const qc = useQueryClient()
  const [key] = useState(() => crypto.randomUUID())
  const [now] = useState(() => Date.now())
  const [doctor, setDoctor] = useState(visit?.doctorId ?? '')
  const [day, setDay] = useState(() => isoDay(visit?.startsAt ?? Date.now(), visit ? 0 : 1))
  const [start, setStart] = useState('')
  const [notes, setNotes] = useState('')
  const slots = useSlots(doctor, day)
  const free = slots.data?.slots ?? []
  const many = new Set(free.map((s) => s.branch)).size > 1

  const send = () => {
    const bad: Record<string, string> = {}
    if (!doctor) bad.doctorId = t('portal.err.doctor')
    if (!start) bad.startsAt = t('portal.err.time')
    if (Object.keys(bad).length) return submit.fail(bad)
    void submit.run(async () => {
      const base = `/p/${person.id}/appointments`
      if (visit) await portal.post(`${base}/${visit.id}/move`, { startsAt: start })
      else await portal.post(base, { key, doctorId: doctor, startsAt: start, notes: notes.trim() })
      void qc.invalidateQueries({ queryKey: ['p', person.id, 'appointments'] })
      void qc.invalidateQueries({ queryKey: ['slots'] })
      toast(t(visit ? 'portal.moved' : 'portal.booked'), `${shortDay(start)}, ${timeOf(start)}`, 'teal', CalendarCheck)
      onClose()
    }, (e) => {
      // Someone was quicker: show what is still free, and keep the rest of the form.
      if (e.code === 'slot_taken' || e.code === 'slot_unavailable') {
        setStart('')
        void slots.refetch()
      }
    })
  }
  const name = (d: Doctor) => [d.name, d.specialty, inr(d.feePaise)].filter(Boolean).join(' · ')
  return (
    <Modal title={t(visit ? 'portal.moveTitle' : 'portal.bookTitle')} sub={visit ? visit.doctor : t('portal.bookFor', { name: person.name })} icon={CalendarPlus} submit={submit} onSubmit={send} ok={t(visit ? 'portal.moveOk' : 'portal.bookOk')} onClose={onClose}>
      <Loaded q={doctors}>{(d) => d.doctors.length === 0 ? <Note tone="amber" icon={CalendarPlus}>{t('portal.noDoctors')}</Note> : (
        <div className="grid gap-4 sm:grid-cols-2">
          {!visit && <Select full label={t('portal.doctor')} required value={doctor} onChange={(e) => { setDoctor(e.target.value); setStart('') }} error={submit.fields.doctorId} options={[['', t('portal.chooseDoctor')], ...d.doctors.map((x): [string, string] => [x.id, name(x)])]} />}
          <Field label={t('portal.date')} required type="date" min={isoDay(now)} max={isoDay(now, d.daysAhead)} value={day} onChange={(e) => { setDay(e.target.value); setStart('') }} />
          <Select label={t('portal.time')} required disabled={!free.length} value={start} onChange={(e) => setStart(e.target.value)} error={submit.fields.startsAt}
            hint={slots.isError ? t('portal.slotsFailed') : slots.data && !free.length ? t('portal.noSlots') : undefined}
            options={[['', t(slots.isFetching ? 'common.loading' : 'portal.chooseTime')], ...free.map((s): [string, string] => [s.start, timeOf(s.start) + (many ? ` · ${s.branch}` : '')])]} />
          {!visit && <Field full label={t('portal.reason')} maxLength={200} placeholder={t('portal.optional')} value={notes} onChange={(e) => setNotes(e.target.value)} error={submit.fields.notes} />}
        </div>
      )}</Loaded>
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}
