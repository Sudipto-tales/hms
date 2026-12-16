import { useQuery, type QueryClient } from '@tanstack/react-query'
import type { Tone } from '../../../ui/styles.ts'
import { hospital } from '../api.ts'
import type { Unit } from '../items/items.ts'
import { can, type Me } from '../session.ts'

export type DeptPlace = { id: string; branchId: string; branch: string; name: string; kind: 'store' | 'pharmacy' | 'ward' | 'lab'; active: boolean; can: string[] }
export type ShelfItem = { id: string; code: string; name: string; strength: string; baseUnit: string; units: Unit[]; chargeable: boolean; qty: number }
export type RequestStatus = 'open' | 'partial' | 'issued' | 'declined' | 'cancelled'
export type RequestLine = { itemId: string; item: string; unit: string; units: Unit[]; qty: number; issued: number }
export type IssueLine = { batchId: string; item: string; batchNo: string; expiry: string | null; sent: number; received: number | null }
export type Issue = { id: string; number: string; sentAt: string; received: boolean; lines: IssueLine[] }
export type ItemRequest = {
  id: string; number: string; placeId: string; fromId: string; urgent: boolean; note: string; status: RequestStatus; closeReason: string
  by: string; at: string; lines: RequestLine[]; issues: Issue[]
}
export type Usage = {
  id: string; number: string; placeId: string; patientId: string | null; patient: string; mrn: string; note: string; by: string; at: string
  reversed: boolean; reverseReason: string; lines: { item: string; unit: string; qty: number; chargePaise: number }[]
}
export type ReportRow = { placeId: string; itemId: string; item: string; unit: string; qty: number; onPatients: number; costPaise: number; chargedPaise: number }

export const REQUEST_TONE: Record<RequestStatus, Tone> = { open: 'amber', partial: 'violet', issued: 'emerald', declined: 'rose', cancelled: 'slate' }

export const useDeptPlaces = () => useQuery({ queryKey: ['dept', 'places'], queryFn: () => hospital.get<{ places: DeptPlace[] }>('/department/places') })
export const useRequests = (on: boolean) => useQuery({ queryKey: ['dept', 'requests'], enabled: on, queryFn: () => hospital.get<{ requests: ItemRequest[] }>('/department/requests') })
export const useShelf = (place: string, q: string) => useQuery({
  queryKey: ['dept', 'shelf', place, q], enabled: !!place && q.length >= 2, queryFn: () => hospital.get<{ items: ShelfItem[] }>(`/department/shelf?${new URLSearchParams({ place, q })}`),
})
export const useShelfOf = (place: string, ids: string[]) => useQuery({
  queryKey: ['dept', 'shelf', place, 'ids', ...ids], enabled: !!place && ids.length > 0, gcTime: 0, queryFn: () => hospital.get<{ items: ShelfItem[] }>(`/department/shelf?place=${place}&ids=${ids.join(',')}`),
})
export const useUsages = (by: { place?: string; patient?: string }, on = true) => useQuery({
  queryKey: ['dept', 'usages', by.place ?? '', by.patient ?? ''], enabled: on, placeholderData: (old) => old,
  queryFn: () => { const q = new URLSearchParams({ ...(by.place ? { place: by.place } : {}), ...(by.patient ? { patient: by.patient } : {}) }).toString(); return hospital.get<{ usages: Usage[] }>(`/department/usages${q ? `?${q}` : ''}`) },
})
export const useReport = (from: string, to: string) => useQuery({
  queryKey: ['dept', 'report', from, to], enabled: !!from && !!to && from <= to, placeholderData: (old) => old, queryFn: () => hospital.get<{ rows: ReportRow[] }>(`/department/report?from=${from}&to=${to}`),
})

export function refreshDept(qc: QueryClient) {
  void qc.invalidateQueries({ queryKey: ['dept'] })
  void qc.invalidateQueries({ queryKey: ['stock'] })
}

export const isDept = (p: Pick<DeptPlace, 'kind'>) => p.kind === 'ward' || p.kind === 'lab'

/** May record uses: for the buttons on the bed board and the lab worklist. */
export const canUse = (me: Pick<Me, 'modules' | 'perms'>) => me.modules.department_use === 'on' && can(me, 'item:use')

/** The place to start with: the ward of that name, else the wanted kind at this branch, else the first. */
export function pickPlace(places: DeptPlace[], branch: string | null | undefined, want: { name?: string; kind?: 'ward' | 'lab' } = {}) {
  const here = places.filter((p) => p.branchId === branch)
  const named = want.name?.trim().toLowerCase()
  return (named && here.find((p) => p.name.trim().toLowerCase() === named)) || here.find((p) => p.kind === want.kind) || here[0] || places[0]
}

export type Line = { item: ShelfItem; count: string; perBase: number }

/** A line in base units; NaN when the number isn't a whole one above zero. */
export const qtyOf = (l: Pick<Line, 'count' | 'perBase'>) => (/^[1-9]\d{0,6}$/.test(l.count.trim()) ? Number(l.count) * l.perBase : NaN)
