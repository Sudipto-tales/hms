import { useQueryClient } from '@tanstack/react-query'
import { CalendarDays, Check, CircleX, Clock, Plus, Trash2 } from 'lucide-react'
import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { ApiError } from '../../../lib/api.ts'
import { fmtDate } from '../../../lib/date.ts'
import { Button, IconButton } from '../../../ui/Button.tsx'
import { Note } from '../../../ui/display.tsx'
import { Field, Select } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { Empty } from '../../../ui/states.tsx'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { hospital } from '../api.ts'
import { Loader } from './SettingsPage.tsx'
import { HOUR_KEYS, useBranches, useHours, type Branch, type HourKey, type Hours, type Span } from './settings.ts'

export function HoursTab() {
  const { t } = useTranslation()
  const q = useBranches()
  return (
    <Loader q={q}>{(d) => {
      const open = d.branches.filter((b) => b.active)
      return open.length ? <ForBranches branches={open} /> : <Empty icon={Clock} tone="teal" title={t('hset.noBranches')} />
    }}</Loader>
  )
}

function ForBranches({ branches }: { branches: Branch[] }) {
  const { t } = useTranslation()
  const [branch, setBranch] = useState(branches[0].id)
  const q = useHours(branch)
  return (
    <>
      {branches.length > 1 && <div className="mb-4 max-w-xs"><Select label={t('hset.branch')} value={branch} onChange={(e) => setBranch(e.target.value)} options={branches.map((b) => [b.id, b.name])} /></div>}
      <Loader q={q}>{(d) => <HoursForm key={branch} branch={branch} data={d} />}</Loader>
    </>
  )
}

function HoursForm({ branch, data }: { branch: string; data: Hours }) {
  const { t } = useTranslation()
  const queries = useQueryClient()
  const submit = useSubmit()
  const [hours, setHours] = useState(data.hours)
  const [adding, setAdding] = useState(false)
  const [dropping, setDropping] = useState('')
  const set = (k: HourKey, part: Partial<Span>) => setHours({ ...hours, [k]: { ...hours[k], ...part } })
  const key = ['settings', 'hours', branch]

  const send = (e: FormEvent) => {
    e.preventDefault()
    const bad: Record<string, string> = {}
    for (const k of HOUR_KEYS) if (!(hours[k].closes > hours[k].opens)) bad[`hours.${k}`] = t('hset.closesAfter')
    if (Object.keys(bad).length) return submit.fail(bad)
    void submit.run(async () => {
      await hospital.put(`/settings/hours/${branch}`, { hours })
      queries.setQueryData<Hours>(key, { ...data, hours, saved: true })
      toast(t('hset.hoursSaved'), '', 'teal', Clock)
    })
  }
  const drop = async (id: string, name: string) => {
    if (dropping) return
    setDropping(id)
    try {
      await hospital.del(`/settings/holidays/${id}`)
      toast(t('hset.holidayRemoved'), name, 'slate', CalendarDays)
    } catch (e) {
      if (!(e instanceof ApiError && e.status === 404)) toast(e instanceof ApiError ? e.message : t('common.serverError'), '', 'rose', CircleX)
    } finally {
      setDropping('')
      void queries.invalidateQueries({ queryKey: key })
    }
  }

  return (
    <>
      <form ref={submit.form} onSubmit={send} noValidate>
        <div className="grid gap-4 sm:grid-cols-3">
          {HOUR_KEYS.map((k) => {
            const err = submit.fields[`hours.${k}`]
            return (
              <div key={k} className="rounded-xl border border-slate-200 p-4 dark:border-slate-700">
                <p className="mb-2 text-sm font-semibold capitalize">{t(`hset.hourKeys.${k}`)}</p>
                <div className="flex items-center gap-2">
                  <input type="time" aria-label={t('hset.opens', { what: t(`hset.hourKeys.${k}`) })} value={hours[k].opens} onChange={(e) => set(k, { opens: e.target.value })} className={`field !h-9 ${err ? 'invalid' : ''}`} aria-invalid={!!err} />
                  <span className="text-slate-400">–</span>
                  <input type="time" aria-label={t('hset.closes', { what: t(`hset.hourKeys.${k}`) })} value={hours[k].closes} onChange={(e) => set(k, { closes: e.target.value })} className={`field !h-9 ${err ? 'invalid' : ''}`} aria-invalid={!!err} />
                </div>
                {err && <p className="mt-1 text-xs font-medium text-rose-600 dark:text-rose-400">{err}</p>}
              </div>
            )
          })}
        </div>
        {!data.saved && <p className="mt-2 text-xs text-slate-500">{t('hset.hoursDefault')}</p>}
        {submit.error && <div className="mt-3"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
        <div className="mt-4"><Button kind="primary" type="submit" icon={Check} disabled={submit.busy}>{t('hset.saveHours')}</Button></div>
      </form>
      <h4 className="mb-2 mt-6 text-sm font-semibold">{t('hset.holidays')}</h4>
      {data.holidays.length === 0 ? <p className="text-sm text-slate-500">{t('hset.noHolidays')}</p> : (
        <ul className="divide-y divide-slate-100 text-sm dark:divide-slate-800">
          {data.holidays.map((h) => (
            <li key={h.id} className="flex items-center justify-between gap-2 py-2">
              <span className="flex-1">{h.name}</span><span className="text-slate-500">{fmtDate(h.day)}</span>
              <IconButton icon={Trash2} label={t('hset.removeHoliday', { name: h.name })} disabled={dropping === h.id} onClick={() => void drop(h.id, h.name)} />
            </li>
          ))}
        </ul>
      )}
      <div className="mt-3"><Button icon={Plus} size="h-8 px-3" onClick={() => setAdding(true)}>{t('hset.addHoliday')}</Button></div>
      {adding && <HolidayDialog branch={branch} onClose={() => setAdding(false)} />}
    </>
  )
}

function HolidayDialog({ branch, onClose }: { branch: string; onClose: () => void }) {
  const { t } = useTranslation()
  const queries = useQueryClient()
  const submit = useSubmit()
  const [name, setName] = useState('')
  const [day, setDay] = useState('')
  const send = () => {
    const bad: Record<string, string> = {}
    if (!name.trim()) bad.name = t('common.required')
    if (!day) bad.day = t('common.required')
    if (Object.keys(bad).length) return submit.fail(bad)
    void submit.run(async () => {
      await hospital.post(`/settings/hours/${branch}/holidays`, { name, day })
      void queries.invalidateQueries({ queryKey: ['settings', 'hours', branch] })
      toast(t('hset.holidayAdded'), `${name} · ${fmtDate(day)}`, 'teal', CalendarDays)
      onClose()
    }, (e) => {
      if (e.code === 'holiday_exists') { submit.fail({ day: e.message }); return true }
    })
  }
  return (
    <Modal title={t('hset.addHoliday')} icon={CalendarDays} size="max-w-md" ok={t('hset.addHoliday')} submit={submit} onSubmit={send} onClose={onClose}>
      <div className="grid gap-4">
        <Field label={t('hset.holidayName')} placeholder={t('hset.holidayNamePh')} value={name} onChange={(e) => setName(e.target.value)} error={submit.fields.name} required maxLength={80} />
        <Field label={t('hset.day')} type="date" value={day} onChange={(e) => setDay(e.target.value)} error={submit.fields.day} required />
        {submit.error && <Note tone="rose" icon={CircleX}>{submit.error}</Note>}
      </div>
    </Modal>
  )
}
