import { useQuery, type QueryClient } from '@tanstack/react-query'
import type { Tone } from '../../../ui/styles.ts'
import { hospital } from '../api.ts'
import type { Kind, Schedule, Unit } from '../items/items.ts'

export type PlaceKind = 'store' | 'pharmacy' | 'ward' | 'lab'
export type Place = { id: string; branchId: string; branch: string; name: string; kind: PlaceKind; active: boolean; can: string[] }
export type Branch = { id: string; name: string; active: boolean }
export type ItemStock = {
  id: string; code: string; name: string; kind: Kind; generic: string; manufacturer: string; form: string; strength: string; schedule: Schedule
  baseUnit: string; batchTracked: boolean; gstBp: number; units: Unit[]; reorder: number; qty: number; expired: number; lastSupplier: string | null
}
export type BatchStock = { id: string; itemId: string; no: string; expiry: string | null; expired: boolean; qty: number; costE4: number; mrpE4: number; supplier: string }
export type Stock = { items: ItemStock[]; batches: BatchStock[]; today: string }
export type MoveKind = 'receive' | 'opening' | 'transfer_out' | 'transfer_in' | 'adjust' | 'count' | 'write_off' | 'supplier_return' | 'sale' | 'sale_return' | 'use' | 'use_return'
export type Move = { id: string; at: string; kind: MoveKind; itemId: string; item: string; batch: string; qty: number; balance: number; refType: string; refId: string; refNo: string; note: string; by: string }
export type TransferLine = { batchId: string; itemId: string; item: string; batchNo: string; expiry: string | null; sent: number; received: number | null; costE4: number }
export type Transfer = { id: string; number: string; fromId: string; toId: string; status: 'sent' | 'received'; note: string; sentBy: string; sentAt: string; receivedBy: string; receivedAt: string | null; lines: TransferLine[] }
export type AdjustKind = 'adjust' | 'write_off' | 'count'
export type AdjustmentLine = { batchId: string; item: string; batchNo: string; expiry: string | null; qty: number; systemQty: number; costE4: number }
export type Adjustment = {
  id: string; number: string; placeId: string; kind: AdjustKind; status: 'pending' | 'posted' | 'rejected'; reason: string; note: string; valuePaise: number
  createdBy: string; createdAt: string; decidedBy: string; decidedAt: string | null; rejectReason: string; mine: boolean; canDecide: boolean; lines: AdjustmentLine[]
}
export type Supplier = {
  id: string; name: string; gstin: string; drugLicence: string; phone: string; email: string; address: string; active: boolean; version: number
  billedPaise: number; returnedPaise: number; paidPaise: number; duePaise: number
}
export type GRN = {
  id: string; number: string; kind: 'purchase' | 'opening'; placeId: string; supplierId: string | null; poId: string | null; invoiceNo: string; invoiceDate: string | null
  taxablePaise: number; gstPaise: number; totalPaise: number; receivedBy: string; receivedAt: string
}
export type Payment = { id: string; number: string; amountPaise: number; mode: PayMode; reference: string; paidOn: string; note: string; by: string }
export type Return = { id: string; number: string; item: string; batchNo: string; qty: number; valuePaise: number; at: string }
export type PayMode = 'bank' | 'upi' | 'cheque' | 'cash'
export type POStatus = 'draft' | 'pending' | 'approved' | 'partial' | 'received' | 'cancelled'
export type POLine = { id: string; itemId: string; item: string; code: string; qty: number; unit: string; perBase: number; ratePaise: number; gstBp: number; received: number }
export type PO = {
  id: string; number: string; supplierId: string; placeId: string; status: POStatus; note: string; totalPaise: number; createdBy: string; createdAt: string
  approvedBy: string; approvedAt: string | null; cancelReason: string; version: number; mine: boolean; lines?: POLine[]
}
export type Limits = { poLimitPaise: number; adjustLimitPaise: number }

export const PLACE_KINDS: PlaceKind[] = ['store', 'pharmacy', 'ward', 'lab']
export const PAY_MODES: PayMode[] = ['bank', 'upi', 'cheque', 'cash']
export const ADJUST_REASONS = ['Damaged / broken', 'Leaked / spoiled', 'Found during cleanup', 'Wrong count earlier', 'Sample given to doctor', 'Other']
export const WRITE_OFF_REASONS = ['Expired', 'Damaged / broken', 'Leaked / spoiled', 'Recalled by maker', 'Other']
/** demo pages-shop KIND: ledger badge colours. */
export const MOVE_TONE: Record<MoveKind, Tone> = {
  receive: 'emerald', opening: 'slate', transfer_out: 'violet', transfer_in: 'teal', adjust: 'amber', count: 'amber', write_off: 'rose', supplier_return: 'rose',
  sale: 'sky', sale_return: 'teal', use: 'sky', use_return: 'teal',
}
export const PO_TONE: Record<POStatus, Tone> = { draft: 'slate', pending: 'amber', approved: 'sky', partial: 'violet', received: 'emerald', cancelled: 'slate' }
export const MOVE_KINDS = Object.keys(MOVE_TONE) as MoveKind[]

