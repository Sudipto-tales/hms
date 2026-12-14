import { useQuery } from '@tanstack/react-query'
import { hospital } from '../api.ts'

export type Line = { itemId: string; drug: string; frequency: string; duration: string; note: string }
export type Rx = {
  id: string; number: string; branchId: string; kind: 'typed' | 'scan'; status: 'issued' | 'sent' | 'dispensed'
  patient: { id: string; mrn: string; name: string; sex: string; age: number | null; allergies: string }; encounterId: string | null
  doctor: string; doctorRegNo: string; doctorQualification: string; outside: boolean; diagnosis: string; advice: string
  lines: Line[]; pages: number; pageTypes: string[]; createdAt: string
}
export type List = { prescriptions: Rx[]; canWrite: boolean; canUpload: boolean }
export type Drug = { id: string; name: string; generic: string; form: string; strength: string; rx: boolean }

export const useRxList = (mine: boolean) =>
  useQuery({ queryKey: ['prescriptions', 'list', mine], queryFn: () => hospital.get<List>(`/prescriptions${mine ? '?mine=1' : ''}`) })
export const usePatientRx = (patient: string, on = true) =>
  useQuery({ queryKey: ['prescriptions', 'patient', patient], queryFn: () => hospital.get<List>(`/prescriptions?patient=${patient}`), enabled: on })
export const useRx = (id: string) => useQuery({ queryKey: ['prescriptions', 'one', id], queryFn: () => hospital.get<Rx>(`/prescriptions/${id}`) })
export const useDrugs = (q: string) =>
  useQuery({ queryKey: ['prescriptions', 'drugs', q], queryFn: () => hospital.get<{ available: boolean; drugs: Drug[] }>(`/prescriptions/drugs?q=${encodeURIComponent(q)}`), placeholderData: (old) => old })
export const useRxDoctors = (on: boolean) =>
  useQuery({ queryKey: ['prescriptions', 'doctors'], queryFn: () => hospital.get<{ doctors: { id: string; name: string }[] }>('/prescriptions/doctors'), enabled: on })

/** demo openRxComposer's choices. */
export const FREQ = ['1-0-0', '0-1-0', '0-0-1', '1-0-1', '1-1-1', '1-1-1-1', 'SOS', 'Once']
export const DUR = ['1 day', '3 days', '5 days', '7 days', '10 days', '14 days', '30 days', '90 days']
export const MAX_LINES = 30
export const MAX_PAGES = 10
export const PAGE_BYTES = 10 << 20

export const blankLine = (): Line => ({ itemId: '', drug: '', frequency: '1-0-1', duration: '5 days', note: 'After food' })

/** Words in an allergy note that point to whole drug families. */
const FAMILIES: Record<string, string[]> = {
  penicillin: ['penicillin', 'amoxi', 'ampicillin', 'cloxacillin', 'piperacillin', 'augmentin'],
  sulfa: ['sulfa', 'sulpha', 'cotrimoxazole', 'septran'],
  nsaid: ['ibuprofen', 'diclofenac', 'aspirin', 'naproxen', 'aceclofenac'],
  cephalosporin: ['cef', 'cephalexin'],
}

/** Which prescribed medicines the patient's allergy note warns about (a warning only, never a block). */
export function allergyClash(allergies: string, lines: Pick<Line, 'drug'>[]) {
  const words = allergies.toLowerCase().split(/[^a-z]+/).filter((w) => w.length >= 4)
  if (!words.length) return []
  const hints = words.flatMap((w) => [w, ...Object.entries(FAMILIES).filter(([k]) => k.startsWith(w) || w.startsWith(k)).flatMap(([, v]) => v)])
  return lines.filter((l) => l.drug && hints.some((h) => l.drug.toLowerCase().includes(h))).map((l) => l.drug)
}

/** The same checks as the server; keys as the server's fields, values i18n keys. */
export function checkRx(diagnosis: string, lines: Line[]) {
  const bad: Record<string, string> = {}
  if (!diagnosis.trim()) bad.diagnosis = 'common.required'
  if (!lines.length) bad.lines = 'rx.err.noLines'
  lines.forEach((l, i) => {
    if (!l.drug.trim()) bad[`lines.${i}.drug`] = 'rx.err.drug'
  })
  return bad
}
