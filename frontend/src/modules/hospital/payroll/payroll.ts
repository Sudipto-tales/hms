import { useQuery } from '@tanstack/react-query'
import { rupeesOf, toPaise } from '../../../lib/money.ts'
import { hospital } from '../api.ts'
import { addMonths } from '../hr/hr.ts'
import type { JobType } from '../staff/staff.ts'

export type Slip = {
  userId: string; code: string; name: string; jobType: JobType; days: number; lopHalves: number
  basic: number; hra: number; special: number; gross: number; lop: number; earned: number; pf: number; esi: number; pt: number; tds: number; net: number
  employerPf: number; employerEsi: number; pan: string; uan: string; esiNo: string; bankName: string; last4: string
}
/** absentHalves and countedHalves: what attendance says; reason: why HR counts otherwise. */
export type Line = Slip & { absentHalves: number; countedHalves: number; reason: string }
export type MySlip = Slip & { month: string }
export type RunStatus = 'processed' | 'approved' | 'published'
export type Step = { by: string; at: string }
export type Skip = { userId: string; code: string; name: string; why: 'no_salary' | 'no_last_day' }
export type Month = {
  month: string; status: 'draft' | RunStatus | 'closed'; runs: { month: string; status: RunStatus }[]; next: string[]
  processed: Step | null; approved: Step | null; published: Step | null; sameBy: boolean; everywhere: string[]; attendance: boolean; reviewedBy: string; lines: Line[]; skipped: Skip[]
}
export type Salary = { from: string; basic: number; hra: number; special: number; pf: boolean; esi: boolean; updatedAt: string }
export type Person = { userId: string; code: string; name: string; jobType: JobType; employed: boolean; salary: Salary | null; hasPan: boolean; last4: string; lastDay: string }
export type Profile = { pan: string; uan: string; esiNo: string; bankName: string; ifsc: string; last4: string; lastDay: string; openingGross: number; openingTds: number }
export type Detail = { code: string; name: string; joined: string; employed: boolean; from: string; year: number; history: Salary[]; profile: Profile }
/** Money in paise, rates in hundredths of a percent; upTo 0: no limit. */
export type Band = { upTo: number; rate: number }
export type Rates = {
  pfOn: boolean; pfEmployee: number; pfEmployer: number; pfCap: number; esiOn: boolean; esiEmployee: number; esiEmployer: number; esiCap: number
  ptOn: boolean; pt: { upTo: number; amount: number }[]; tdsOn: boolean; tds: Band[]; stdDeduction: number; rebateUpTo: number; surcharge: Band[]; cess: number
}

// Under 'hr', so that a change to attendance, leave or pay refreshes them all.
export const useMonth = (month: string) => useQuery({ queryKey: ['hr', 'pay', 'month', month], queryFn: () => hospital.get<Month>(`/payroll${month && `?month=${month}`}`) })
export const useSalaries = () => useQuery({ queryKey: ['hr', 'pay', 'salaries'], queryFn: () => hospital.get<{ people: Person[] }>('/salaries') })
export const useSalary = (id: string) => useQuery({ queryKey: ['hr', 'pay', 'salary', id], gcTime: 0, queryFn: () => hospital.get<Detail>(`/salaries/${id}`) })
export const useRates = () => useQuery({ queryKey: ['hr', 'pay', 'rates'], gcTime: 0, queryFn: () => hospital.get<{ rates: Rates; reviewedBy: string; reviewedOn: string; canEdit: boolean }>('/payroll/settings') })
export const useMySlips = () => useQuery({ queryKey: ['hr', 'pay', 'mine'], queryFn: () => hospital.get<{ slips: MySlip[] }>('/me/payslips') })

export const STEPS = ['draft', 'processed', 'approved', 'published'] as const
export const sum = (lines: Line[], of: (l: Line) => number) => lines.reduce((n, l) => n + of(l), 0)
export const deductions = (l: Slip) => l.pf + l.esi + l.pt + l.tds
export const paidDays = (l: Slip) => l.days - l.lopHalves / 2

/** The months a salary may start in, the earliest first. */
export function startMonths(now: string, from: string) {
  const first = from > addMonths(now, -12) ? from : addMonths(now, -12)
  const out: string[] = []
  for (let m = first; m <= addMonths(now, 12); m = addMonths(m, 1)) out.push(m)
  return out
}

/** A new salary starts with the first month that can still be run; a raise, this month. */
export const firstMonth = (now: string, d: Pick<Detail, 'from' | 'history'>) => {
  const open = d.from || (d.history.length ? now : addMonths(now, -2))
  return d.history.length && open < now ? now : open
}

/** Whole rupees typed in a form, as paise; empty is 0. Anything else: NaN. */
export const wholeRupees = (s: string) => {
  const n = s.trim() ? toPaise(s) : 0
  return n % 100 === 0 ? n : Number.NaN
}
/** "0.75" % ↔ 75. */
export const rateOf = (s: string) => toPaise(s)
export const showRate = (n: number) => rupeesOf(n)

export type TableRow = { upTo: string; value: string }
/** What is wrong with a table of limits, as a key of payroll.err; '' when it is right. */
export function tableError(rows: TableRow[], value: (s: string) => number, most: number) {
  let before = 0
  for (const [i, r] of rows.entries()) {
    const up = wholeRupees(r.upTo), v = value(r.value)
    if (i < rows.length - 1 && !(up > before)) return 'rising'
    if (!(v >= 0 && v <= most)) return 'value'
    before = up
  }
  return ''
}
export const limits = (rows: TableRow[]) => rows.map((r, i) => (i === rows.length - 1 ? 0 : wholeRupees(r.upTo)))
