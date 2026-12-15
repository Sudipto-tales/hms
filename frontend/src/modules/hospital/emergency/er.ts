import { useQuery } from '@tanstack/react-query'
import { hospital } from '../api.ts'
import { branchId } from '../branch.ts'
import type { DoctorPick, Who } from '../beds/ipd.ts'
import type { Branch } from '../session.ts'

export type ERStatus = 'waiting' | 'resus' | 'treating' | 'admitted' | 'discharged' | 'referred' | 'lama' | 'died'
export type Outcome = 'discharged' | 'referred' | 'lama' | 'died'
export const OUTCOMES: Outcome[] = ['discharged', 'referred', 'lama', 'died']
export const ARRIVALS = ['walk_in', 'ambulance', 'police', 'referred'] as const
export type Visit = {
  id: string; number: string; patient: Who; arrival: (typeof ARRIVALS)[number]; triage: 1 | 2 | 3 | 4 | 5; complaint: string; vitals: string; mlc: boolean
  status: ERStatus; bayId: string | null; bay: string; doctorId: string | null; doctor: string; note: string; arrivedAt: string; closedAt: string | null
}
export type Bay = { id: string; name: string; active: boolean }
export type ERBoard = {
  branch: Branch; active: Visit[]; closed: Visit[]; bays: Bay[]; doctors: DoctorPick[]; oncallId: string | null; oncall: string
  doorToDoctorMin: number | null; canAdmit: boolean; canRegister: boolean; canMerge: boolean
}

const q = () => (branchId() ? `?branch=${branchId()}` : '')
export const useER = () => useQuery({ queryKey: ['er'], queryFn: () => hospital.get<ERBoard>(`/er${q()}`) })
export const erStream = () => `/er/stream${q()}`

/** demo TRI and EST: triage colours and labels. */
export const TRI: Record<number, { tone: 'rose' | 'amber' | 'emerald' | 'sky'; solid: string }> = {
  1: { tone: 'rose', solid: 'bg-rose-600' }, 2: { tone: 'amber', solid: 'bg-amber-500' }, 3: { tone: 'amber', solid: 'bg-amber-500' },
  4: { tone: 'emerald', solid: 'bg-emerald-600' }, 5: { tone: 'sky', solid: 'bg-sky-600' },
}
export const EST: Record<ERStatus, 'amber' | 'rose' | 'sky' | 'violet' | 'emerald' | 'slate'> = {
  waiting: 'amber', resus: 'rose', treating: 'sky', admitted: 'violet', discharged: 'emerald', referred: 'sky', lama: 'amber', died: 'slate',
}

/** Board order, as the server's: priority, then arrival. */
export const byPriority = (a: Visit, b: Visit) => a.triage - b.triage || a.arrivedAt.localeCompare(b.arrivedAt)

/** Quick registration checks, as the server's; values are i18n keys. */
export function checkRegister(v: { complaint: string; age: string; known: boolean; patientId: string }) {
  const e: Record<string, 'er.err.complaint' | 'er.err.age' | 'er.err.patient'> = {}
  if (v.complaint.trim().length < 2) e.complaint = 'er.err.complaint'
  if (!v.known && v.age.trim() !== '') {
    const n = Number(v.age)
    if (!Number.isInteger(n) || n < 0 || n > 120) e.age = 'er.err.age'
  }
  if (v.known && !v.patientId) e.patientId = 'er.err.patient'
  return e
}

export const nowTime = (iso: string) => new Date(iso).toLocaleTimeString('en-IN', { hour: '2-digit', minute: '2-digit' })

const TRI_KEYS = ['er.tri.p1', 'er.tri.p2', 'er.tri.p3', 'er.tri.p4', 'er.tri.p5'] as const
/** The i18n key of a triage level 1–5. */
export const triKey = (n: number | string) => TRI_KEYS[Math.min(5, Math.max(1, Number(n))) - 1]
