import { useQuery, type QueryClient } from '@tanstack/react-query'
import { hospital } from '../api.ts'
import { branchId } from '../branch.ts'
import type { Branch } from '../session.ts'

export type Who = { id: string; mrn: string; name: string; sex: string; age: number | null; allergies: string; temporary: boolean }
export type DischargeKind = 'recovered' | 'referred' | 'lama' | 'died'
export const DISCHARGE_KINDS: DischargeKind[] = ['recovered', 'referred', 'lama', 'died']
export type Admission = {
  id: string; number: string; patient: Who; bedId: string; bed: string; ward: string; doctorId: string; doctor: string; reason: string
  status: 'admitted' | 'advised' | 'discharged'; dischargeKind: DischargeKind | null; admittedAt: string; advisedAt: string | null
  dischargedAt: string | null; days: number; version: number
}
export type DoctorPick = { id: string; name: string; specialty: string }
export type Admissions = { branch: Branch; admitted: Admission[]; discharged: Admission[]; doctors: DoctorPick[]; canSign: boolean }
export type Summary = {
  version: number; diagnosis: string; course: string; procedures: string; condition: string; medications: string; advice: string
  followUp: string; changeReason: string; signedBy: string; signedAt: string
}
export type Letterhead = { LegalName: string; RegNo: string; Phone: string; Email: string; Address: string }
export type AdmissionDetail = {
  admission: Admission; stays: { bed: string; ward: string; from: string; to: string | null; reason: string }[]
  bedDays: { day: string; ward: string; pricePaise: number | null }[]; bedTotalPaise: number
  summary: Summary | null; versions: number; canSign: boolean; letterhead: Letterhead
}

const q = () => (branchId() ? `?branch=${branchId()}` : '')
export const useAdmissions = () => useQuery({ queryKey: ['beds', 'admissions'], queryFn: () => hospital.get<Admissions>(`/admissions${q()}`) })
export const useAdmission = (id: string) => useQuery({ queryKey: ['beds', 'admission', id], queryFn: () => hospital.get<AdmissionDetail>(`/admissions/${id}`) })
export const bedStream = () => `/beds/stream${q()}`
export const refreshBeds = (qc: QueryClient) => void qc.invalidateQueries({ queryKey: ['beds'] })

/** The summary form's checks, as the server's; values are i18n keys. */
export function checkSummary(s: { diagnosis: string; changeReason: string }, versions: number) {
  const e: Record<string, 'dis.err.diagnosis' | 'dis.err.reason'> = {}
  if (s.diagnosis.trim().length < 2) e.diagnosis = 'dis.err.diagnosis'
  if (versions > 0 && s.changeReason.trim().length < 3) e.changeReason = 'dis.err.reason'
  return e
}

/** A discharge home or to another hospital needs a signed summary first (server rule). */
export const needsSummary = (k: DischargeKind) => k === 'recovered' || k === 'referred'

/** Length of stay in days as the bill counts them: calendar days, at least one. */
export function stayDays(from: string, to: string | null, now = new Date()) {
  const day = (d: Date) => new Date(d.toLocaleDateString('en-CA', { timeZone: 'Asia/Kolkata' })).getTime()
  return Math.max(1, Math.round((day(to ? new Date(to) : now) - day(new Date(from))) / 864e5))
}
