import { useQuery } from '@tanstack/react-query'
import type { Tone } from '../../../ui/styles.ts'
import { hospital } from '../api.ts'
import type { Me } from '../session.ts'

export type Session = { branchId: string; weekday: number; starts: string; ends: string; slotMinutes: number; maxPatients: number | null }
export type Profile = { specialty: string; regNo: string; council: string; qualification: string; feePaise: number; followupPaise: number; followupDays: number; room: string }
export type Today = { status: 'working' | 'off' | 'leave' | 'holiday'; hours: string[] }
export type Doctor = {
  id: string; code: string; name: string; branchId: string | null; departmentId: string | null; hasLogin: boolean
  profile: Profile | null; sessions: Session[]; today: Today; canEdit: boolean; canSchedule: string[]; canLeave: boolean
}
export type Leave = { id: string; from: string; to: string; reason: string }
export type Exception = { id: string; branchId: string; day: string; kind: 'off' | 'hours'; starts?: string; ends?: string; slotMinutes: number | null; maxPatients: number | null; note: string }
export type ListReply = { doctors: Doctor[]; specialties: string[]; slotLengths: number[]; today: string }
export type OneReply = { doctor: Doctor; leaves: Leave[]; exceptions: Exception[]; specialties: string[]; slotLengths: number[]; today: string }
export type Slot = { branchId: string; start: string; end: string }

export const useDoctors = () => useQuery({ queryKey: ['doctors'], queryFn: () => hospital.get<ListReply>('/doctors') })
export const useDoctor = (id: string) => useQuery({ queryKey: ['doctors', id], queryFn: () => hospital.get<OneReply>(`/doctors/${id}`) })
export const useSlots = (id: string, date: string, branch: string) => useQuery({
  queryKey: ['doctors', id, 'slots', date, branch], enabled: !!date,
  queryFn: () => hospital.get<{ slots: Slot[]; onLeave: boolean }>(`/doctors/${id}/slots?date=${date}${branch ? `&branch=${branch}` : ''}`),
})

/** Monday first, as the API counts. */
export const WEEKDAYS = [0, 1, 2, 3, 4, 5, 6] as const
const DAY_KEYS = ['mon', 'tue', 'wed', 'thu', 'fri', 'sat', 'sun'] as const
/** The i18n key of a weekday's short name. */
export const dayKey = (d: number) => `doctors.days.${DAY_KEYS[d] ?? 'mon'}` as const

/** One row of the week editor: a day may have a morning and an evening session. */
export type Row = { weekday: number; on: boolean; starts: string; ends: string }
export type Week = { rows: Row[]; slotMinutes: number; maxPatients: string }

const toMin = (c: string) => (/^\d\d:\d\d$/.test(c) ? Number(c.slice(0, 2)) * 60 + Number(c.slice(3)) : Number.NaN)

/** The editor's view of one branch's sessions; slot length and max come from the first session. */
export function weekOf(sessions: Session[], branch: string): Week {
  const here = sessions.filter((s) => s.branchId === branch)
  const rows: Row[] = []
  for (const d of WEEKDAYS) {
    const day = here.filter((s) => s.weekday === d)
    if (day.length === 0) rows.push({ weekday: d, on: false, starts: '09:00', ends: '13:00' })
    for (const s of day) rows.push({ weekday: d, on: true, starts: s.starts, ends: s.ends })
  }
  return { rows, slotMinutes: here[0]?.slotMinutes ?? 15, maxPatients: here[0]?.maxPatients ? String(here[0].maxPatients) : '' }
}

/** What the API takes, and the editor's field errors as i18n keys (keyed rows.<i>.starts/ends, maxPatients). */
export type ErrKey = `doctors.err.${'max' | 'starts' | 'ends' | 'endAfter' | 'oneSlot' | 'overlap'}`

export function sessionsOf(w: Week): { sessions: Omit<Session, 'branchId'>[]; errors: Record<string, ErrKey> } {
  const errors: Record<string, ErrKey> = {}
  const max = w.maxPatients.trim() === '' ? null : Number(w.maxPatients)
  if (max !== null && (!Number.isInteger(max) || max < 1 || max > 500)) errors.maxPatients = 'doctors.err.max'
  const sessions: Omit<Session, 'branchId'>[] = []
  w.rows.forEach((r, i) => {
    if (!r.on) return
    const a = toMin(r.starts), b = toMin(r.ends)
    if (Number.isNaN(a)) errors[`rows.${i}.starts`] = 'doctors.err.starts'
    else if (Number.isNaN(b)) errors[`rows.${i}.ends`] = 'doctors.err.ends'
    else if (b <= a) errors[`rows.${i}.ends`] = 'doctors.err.endAfter'
    else if (b - a < w.slotMinutes) errors[`rows.${i}.ends`] = 'doctors.err.oneSlot'
    else {
      const clash = w.rows.findIndex((o, j) => j !== i && o.on && o.weekday === r.weekday && toMin(o.starts) < b && a < toMin(o.ends))
      if (clash >= 0 && clash < i) errors[`rows.${i}.starts`] = 'doctors.err.overlap'
    }
    sessions.push({ weekday: r.weekday, starts: r.starts, ends: r.ends, slotMinutes: w.slotMinutes, maxPatients: max })
  })
  return { sessions, errors }
}

/** Slots one session gives, as the server counts them. */
export function slotCount(starts: string, ends: string, slot: number, max: number | null) {
  const n = Math.max(0, Math.floor((toMin(ends) - toMin(starts)) / slot))
  return Number.isNaN(n) ? 0 : max === null ? n : Math.min(n, max)
}

/** Hours worked in a week at a branch, for the schedule grid. */
export const weeklyHours = (sessions: Session[]) => sessions.reduce((h, s) => h + (toMin(s.ends) - toMin(s.starts)) / 60, 0)

/** demo pages-care DEPT_TONE */
const SPEC_TONE: Record<string, Tone> = { Cardiology: 'rose', Pediatrics: 'sky', Orthopedics: 'amber', Dermatology: 'violet', 'General Medicine': 'teal', ENT: 'sky', 'Gynecology & Obstetrics': 'rose' }
export const toneOf = (d: Doctor): Tone => SPEC_TONE[d.profile?.specialty ?? ''] ?? 'teal'

export const branchNamer = (me: Pick<Me, 'branches'>) => (id: string | null) => me.branches?.find((b) => b.id === id)?.name ?? '—'
