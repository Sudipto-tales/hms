import { useQuery, type QueryClient } from '@tanstack/react-query'
import { hospital } from '../api.ts'
import type { Schedule, Unit } from '../items/items.ts'

export type Counter = { id: string; name: string; branchId: string; locationId: string; status: 'active' | 'paused'; own: boolean }
export type ShelfBatch = { id: string; no: string; expiry: string | null; qty: number; mrpE4: number }
export type ShelfItem = {
  id: string; code: string; name: string; generic: string; manufacturer: string; strength: string; form: string; schedule: Schedule; barcode: string
  baseUnit: string; gstBp: number; units: Unit[]; qty: number; batches: ShelfBatch[]
}
export type Method = 'cash' | 'upi' | 'card'
export type Pay = { method: Method; amountPaise: number; reference: string }
/** A line as the counter builds it; the server picks batches earliest expiry first. */
export type CartLine = { item: ShelfItem; qty: number; discountBp: number }
export type SaleLine = {
  position: number; itemId: string; name: string; hsn: string; schedule: string; batchNo: string; expiry: string | null; qty: number; mrpE4: number
  discountBp: number; gstBp: number; amountPaise: number; taxablePaise: number; taxPaise: number; returned: number
}
export type Sale = {
  id: string; number: string; pharmacyId: string; kind: 'pos' | 'rx'; settle: 'counter' | 'charges'; prescriptionId: string | null; patientId: string | null
  customer: string; prescriber: string; prescriberReg: string; grossPaise: number; discountPaise: number; taxablePaise: number; taxPaise: number
  roundPaise: number; totalPaise: number; paidPaise: number; refundedPaise: number; returnedPaise: number; soldBy: string; soldAt: string
  lines?: SaleLine[]; money?: { kind: 'payment' | 'refund'; method: Method; amountPaise: number; reference: string; at: string }[]
  returns?: { id: string; number: string; reason: string; totalPaise: number; by: string; at: string }[]
}
export type SaleView = { sale: Sale; pharmacy: string; letterhead: { name: string; regNo: string; phone: string; address: string } }
export type RxLine = { itemId: string; drug: string; frequency: string; duration: string; note: string }
export type Rx = {
  id: string; number: string; branchId: string; kind: 'typed' | 'scan'; status: 'issued' | 'sent' | 'dispensed'
  patient: { id: string; mrn: string; name: string; sex: string; age: number | null; allergies: string }
  doctor: string; doctorRegNo: string; outside: boolean; diagnosis: string; advice: string; lines: RxLine[]; pages: number; createdAt: string
}
export type Queued = Rx & { sentHere: boolean; sentAt: string | null }
export type Held = { id: string; label: string; lines: { itemId: string; qty: number; discountBp: number }[]; by: string; at: string }
export type H1Row = { at: string; saleId: string; saleNo: string; patient: string; phone: string; prescriber: string; prescriberReg: string; item: string; schedule: string; batchNo: string; qty: number }
export type Pharmacy = {
  id: string; name: string; branchId: string; locationId: string; location: string; counterUserId: string | null; counter: string; status: 'active' | 'paused'
  pauseReason: string; version: number; todaySales: number; todayPaise: number; monthSales: number; monthPaise: number; monthChargedPaise: number; monthRefundPaise: number
}

export const METHODS: Method[] = ['cash', 'upi', 'card']
export const RX_SCHEDULES: Schedule[] = ['g', 'h', 'h1', 'x']
export const needsRx = (s: Schedule) => RX_SCHEDULES.includes(s)
export const needsRegister = (s: Schedule) => s === 'h1' || s === 'x'

const halfUp = (n: number, d: number) => Math.floor((n + Math.floor(d / 2)) / d)

/** The same sums as the server (internal/pharmacy/money.go): MRP includes GST. */
export function lineMoney(qty: number, mrpE4: number, discountBp: number, gstBp: number) {
  const gross = halfUp(qty * mrpE4, 100)
  const discount = halfUp(gross * discountBp, 10000)
  const amount = gross - discount
  const taxable = halfUp(amount * 10000, 10000 + gstBp)
  return { gross, discount, amount, taxable, tax: amount - taxable }
}

/** Splits qty over batches earliest expiry first, as the server will; short is what is missing. */
export function fefo(batches: ShelfBatch[], qty: number) {
  const out: { batch: ShelfBatch; qty: number }[] = []
  let left = qty
  for (const b of batches) {
    if (left <= 0) break
    const n = Math.min(left, b.qty)
    out.push({ batch: b, qty: n })
    left -= n
  }
  return { parts: out, short: Math.max(left, 0) }
}

