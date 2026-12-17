import { useQuery } from '@tanstack/react-query'
import { createContext, useContext } from 'react'
import { createApi } from '../../lib/api.ts'
import { useMeOf, useSessionOf } from '../../lib/session.ts'
import type { Bill } from '../hospital/billing/billing.ts'
import type { Rx } from '../hospital/prescriptions/rx.ts'
import type { Modality } from '../hospital/radiology/rad.ts'

const prefix = '/api/v1/portal'
export const portal = createApi(prefix)
/** Calls that need no sign-in must not restart our idle clock. */
export const door = createApi(prefix)

export const RELATIONS = ['mother', 'father', 'spouse', 'son', 'daughter', 'brother', 'sister', 'guardian', 'other'] as const
export type Relation = (typeof RELATIONS)[number]
export type Person = {
  id: string; mrn: string; name: string; sex: string; age: number | null; blood: string | null; phone: string; allergies: string; registered: string; payer: string; kin: string; branch: string
  /** Empty: registered with the number that signed in. */
  relation: Relation | ''; linkId: string | null
}
export type Ask = { id: string; mrn: string; relation: Relation; status: 'pending' | 'rejected'; at: string }
export type Module = 'appointments' | 'prescriptions' | 'lab' | 'radiology' | 'billing'
export type Me = {
  user: { id: string }; phone: string; people: Person[]; requests: Ask[]; branches: { id: string; name: string }[]
  modules: Record<Module, 'on' | 'paused' | ''>; readOnly: boolean; idleMinutes: number
}
export const useSession = () => useSessionOf<Me>()
export const useMe = () => useMeOf<Me>()

/** Whose records are on the screen. */
export const PersonContext = createContext<{ person: Person; choose: (id: string) => void } | null>(null)
export function usePerson() {
  const p = useContext(PersonContext)
  if (!p) throw new Error('usePerson outside the portal')
  return p
}

export type Visit = {
  id: string; doctorId: string; doctor: string; specialty: string; branch: string; startsAt: string
  status: 'booked' | 'checked_in' | 'with_doctor' | 'completed' | 'no_show' | 'cancelled'; token: number | null; canChange: boolean
}
export type Doctor = { id: string; name: string; specialty: string; qualification: string; feePaise: number; branches: string[] }
export type Slot = { start: string; end: string; branch: string }
export type LabOrder = { id: string; number: string; orderedBy: string; orderedAt: string; ready: string[]; pending: string[] }
export type Study = { id: string; number: string; modality: Modality; study: string; orderedBy: string; orderedAt: string; ready: boolean }

function useOf<T>(path: string, on = true) {
  const { person } = usePerson()
  return useQuery({ queryKey: ['p', person.id, path], queryFn: () => portal.get<T>(`/p/${person.id}/${path}`), enabled: on })
}
export const useHas = (m: Module) => useMe().modules[m] !== ''
export const useVisits = (on = true) => useOf<{ appointments: Visit[] }>('appointments', on)
export const useRxs = (on = true) => useOf<{ prescriptions: Rx[] }>('prescriptions', on)
export const useLab = (on = true) => useOf<{ orders: LabOrder[] }>('lab', on)
export const useScans = (on = true) => useOf<{ studies: Study[] }>('scans', on)
export const useBills = (on = true) => useOf<{ bills: Bill[]; payOnline: boolean }>('bills', on)
export const useCard = () => useOf<{ card: Person; token: string }>('card')
export const useItem = <T>(path: string) => useOf<T>(path)
export const useDoctors = () => useQuery({ queryKey: ['doctors'], queryFn: () => portal.get<{ doctors: Doctor[]; daysAhead: number }>('/doctors') })
export const useSlots = (doctor: string, day: string) =>
  useQuery({ queryKey: ['slots', doctor, day], queryFn: () => portal.get<{ slots: Slot[] }>(`/doctors/${doctor}/slots?day=${day}`), enabled: !!doctor && !!day })

const ACTIVE = ['booked', 'checked_in', 'with_doctor']
/** Upcoming first to last; past newest first. A booked visit whose time went by is past. */
export function splitVisits(list: Visit[], now = Date.now()) {
  const up = (v: Visit) => ACTIVE.includes(v.status) && (v.status !== 'booked' || Date.parse(v.startsAt) > now)
  return { upcoming: list.filter(up).sort((a, b) => a.startsAt.localeCompare(b.startsAt)), past: list.filter((v) => !up(v)) }
}
export const isDue = (b: Pick<Bill, 'duePaise' | 'status'>) => b.duePaise > 0 && b.status !== 'credited'
export const dueOf = (bills: Bill[]) => bills.filter(isDue).reduce((s, b) => s + b.duePaise, 0)

// The hospital is in India wherever the patient's phone is.
const zone = { timeZone: 'Asia/Kolkata' } as const
const clock = new Intl.DateTimeFormat('en-IN', { ...zone, hour: 'numeric', minute: '2-digit' })
const month = new Intl.DateTimeFormat('en-IN', { ...zone, month: 'short' })
const dayNo = new Intl.DateTimeFormat('en-IN', { ...zone, day: 'numeric' })
const short = new Intl.DateTimeFormat('en-IN', { ...zone, day: 'numeric', month: 'short' })
const iso = new Intl.DateTimeFormat('en-CA', { ...zone, year: 'numeric', month: '2-digit', day: '2-digit' })
export const timeOf = (at: string) => clock.format(new Date(at))
export const monthOf = (at: string) => month.format(new Date(at))
export const dayOf = (at: string) => dayNo.format(new Date(at))
export const shortDay = (at: string) => short.format(new Date(at))
export const isoDay = (at: string | number, plus = 0) => iso.format(new Date(new Date(at).getTime() + plus * 86_400_000))

/** A 10-digit Indian mobile number however it was typed; '' when it isn't one. */
export function mobileOf(typed: string) {
  const d = typed.replace(/\D/g, '').replace(/^(?:0|91)(?=\d{10}$)/, '')
  return /^[6-9]\d{9}$/.test(d) ? d : ''
}
/** The health card's number as the server keeps it; '' when it can't be one. */
export function mrnOf(typed: string) {
  const v = typed.trim().toUpperCase()
  return /^[A-Z0-9]{1,8}-\d{6,12}$/.test(v) ? v : ''
}