export const usePlaces = () => useQuery({ queryKey: ['stock', 'places'], queryFn: () => hospital.get<{ places: Place[]; branches: Branch[] }>('/stock/places') })
export const useStock = (place: string) =>
  useQuery({ queryKey: ['stock', 'at', place], queryFn: () => hospital.get<Stock>(`/stock?place=${place}`), enabled: !!place })
export const useLedger = (place: string, kind: string, q: string) => useQuery({
  queryKey: ['stock', 'ledger', place, kind, q], enabled: !!place, placeholderData: (old) => old,
  queryFn: () => hospital.get<{ moves: Move[] }>(`/stock/ledger?${new URLSearchParams({ place, ...(kind ? { kind } : {}), ...(q.trim() ? { q: q.trim() } : {}) })}`),
})
export const useTransfers = (place: string) =>
  useQuery({ queryKey: ['stock', 'transfers', place], enabled: !!place, queryFn: () => hospital.get<{ transfers: Transfer[] }>(`/stock/transfers?place=${place}`) })
export const useAdjustments = (place: string) =>
  useQuery({ queryKey: ['stock', 'adjustments', place], enabled: !!place, queryFn: () => hospital.get<{ adjustments: Adjustment[] }>(`/stock/adjustments?place=${place}`) })
export const useValues = () => useQuery({ queryKey: ['stock', 'values'], queryFn: () => hospital.get<{ values: { place: Place; costPaise: number; mrpPaise: number; expiredPaise: number; items: number }[] }>('/stock/values') })
export const useLimits = () => useQuery({ queryKey: ['stock', 'limits'], queryFn: () => hospital.get<{ limits: Limits; canEdit: boolean }>('/stock/limits') })
export const useSuppliers = () => useQuery({ queryKey: ['stock', 'suppliers'], queryFn: () => hospital.get<{ suppliers: Supplier[]; canEdit: boolean; canPay: boolean }>('/suppliers') })
export const useSupplier = (id: string) => useQuery({
  queryKey: ['stock', 'supplier', id],
  queryFn: () => hospital.get<{ supplier: Supplier; payments: Payment[]; returns: Return[]; grns: GRN[] }>(`/suppliers/${id}`),
})
export const usePOs = () => useQuery({ queryKey: ['stock', 'pos'], queryFn: () => hospital.get<{ orders: PO[]; canCreate: boolean; canApprove: boolean }>('/purchase-orders') })
export const usePO = (id: string) => useQuery({ queryKey: ['stock', 'po', id], queryFn: () => hospital.get<PO>(`/purchase-orders/${id}`), enabled: !!id })
export const useGRN = (id: string) => useQuery({
  queryKey: ['stock', 'grn', id],
  queryFn: () => hospital.get<{ grn: GRN; lines: { item: string; batchNo: string; expiry: string | null; qty: number; unit: string; perBase: number; ratePaise: number; mrpPaise: number; gstBp: number; taxablePaise: number; gstPaise: number }[] }>(`/stock/grns/${id}`),
})

export const refreshStock = (qc: QueryClient) => void qc.invalidateQueries({ queryKey: ['stock'] })

/** 1/100-paise money as paise, rounded. */
export const paiseOfE4 = (e4: number) => Math.round(e4 / 100)

/** Units of an item, smallest first: the base unit, then its packs. */
export const unitsOf = (x: Pick<ItemStock, 'units' | 'baseUnit'>): Unit[] => [{ name: x.baseUnit, perBase: 1 }, ...[...x.units].sort((a, b) => a.perBase - b.perBase)]

/** demo packs(): "6 strip + 3" for 93 tablets in strips of 15. Empty for items with no packs. */
export function packsText(qty: number, x: Pick<ItemStock, 'units' | 'baseUnit'>) {
  const big = [...x.units].sort((a, b) => b.perBase - a.perBase)[0]
  if (!big || qty < big.perBase) return ''
  const whole = Math.floor(qty / big.perBase), rest = qty % big.perBase
  return `${whole} ${big.name}${rest ? ` + ${rest}` : ''}`
}

