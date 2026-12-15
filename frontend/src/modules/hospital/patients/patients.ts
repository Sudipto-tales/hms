import { useQuery } from '@tanstack/react-query'
import { hospital } from '../api.ts'

export type Sex = 'F' | 'M' | 'O'
export type Row = { id: string; mrn: string; name: string; sex: Sex; age: number | null; phone: string; homeBranchId: string; registered: string; insurance: string; consent: boolean }
export type List = { patients: Row[]; canRegister: boolean; short?: boolean }
export type Counts = { total: number; thisMonth: number; insured: number; noConsent: number }
export type Purpose = 'care' | 'share' | 'marketing'
export type Consent = { purpose: Purpose; grantedAt: string; withdrawnAt: string | null }
export type IdKind = 'aadhaar' | 'abha' | 'voter' | 'passport'
export type Patient = {
  id: string; mrn: string; name: string; dob: string | null; age: number | null; sex: Sex; blood: string | null; phone: string; address: string
  allergies: string; chronic: string; homeBranchId: string; registered: string; version: number
  idProof: { kind: IdKind; last4: string } | null; kin: { name: string; relation: string; phone: string } | null
  insurance: { payer: string; policy: string } | null; consents: Consent[]; canEdit: boolean
  temporary?: boolean; mergedInto?: string | null; canMerge?: boolean
}
export type Match = { id: string; mrn: string; name: string; age: number | null; sex: Sex }
export type Filter = 'all' | 'insured' | 'noconsent'

export const usePatients = (q: string, filter: Filter) =>
  useQuery({ queryKey: ['patients', 'list', q, filter], queryFn: () => hospital.get<List>(`/patients?${new URLSearchParams({ q, filter })}`), placeholderData: (old) => old })
export const useCounts = () => useQuery({ queryKey: ['patients', 'counts'], queryFn: () => hospital.get<Counts>('/patients/counts') })
export const usePatient = (id: string | undefined) =>
  useQuery({ queryKey: ['patients', 'one', id], queryFn: () => hospital.get<Patient>(`/patients/${id}`), enabled: !!id })

export const BLOOD = ['A+', 'A-', 'B+', 'B-', 'O+', 'O-', 'AB+', 'AB-'] as const
export const ID_KINDS: IdKind[] = ['aadhaar', 'abha', 'voter', 'passport']
/** demo renderRegister's payers; the payer list itself comes with insurance (TPA). */
export const PAYERS = ['Star Health', 'HDFC Ergo', 'Niva Bupa', 'PM-JAY', 'CGHS']

export const live = (p: Pick<Patient, 'consents'>, purpose: Purpose) => p.consents.some((c) => c.purpose === purpose && !c.withdrawnAt)
export const toneOf = (sex: Sex): 'rose' | 'sky' => (sex === 'F' ? 'rose' : 'sky')
export const digits = (s: string) => s.replace(/\D/g, '')

/** India mobile, as the server reads it: an optional +91 or 0, then 10 digits from 6. */
export const mobileOk = (s: string) => /^(\+?91|0)?[6-9]\d{9}$/.test(s.replace(/[\s-]/g, ''))

const ID_RULES: Record<IdKind, RegExp> = { aadhaar: /^[2-9]\d{11}$/, abha: /^\d{14}$/, voter: /^[A-Z]{3}\d{7}$/, passport: /^[A-Z]\d{7}$/ }
export const idOk = (kind: IdKind, n: string) => ID_RULES[kind].test(n.replace(/[\s-]/g, '').toUpperCase())

export type Form = {
  name: string; phone: string; dob: string; sex: string; blood: string; idType: string; idNumber: string; address: string
  kinName: string; kinRelation: string; kinPhone: string; allergies: string; chronic: string; payer: string; policy: string
}
export const blank: Form = { name: '', phone: '', dob: '', sex: '', blood: '', idType: '', idNumber: '', address: '', kinName: '', kinRelation: '', kinPhone: '', allergies: '', chronic: '', payer: '', policy: '' }

type ErrKey = `patients.err.${'required' | 'phone' | 'dob' | 'id' | 'kinName' | 'payer' | 'consent'}`

/** Client checks before sending; the server checks again. keepId: editing with the number on file. */
export function check(f: Form, today: string, keepId = false) {
  const e: Partial<Record<keyof Form | 'consent', ErrKey>> = {}
  if (!f.name.trim()) e.name = 'patients.err.required'
  if (!f.phone.trim()) e.phone = 'patients.err.required'
  else if (!mobileOk(f.phone)) e.phone = 'patients.err.phone'
  if (!f.sex) e.sex = 'patients.err.required'
  if (f.dob && (f.dob > today || f.dob < '1900-01-01')) e.dob = 'patients.err.dob'
  if (f.idType && !(keepId && !f.idNumber.trim()) && !idOk(f.idType as IdKind, f.idNumber)) e.idNumber = 'patients.err.id'
  if (f.kinPhone.trim() && !mobileOk(f.kinPhone)) e.kinPhone = 'patients.err.phone'
  if (!f.kinName.trim() && (f.kinPhone.trim() || f.kinRelation.trim())) e.kinName = 'patients.err.kinName'
  if (!f.payer && f.policy.trim()) e.payer = 'patients.err.payer'
  return e
}

export const formOf = (p: Patient): Form => ({
  name: p.name, phone: p.phone, dob: p.dob ?? '', sex: p.sex, blood: p.blood ?? '', idType: p.idProof?.kind ?? '', idNumber: '', address: p.address,
  kinName: p.kin?.name ?? '', kinRelation: p.kin?.relation ?? '', kinPhone: p.kin?.phone ?? '', allergies: p.allergies, chronic: p.chronic,
  payer: p.insurance?.payer ?? '', policy: p.insurance?.policy ?? '',
})

export const todayIn = (now = new Date()) => new Intl.DateTimeFormat('en-CA', { timeZone: 'Asia/Kolkata' }).format(now)
