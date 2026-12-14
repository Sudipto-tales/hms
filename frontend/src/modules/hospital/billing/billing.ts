import { useQuery } from '@tanstack/react-query'
import { hospital } from '../api.ts'

export type Choices = {
  ageSex: boolean; phone: boolean; address: boolean; mrn: boolean; doctor: boolean; department: boolean; visitDate: boolean
  group: 'detail' | 'department' | 'day'; logo: boolean; signature: boolean; words: boolean; footer: boolean; diagnosis: boolean
}
export type Template = 'classic' | 'minimal' | 'modern'
export type Line = {
  chargeId: string; description: string; code: string; qty: number; ratePaise: number; discountPaise: number; exempt: boolean; taxBp: number
  taxPaise: number; amountPaise: number; day: string; department: string; doctor: string
}
export type Header = {
  hospital: { name: string; legalName: string; address: string; phone: string; email: string; gstin: string; regNo: string }
  branch: string; patient: { name: string; mrn: string; age: number | null; sex: string; phone: string; address: string }
}
export type Bill = {
  id: string; number: string; title: 'tax_invoice' | 'bill_of_supply' | 'both'; branchId: string; patientId: string
  subtotalPaise: number; discountPaise: number; taxPaise: number; cgstPaise: number; sgstPaise: number; igstPaise: number; roundPaise: number; totalPaise: number
  discountNote: string; header: Header; choices: Choices; template: Template; diagnosis: string; issuedBy: string; createdAt: string; lines: Line[]
  paidPaise: number; refundedPaise: number; duePaise: number; status: Status; creditNumber: string; payments: Payment[]
}
export type Status = 'due' | 'partial' | 'paid' | 'refunded' | 'credited'
export type Payment = { id: string; kind: 'payment' | 'refund'; method: 'upi' | 'cash' | 'card' | 'other'; amountPaise: number; reference: string; reason: string; number: string; by: string; at: string }
/** demo IST: the badge of each status. */
export const STATUS_TONE: Record<Status, 'emerald' | 'amber' | 'rose' | 'slate'> = { paid: 'emerald', partial: 'amber', due: 'rose', refunded: 'slate', credited: 'slate' }
export type Charge = {
  id: string; visitId: string | null; source: 'consultation' | 'tariff' | 'rebill' | 'lab' | 'radiology'; description: string; code: string; qty: number; ratePaise: number; exempt: boolean; taxBp: number
  status: 'unbilled' | 'billed' | 'cancelled'; branchId: string; department: string; doctor: string; visitAt: string
  cancelReason: string; cancelledBy: string; cancelledAt: string | null; billId: string | null; billNumber: string
}
export type Preset = { id: string; name: string; choices: Choices; template: Template; isDefault: boolean }
export type PatientBills = {
  rounding: 'rupee' | 'none'
  patient: { id: string; mrn: string; name: string; sex: string; age: number | null; allergies: string }
  charges: Charge[]; bills: Bill[]; presets: Preset[]; defaults: Preset; diagnoses: Record<string, string>
  can: { add: boolean; cancel: boolean; discount: boolean; diagnosis: boolean; presets: boolean }
}
export type List = { bills: Bill[]; unbilled: { patients: number; paise: number } }
export type Service = { id: string; code: string; name: string; pricePaise: number }

export const useBills = () => useQuery({ queryKey: ['bills', 'list'], queryFn: () => hospital.get<List>('/bills') })
export const useBill = (id: string) => useQuery({ queryKey: ['bills', 'one', id], queryFn: () => hospital.get<Bill>(`/bills/${id}`) })
export const usePatientBills = (id: string) => useQuery({ queryKey: ['bills', 'patient', id], queryFn: () => hospital.get<PatientBills>(`/billing/patients/${id}`) })
export const useServices = (on: boolean) => useQuery({ queryKey: ['bills', 'services'], queryFn: () => hospital.get<{ services: Service[] }>('/billing/services'), enabled: on })

/** The groups of choices, as Doc i17 lists them; locked details are not choices at all. */
export const CHOICE_GROUPS: { key: string; items: (keyof Choices)[] }[] = [
  { key: 'patient', items: ['ageSex', 'phone', 'address', 'mrn'] },
  { key: 'visit', items: ['doctor', 'department', 'visitDate'] },
  { key: 'layout', items: ['logo', 'signature', 'words', 'footer'] },
]

