import { useQuery, type QueryClient } from '@tanstack/react-query'
import type { Tone } from '../../../ui/styles.ts'
import { hospital } from '../api.ts'
import type { PatientBrief } from '../lab/lab.ts'

export type Modality = 'xray' | 'ct' | 'mri' | 'usg' | 'other'
export type Status = 'scheduled' | 'scanning' | 'awaiting_report' | 'reported' | 'cancelled'
export type Study = {
  id: string; number: string; patient: PatientBrief; encounterId: string | null; modality: Modality; study: string; contrast: boolean
  priority: 'routine' | 'urgent'; slotAt: string; room: string; note: string; status: Status; orderedBy: string; outside: boolean
  cancelReason: string; orderedAt: string; updatedAt: string; critical: boolean; version: number
}
export type Worklist = { orders: Study[]; canWork: boolean; canReport: boolean; canOrder: boolean }
export type Image = { id: string; type: string; uploadedBy: string; uploadedAt: string }
export type Report = { id: string; version: number; findings: string; impression: string; critical: boolean; reason: string; signedBy: string; signedAt: string }
export type Detail = { order: Study; images: Image[]; reports: Report[]; canWork: boolean; canReport: boolean }
export type Sheet = {
  hospital: { name: string; legalName: string; regNo: string; phone: string; email: string; address: string }
  order: Study; report: Report | null; versions: number; images: number; link?: string; firstSigned: string | null
}
export type Form = { services: { id: string; code: string; name: string; pricePaise: number }[]; doctors: { id: string; name: string }[]; billing: boolean; rooms: Record<Modality, string> }
export type Critical = { reportId: string; order: Study; impression: string; at: string }

/** demo pages-care renderRad: the four modalities with tiles; Other is ours. */
export const MODALITIES: Modality[] = ['xray', 'ct', 'mri', 'usg', 'other']
export const TILES: Modality[] = ['xray', 'ct', 'mri', 'usg']
/** demo RAD: status colours. */
export const TONE: Record<Status, Tone> = { scheduled: 'amber', scanning: 'violet', awaiting_report: 'sky', reported: 'emerald', cancelled: 'slate' }
export const MAX_IMAGES = 12
export const IMAGE_BYTES = 10 << 20

export const useWorklist = () => useQuery({ queryKey: ['rad', 'worklist'], queryFn: () => hospital.get<Worklist>('/radiology/worklist') })
export const useStudy = (id: string) => useQuery({ queryKey: ['rad', 'study', id], queryFn: () => hospital.get<Detail>(`/radiology/orders/${id}`) })
export const useSheet = (id: string) => useQuery({ queryKey: ['rad', 'sheet', id], queryFn: () => hospital.get<Sheet>(`/radiology/orders/${id}/report`) })
export const useForm = () => useQuery({ queryKey: ['rad', 'form'], queryFn: () => hospital.get<Form>('/radiology/form') })
export const useCriticals = () => useQuery({ queryKey: ['rad', 'critical'], queryFn: () => hospital.get<{ criticals: Critical[]; canAck: boolean }>('/radiology/critical') })
export const useStudiesOf = (by: 'patient' | 'encounter', id: string, on = true) =>
  useQuery({ queryKey: ['rad', by, id], queryFn: () => hospital.get<{ orders: Study[] }>(`/radiology/orders?${by}=${id}`), enabled: on })

export const refreshRad = (qc: QueryClient) => {
  void qc.invalidateQueries({ queryKey: ['rad'] })
  void qc.invalidateQueries({ queryKey: ['billing'] })
}

/** Unfinished first, urgent first, then by slot. */
export function sortStudies(list: Study[]) {
  const done = (x: Study) => (x.status === 'reported' || x.status === 'cancelled' ? 1 : 0)
  return [...list].sort((a, b) => done(a) - done(b) || (b.priority === 'urgent' ? 1 : 0) - (a.priority === 'urgent' ? 1 : 0) || a.slotAt.localeCompare(b.slotAt))
}

/** "2026-12-21T16:00" from a datetime-local input, as an instant in this browser's zone. */
export const slotOf = (local: string) => (local ? new Date(local).toISOString() : '')

/** A datetime-local value for now rounded up to the next quarter hour. */
export function nextSlot(now = new Date()) {
  const d = new Date(now)
  d.setSeconds(0, 0)
  d.setMinutes(Math.ceil((d.getMinutes() + 1) / 15) * 15)
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`
}

export type OrderForm = { modality: Modality; study: string; tariffId: string; contrast: boolean; priority: 'routine' | 'urgent'; slot: string; room: string; note: string }

/** The same rules as the server; values are i18n keys. */
export function checkOrder(f: OrderForm, billing: boolean, now = new Date()) {
  const bad: Record<string, string> = {}
  if (!f.study.trim()) bad.study = 'common.required'
  else if ([...f.study.trim()].length > 80) bad.study = 'rad.err.study'
  if (billing && !f.tariffId) bad.tariffId = 'rad.err.service'
  const at = f.slot ? new Date(f.slot).getTime() : NaN
  if (Number.isNaN(at)) bad.slotAt = 'rad.err.slot'
  else if (at < now.getTime() - 86400000 || at > now.getTime() + 90 * 86400000) bad.slotAt = 'rad.err.slotRange'
  return bad
}

export type SignForm = { findings: string; impression: string; critical: boolean; reason: string }
export function checkSign(f: SignForm, later: boolean) {
  const bad: Record<string, string> = {}
  if (!f.findings.trim()) bad.findings = 'rad.err.findings'
  if (!f.impression.trim()) bad.impression = 'rad.err.impression'
  if (later && !f.reason.trim()) bad.reason = 'rad.err.reason'
  return bad
}
