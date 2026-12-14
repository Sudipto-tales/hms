import { useQuery } from '@tanstack/react-query'
import { hospital } from '../api.ts'

export type Vitals = { bp: string; pulse: string; temp: string; spo2: string; weight: string }
export type Notes = { complaint: string; history: string; exam: string; plan: string }
export type Diagnosis = { code: string; title?: string; kind: 'provisional' | 'final' }
export type PatientBrief = { id: string; mrn: string; name: string; sex: string; age: number | null; allergies: string }
export type Visit = {
  appointmentId: string; patient: PatientBrief; doctorId: string; doctor: string; startsAt: string; token: number | null
  status: 'checked_in' | 'with_doctor' | 'completed'; encounter: { id: string; status: 'open' | 'signed' } | null
}
export type Today = { visits: Visit[]; me: string; canWrite: boolean }
export type Past = { id: string; at: string; doctor: string; status: 'open' | 'signed'; diagnoses: Diagnosis[] }
export type Encounter = {
  id: string; appointmentId: string; branchId: string; status: 'open' | 'signed'; rev: number; version: number; patient: PatientBrief; doctor: string
  vitals: Vitals; notes: Notes; diagnoses: Diagnosis[]; signedAt: string | null; signedBy: string
  addenda: { version: number; body: string; by: string; at: string }[]; past: Past[]; canEdit: boolean; canAddendum: boolean; createdAt: string
}
export type Draft = { vitals: Vitals; notes: Notes; diagnoses: Diagnosis[] }

export const useToday = (mine: boolean) =>
  useQuery({ queryKey: ['encounters', 'today', mine], queryFn: () => hospital.get<Today>(`/encounters/today${mine ? '?mine=1' : ''}`) })
export const useEncounter = (id: string | null) =>
  useQuery({ queryKey: ['encounters', 'one', id], queryFn: () => hospital.get<Encounter>(`/encounters/${id}`), enabled: !!id })
export const useCodes = (q: string) =>
  useQuery({ queryKey: ['icd10', q], queryFn: () => hospital.get<{ codes: Diagnosis[] }>(`/icd10?q=${encodeURIComponent(q)}`), enabled: q.trim().length >= 2, placeholderData: (old) => old })
export const usePatientVisits = (patient: string, on: boolean) =>
  useQuery({ queryKey: ['encounters', 'patient', patient], queryFn: () => hospital.get<{ encounters: Past[] }>(`/encounters?patient=${patient}`), enabled: on })

export const draftOf = (e: Encounter): Draft => ({ vitals: { ...e.vitals }, notes: { ...e.notes }, diagnoses: e.diagnoses.map((d) => ({ ...d })) })

/** demo encounterHTML: a systolic of 140 or more gets the "above target" note. */
export const bpHigh = (bp: string) => /^1[4-9]\d|^2\d\d/.test(bp.trim())

/** The same limits as the server; values are i18n keys, keyed as the server's fields. */
export function checkVitals(v: Vitals) {
  const bad: Record<string, string> = {}
  const num = (s: string, lo: number, hi: number, whole: boolean) => {
    const t = s.trim()
    if (!t) return true
    const n = Number(t)
    return Number.isFinite(n) && n >= lo && n <= hi && (!whole || Number.isInteger(n))
  }
  const m = /^(\d{2,3})\s*\/\s*(\d{2,3})$/.exec(v.bp.trim())
  if (v.bp.trim() && (!m || +m[1] < 40 || +m[1] > 300 || +m[2] < 20 || +m[2] > 200 || +m[2] >= +m[1])) bad['vitals.bp'] = 'consult.err.bp'
  if (!num(v.pulse, 20, 250, true)) bad['vitals.pulse'] = 'consult.err.pulse'
  if (!num(v.temp, 85, 110, false)) bad['vitals.temp'] = 'consult.err.temp'
  if (!num(v.spo2, 50, 100, true)) bad['vitals.spo2'] = 'consult.err.spo2'
  if (!num(v.weight, 0.5, 400, false)) bad['vitals.weight'] = 'consult.err.weight'
  return bad
}