export type Level = 'ok' | 'low' | 'out'
/** Only items with a reorder level count as low or out. */
export const levelOf = (x: Pick<ItemStock, 'qty' | 'reorder'>): Level => (x.reorder <= 0 ? 'ok' : x.qty === 0 ? 'out' : x.qty <= x.reorder ? 'low' : 'ok')

/** demo suggest(): bring the item to three times its reorder level, in whole smallest packs. */
export function suggest(x: Pick<ItemStock, 'qty' | 'reorder' | 'units' | 'baseUnit'>) {
  const need = Math.max(0, x.reorder * 3 - x.qty)
  const pack = unitsOf(x)[1]?.perBase ?? 1
  return Math.ceil(need / pack) * pack
}

/** Days from today (YYYY-MM-DD) to an expiry date; null: no expiry. */
export function daysTo(expiry: string | null, today: string) {
  if (!expiry) return null
  return Math.round((Date.parse(expiry.slice(0, 10)) - Date.parse(today)) / 86400000)
}

/** "MM/YY", as on a strip. */
export const mmyy = (expiry: string | null) => (expiry ? `${expiry.slice(5, 7)}/${expiry.slice(2, 4)}` : '—')

export type ExpiryBand = 'expired' | 'd30' | 'd90' | 'later' | 'none'
export function bandOf(b: Pick<BatchStock, 'expiry' | 'expired'>, today: string): ExpiryBand {
  const d = daysTo(b.expiry, today)
  if (d === null) return 'none'
  if (b.expired) return 'expired'
  return d <= 30 ? 'd30' : d <= 90 ? 'd90' : 'later'
}

/** Stock value of usable batches at cost and MRP, in paise. */
export function valueOf(batches: BatchStock[]) {
  let cost = 0, mrp = 0
  for (const b of batches) if (!b.expired) { cost += b.qty * b.costE4; mrp += b.qty * b.mrpE4 }
  return { cost: paiseOfE4(cost), mrp: paiseOfE4(mrp) }
}

/** GST half up to the paisa, as the server rounds it. */
export const taxOf = (taxable: number, bp: number) => Math.floor((taxable * bp + 5000) / 10000)

export type GrnLine = { itemId: string; poLineId?: string; batchNo: string; expiry: string; unit: string; count: string; rate: string; mrp: string; gstBp: number }

/** Totals of a goods received note, in paise; lines with bad numbers count as zero. */
export function grnTotals(lines: GrnLine[], toPaise: (s: string) => number) {
  let taxable = 0, gst = 0, mrp = 0, units = 0
  for (const l of lines) {
    const n = Number(l.count), r = toPaise(l.rate), m = toPaise(l.mrp)
    if (!Number.isInteger(n) || n < 1 || Number.isNaN(r)) continue
    taxable += n * r
    gst += taxOf(n * r, l.gstBp)
    if (!Number.isNaN(m)) mrp += n * m
    units += n
  }
  return { taxable, gst, total: taxable + gst, mrp, units }
}

/** The first month a batch may expire in: next month. "YYYY-MM". */
export function firstExpiry(now = new Date()) {
  const d = new Date(now.getFullYear(), now.getMonth() + 1, 1)
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}`
}

/** Line checks before sending, the same rules as the server; values are i18n keys. */
export function checkGrnLine(l: GrnLine, tracked: boolean, toPaise: (s: string) => number, now = new Date()) {
  const bad: Record<string, string> = {}
  const n = Number(l.count), r = toPaise(l.rate), m = l.mrp.trim() ? toPaise(l.mrp) : 0
  if (tracked) {
    if (!/^[A-Z0-9/-]{1,30}$/.test(l.batchNo.trim().toUpperCase())) bad.batchNo = 'stock.err.batch'
    if (!/^\d{4}-(0[1-9]|1[0-2])$/.test(l.expiry)) bad.expiry = 'stock.err.expiry'
    else if (l.expiry < firstExpiry(now)) bad.expiry = 'stock.err.expired'
  }
  if (!Number.isInteger(n) || n < 1 || n > 1000000) bad.count = 'stock.err.count'
  if (Number.isNaN(r) || r <= 0) bad.rate = 'stock.err.rate'
  if (Number.isNaN(m)) bad.mrp = 'stock.err.mrp'
  else if (m > 0 && r > m) bad.rate = 'stock.err.aboveMrp'
  return bad
}
