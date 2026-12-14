import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Armchair, CalendarClock, CircleCheck, Stethoscope, type LucideIcon } from 'lucide-react'
import { useEffect } from 'react'
import type { Tone } from '../../../ui/styles.ts'
import { hospital } from '../api.ts'
import { branchId } from '../branch.ts'

export type Status = 'booked' | 'checked_in' | 'with_doctor' | 'completed' | 'no_show' | 'cancelled'
export type Visit = 'opd' | 'followup'
export type Channel = 'desk' | 'phone' | 'walk_in' | 'online'
export type Appt = {
  id: string; patient: { id: string; mrn: string; name: string; sex: string; age: number | null; phone: string }
  doctorId: string; doctor: string; specialty: string; room: string; branchId: string
  startsAt: string; endsAt: string; day: string; visit: Visit; channel: Channel; status: Status; token: number | null
  notes: string; cancelReason: string; remind: boolean
}
export type Doctor = { id: string; name: string; specialty: string; room: string; departmentId: string | null }
export type Day = {
  branch: { id: string; name: string }; today: string; doctors: Doctor[]; appointments: Appt[]
  can: { book: boolean; cancel: boolean; run: boolean }
}
export type Slot = { start: string; end: string; branchId: string; taken: boolean }
export type Event = { status: Status; startsAt: string; reason: string; by: string; at: string }
export type Display = { hospital: string; branch: string; serving: { token: number; doctor: string; specialty: string; room: string }[]; waiting: { token: number; doctor: string }[] }

/** demo pages-care AST: each status's badge. */
export const AST: Record<Status, Tone> = { booked: 'teal', checked_in: 'sky', with_doctor: 'violet', completed: 'emerald', cancelled: 'rose', no_show: 'slate' }

/** demo renderQueue's four columns. */
export const COLUMNS: { key: 'booked' | 'waiting' | 'inside' | 'done'; icon: LucideIcon; tone: Tone; has: Status[] }[] = [
  { key: 'booked', icon: CalendarClock, tone: 'amber', has: ['booked'] },
  { key: 'waiting', icon: Armchair, tone: 'sky', has: ['checked_in'] },
  { key: 'inside', icon: Stethoscope, tone: 'violet', has: ['with_doctor'] },
  { key: 'done', icon: CircleCheck, tone: 'emerald', has: ['completed', 'cancelled', 'no_show'] },
]

/** demo DEPT_TONE, by position: doctors get a steady colour on the calendar. */
const TONE_CYCLE: Tone[] = ['rose', 'sky', 'amber', 'violet', 'teal', 'emerald']
export const doctorTone = (doctors: Doctor[], id: string): Tone => TONE_CYCLE[Math.max(0, doctors.findIndex((d) => d.id === id)) % TONE_CYCLE.length]

const IST = 'Asia/Kolkata'
const clock = new Intl.DateTimeFormat('en-GB', { timeZone: IST, hour: '2-digit', minute: '2-digit', hourCycle: 'h23' })
/** 24-hour time in India, as the demo shows it: 10:30. */
export const timeOf = (iso: string) => clock.format(new Date(iso))
export const hourOf = (iso: string) => Number(timeOf(iso).slice(0, 2))
export const pad = (n: number | null) => (n == null ? '—' : String(n).padStart(2, '0'))

/** Dates are YYYY-MM-DD strings; arithmetic happens at noon UTC so no time zone moves the day. */
export const addDays = (day: string, n: number) => {
  const d = new Date(`${day}T12:00:00Z`)
  d.setUTCDate(d.getUTCDate() + n)
  return d.toISOString().slice(0, 10)
}
export const mondayOf = (day: string) => addDays(day, -((new Date(`${day}T12:00:00Z`).getUTCDay() + 6) % 7))
const dayFmt = (o: Intl.DateTimeFormatOptions) => new Intl.DateTimeFormat('en-IN', { ...o, timeZone: 'UTC' })
const weekday = dayFmt({ weekday: 'short' }), short = dayFmt({ day: 'numeric', month: 'short' }), long = dayFmt({ weekday: 'long', day: 'numeric', month: 'long' }), full = dayFmt({ day: 'numeric', month: 'short', year: 'numeric' })
const at = (day: string) => new Date(`${day}T12:00:00Z`)
export const fmt = {
  weekday: (d: string) => weekday.format(at(d)),
  dayNum: (d: string) => at(d).getUTCDate(),
  short: (d: string) => short.format(at(d)),
  long: (d: string) => long.format(at(d)),
  full: (d: string) => full.format(at(d)),
}

export const useDay = (from: string | null, days: number) =>
  useQuery({
    queryKey: ['appointments', 'list', from ?? 'today', days],
    queryFn: () => hospital.get<Day>(`/appointments?${new URLSearchParams(from ? { from, days: String(days) } : { days: String(days) })}`),
    placeholderData: (old) => old,
  })

export const useSlots = (doctor: string, date: string) =>
  useQuery({
    queryKey: ['appointments', 'slots', doctor, date],
    queryFn: () => hospital.get<{ slots: Slot[] }>(`/appointments/slots?${new URLSearchParams({ doctor, date })}`),
    enabled: !!doctor && !!date,
  })

export const useAppt = (id: string | null) =>
  useQuery({ queryKey: ['appointments', 'one', id], queryFn: () => hospital.get<{ appointment: Appt; events: Event[] }>(`/appointments/${id}`), enabled: !!id })

const base = (import.meta.env.VITE_API_URL ?? '') + '/api/v1/app'

/** Keeps queries under key fresh: the server says when something changed; the stream reconnects by itself. */
export function useLive(path: string, key: unknown[], on = true) {
  const qc = useQueryClient()
  const k = JSON.stringify(key)
  useEffect(() => {
    if (!on || typeof EventSource === 'undefined') return
    const src = new EventSource(base + path, { withCredentials: true })
    const refresh = () => void qc.invalidateQueries({ queryKey: JSON.parse(k) as unknown[] })
    // "ready" comes on every reconnect, so a change made between two streams is read too.
    src.addEventListener('ready', refresh)
    src.addEventListener('changed', refresh)
    return () => src.close()
  }, [path, k, on, qc])
}

export const streamPath = () => `/appointments/stream${branchId() ? `?branch=${branchId()}` : ''}`

export const doctorOptions = (t: (k: 'appts.allDoctors') => string, doctors: Doctor[]): [string, string][] =>
  [['all', t('appts.allDoctors')], ...doctors.map((d): [string, string] => [d.id, `${d.name} · ${d.specialty}`])]