/** Money the way the server works it: tax per line, half up; the total to the rupee if the hospital rounds. */
export function compute(lines: { qty: number; ratePaise: number; discountPaise: number; exempt: boolean; taxBp: number }[], toRupee = true) {
  let subtotal = 0, discount = 0, tax = 0, taxed = false, free = false
  const out = lines.map((l) => {
    const gross = l.qty * l.ratePaise, amount = gross - l.discountPaise
    const t = !l.exempt && l.taxBp > 0 ? Math.floor((amount * l.taxBp + 5000) / 10000) : 0
    if (l.exempt) free = true
    else taxed = true
    subtotal += gross; discount += l.discountPaise; tax += t
    return { amountPaise: amount, taxPaise: t }
  })
  const raw = subtotal - discount + tax
  const total = toRupee ? Math.floor((raw + 50) / 100) * 100 : raw
  const title: Bill['title'] = taxed && free ? 'both' : taxed ? 'tax_invoice' : 'bill_of_supply'
  return { lines: out, subtotal, discount, tax, round: total - raw, total, title, cgst: Math.floor(tax / 2), sgst: tax - Math.floor(tax / 2) }
}

export type Row = { n: number; d: string; sub: string; code: string; q: number; r: number; a: number }

/** Bill rows as chosen: every line, or one per department or per day. */
export function rowsOf(b: Pick<Bill, 'lines' | 'choices'>): Row[] {
  const c = b.choices
  if (c.group === 'detail') {
    return b.lines.map((l, i) => ({
      n: i + 1, d: l.description, code: l.code, q: l.qty, r: l.ratePaise, a: l.amountPaise,
      sub: [c.visitDate ? l.day : '', c.doctor ? l.doctor : '', c.department ? l.department : '', l.discountPaise ? `−${(l.discountPaise / 100).toFixed(2)}` : ''].filter(Boolean).join(' · '),
    }))
  }
  const key = (l: Line) => (c.group === 'day' ? l.day : l.department || '—')
  const groups = [...new Set(b.lines.map(key))]
  return groups.map((g, i) => {
    const ls = b.lines.filter((l) => key(l) === g)
    const a = ls.reduce((s, l) => s + l.amountPaise, 0)
    return { n: i + 1, d: g, sub: `${ls.length}`, code: [...new Set(ls.map((l) => l.code).filter(Boolean))].join(', '), q: 1, r: a, a }
  })
}

/** Tax on taxable lines, by rate: what the law needs printed. */
export function taxSplit(b: Pick<Bill, 'lines'>) {
  const by = new Map<number, { code: string; amount: number; tax: number }>()
  for (const l of b.lines) {
    if (l.exempt || !l.taxBp) continue
    const x = by.get(l.taxBp) ?? { code: l.code, amount: 0, tax: 0 }
    by.set(l.taxBp, { code: x.code, amount: x.amount + l.amountPaise, tax: x.tax + l.taxPaise })
  }
  return [...by.entries()].map(([bp, x]) => ({ bp, ...x, cgst: Math.floor(x.tax / 2), sgst: x.tax - Math.floor(x.tax / 2) }))
}

export type Method = 'upi' | 'cash' | 'card' | 'other'
export const METHODS: Method[] = ['upi', 'cash', 'card', 'other']
export type Day = {
  date: string; bills: number; billedPaise: number; creditedPaise: number; inPaise: Record<Method, number>; outPaise: Record<Method, number>
  netPaise: number; cashPaise: number; duePaise: number; unbilled: { patients: number; paise: number }
  closed: { by: string; at: string; cashCountedPaise: number | null; note: string } | null
  rows: { id: string; kind: 'payment' | 'refund'; method: Method; amountPaise: number; reference: string; reason: string; number: string; by: string; at: string }[]
}
export const useDay = (date: string) => useQuery({ queryKey: ['bills', 'day', date], queryFn: () => hospital.get<Day>(`/billing/day${date ? `?date=${date}` : ''}`) })