/** Preview of a cart: what the slip will say. Lines of one item share its batches in order. */
export function cartTotals(lines: CartLine[], toRupee = true) {
  let gross = 0, discount = 0, taxable = 0, tax = 0
  const used = new Map<string, number>()
  const short: string[] = []
  for (const l of lines) {
    const before = used.get(l.item.id) ?? 0
    used.set(l.item.id, before + l.qty)
    const all = fefo(l.item.batches, before + l.qty)
    if (all.short > 0) short.push(l.item.name)
    let skip = before
    for (const p of all.parts) {
      const n = Math.min(p.qty, Math.max(p.qty - skip, 0))
      skip = Math.max(skip - p.qty, 0)
      if (n <= 0) continue
      const m = lineMoney(n, p.batch.mrpE4, l.discountBp, l.item.gstBp)
      gross += m.gross; discount += m.discount; taxable += m.taxable; tax += m.tax
    }
  }
  const raw = taxable + tax
  const total = toRupee ? halfUp(raw, 100) * 100 : raw
  return { gross, discount, taxable, tax, round: total - raw, total, short }
}

/** demo pages-pharmacy qtyOf: tablets for "1-0-1" over "5 days"; SOS gives 6. */
export function qtyOf(frequency: string, duration: string) {
  if (/sos/i.test(frequency)) return 6
  const perDay = frequency.split('-').reduce((a, b) => a + (Number.parseFloat(b) || 0), 0)
  const days = Number.parseInt(duration, 10)
  const n = Math.round((perDay || 1) * (Number.isNaN(days) ? 5 : days) * (/week/i.test(duration) ? 7 : /month/i.test(duration) ? 30 : 1))
  return Math.max(1, Math.min(n, 1000))
}

/** Price of one base unit in paise. */
export const unitPaise = (mrpE4: number) => mrpE4 / 100

export const usePharmacyCounters = () => useQuery({ queryKey: ['pharmacy', 'counters'], queryFn: () => hospital.get<{ pharmacies: Counter[] }>('/pharmacy/counters') })
const at = (id: string) => (id ? `pharmacy=${id}` : '')
export const useShelf = (pharmacy: string, q: string) => useQuery({
  queryKey: ['pharmacy', 'shelf', pharmacy, q], enabled: !!pharmacy, placeholderData: (old) => old,
  queryFn: () => hospital.get<{ items: ShelfItem[] }>(`/pharmacy/shelf?${at(pharmacy)}&q=${encodeURIComponent(q)}`),
})
export const useHeld = (pharmacy: string) => useQuery({
  queryKey: ['pharmacy', 'held', pharmacy], enabled: !!pharmacy, queryFn: () => hospital.get<{ held: Held[] }>(`/pharmacy/held?${at(pharmacy)}`),
})
export const useQueue = (pharmacy: string) => useQuery({
  queryKey: ['pharmacy', 'queue', pharmacy], enabled: !!pharmacy, queryFn: () => hospital.get<{ queue: Queued[] }>(`/pharmacy/queue?${at(pharmacy)}`),
})
export const useRxForDispense = (pharmacy: string, id: string) => useQuery({
  queryKey: ['pharmacy', 'rx', pharmacy, id], enabled: !!pharmacy && !!id,
  queryFn: () => hospital.get<{ prescription: Rx; shelf: ShelfItem[]; saleId: string | null }>(`/pharmacy/rx/${id}?${at(pharmacy)}`),
})
export const useSales = (pharmacy: string, day: string, q: string) => useQuery({
  queryKey: ['pharmacy', 'sales', pharmacy, day, q], enabled: !!pharmacy, placeholderData: (old) => old,
  queryFn: () => hospital.get<{ sales: Sale[]; money: Record<'payment' | 'refund', Partial<Record<Method, number>>>; day: string }>(
    `/pharmacy/sales?${at(pharmacy)}&day=${day}&q=${encodeURIComponent(q.trim())}`),
})
export const useSale = (id: string) => useQuery({ queryKey: ['pharmacy', 'sale', id], enabled: !!id, queryFn: () => hospital.get<SaleView>(`/pharmacy/sales/${id}`) })
export const useH1 = (pharmacy: string, from: string, to: string) => useQuery({
  queryKey: ['pharmacy', 'h1', pharmacy, from, to], enabled: !!pharmacy,
  queryFn: () => hospital.get<{ rows: H1Row[]; from: string; to: string }>(`/pharmacy/h1?${at(pharmacy)}&from=${from}&to=${to}`),
})
export const usePharmacies = () => useQuery({
  queryKey: ['pharmacies'],
  queryFn: () => hospital.get<{ pharmacies: Pharmacy[]; places: { id: string; name: string; branchId: string; used: boolean }[]; people: { id: string; name: string }[] }>('/pharmacies'),
})
export const refreshPharmacy = (qc: QueryClient) => {
  void qc.invalidateQueries({ queryKey: ['pharmacy'] })
  void qc.invalidateQueries({ queryKey: ['pharmacies'] })
  void qc.invalidateQueries({ queryKey: ['stock'] })
}
