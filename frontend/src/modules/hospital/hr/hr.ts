import { useQuery, useQueryClient, type QueryClient } from '@tanstack/react-query'
import { Check, CircleX, type LucideIcon } from 'lucide-react'
import { ApiError, isSessionOver } from '../../../lib/api.ts'
import { toast } from '../../../ui/toast.ts'
import type { Tone } from '../../../ui/styles.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { hospital } from '../api.ts'
import type { JobType } from '../staff/staff.ts'

export type DayStatus = 'present' | 'late' | 'half' | 'absent' | 'leave' | 'off' | 'holiday' | 'waiting'
export type ShiftTone = Exclude<Tone, 'slate'>
export type Shift = { id: string; code: string; name: string; starts: string; ends: string; tone: ShiftTone; active: boolean }
export type Day = { day: string; status: DayStatus | ''; in: string; out: string; noOut: boolean; source: string; mark: string; corrected: boolean; leave: string; shift: Shift | null }
export type Row = Day & { userId: string; code: string; name: string; jobType: JobType; departmentId: string | null }
export type Status = 'pending' | 'approved' | 'rejected' | 'cancelled'
export type Correction = { id: string; userId: string; name: string; day: string; in: string; out: string; mark: string; wasIn: string; wasOut: string; reason: string; status: Status; note: string; by: string; at: string }
export type Rules = { graceMinutes: number; halfDayMinutes: number; starts: string; ends: string; weekOff: number[]; exemptJobs: JobType[]; startsOn: string }
export type MyDays = { today: Day; open: boolean; since: string | null; days: Day[]; corrections: Correction[] }
export type LeaveType = { id: string; name: string; paid: boolean; yearlyDays: number | null; carryDays: number; maxDays: number | null; noticeDays: number; everyDay: boolean; note: string; active: boolean }
export type Balance = { typeId: string; name: string; paid: boolean; limited: boolean; total: number; carried: number; adjusted: number; taken: number; waiting: number; left: number }
export type Clash = { day: string; name: string }
export type Leave = {
  id: string; userId: string; name: string; code: string; jobType: JobType; typeId: string; type: string; paid: boolean; from: string; to: string; half: boolean; days: number
  reason: string; status: Status; note: string; by: string; at: string; shifts: Clash[]; away: Clash[]
}
export type Cell = { plan: string; told: string; leave: string }
export type RosterRow = { userId: string; code: string; name: string; jobType: JobType; cells: Cell[] }
export type SwapStatus = 'asked' | 'agreed' | 'approved' | 'declined' | 'rejected' | 'cancelled'
export type Swap = { id: string; day: string; from: string; to: string; fromShift: string; toShift: string; reason: string; status: SwapStatus; mine: boolean }
export type Roster = { monday: string; shifts: Shift[]; holidays: string[]; rows: RosterRow[]; swaps: Swap[]; changed: number; canShifts: boolean }
export type MyShift = { day: string; shift: Shift | null; leave: string }

/** demo pages-people ATT */
export const DAY_TONE: Record<DayStatus, Tone> = { present: 'emerald', late: 'amber', half: 'sky', absent: 'rose', leave: 'violet', off: 'slate', holiday: 'teal', waiting: 'slate' }
/** demo pages-people LST */
export const STATUS_TONE: Record<Status, Tone> = { pending: 'amber', approved: 'emerald', rejected: 'rose', cancelled: 'slate' }
export const SWAP_TONE: Record<SwapStatus, Tone> = { asked: 'amber', agreed: 'sky', approved: 'emerald', declined: 'rose', rejected: 'rose', cancelled: 'slate' }
export const SHIFT_TONES: ShiftTone[] = ['sky', 'amber', 'violet', 'teal', 'emerald', 'rose']

// Days are plain dates: read and shown in UTC, so no time zone moves them.
const parse = (day: string) => new Date(`${day}T00:00:00Z`)
export const showDay = (day: string, how: Intl.DateTimeFormatOptions = { weekday: 'short', day: 'numeric', month: 'short' }) => parse(day).toLocaleDateString('en-IN', { ...how, timeZone: 'UTC' })
export const showMonth = (month: string) => showDay(`${month}-01`, { month: 'long', year: 'numeric' })
export function addDays(day: string, n: number) {
  const d = parse(day)
  d.setUTCDate(d.getUTCDate() + n)
  return d.toISOString().slice(0, 10)
}
/** 0 is Monday. */
export const weekday = (day: string) => (parse(day).getUTCDay() + 6) % 7
export const mondayOf = (day: string) => addDays(day, -weekday(day))
export function addMonths(month: string, n: number) {
  const d = parse(`${month}-01`)
  d.setUTCMonth(d.getUTCMonth() + n)
  return d.toISOString().slice(0, 7)
}
export const nowTime = () => new Date().toLocaleTimeString('en-GB', { hour: '2-digit', minute: '2-digit', timeZone: 'Asia/Kolkata' })

const minutes = (hhmm: string) => Number(hhmm.slice(0, 2)) * 60 + Number(hhmm.slice(3))
/** A shift that ends before it starts runs over midnight. */
export const hoursOf = (s: Pick<Shift, 'starts' | 'ends'>) => ((minutes(s.ends) - minutes(s.starts) + 1440) % 1440) / 60

export const useRegister = (day: string, enabled = true) => useQuery({ queryKey: ['hr', 'register', day], enabled: enabled && !!day, queryFn: () => hospital.get<{ day: string; rows: Row[] }>(`/attendance?day=${day}`) })
export const useCorrections = (enabled: boolean) => useQuery({ queryKey: ['hr', 'corrections'], enabled, queryFn: () => hospital.get<{ corrections: Correction[] }>('/attendance/corrections') })
export const useRules = () => useQuery({ queryKey: ['hr', 'rules'], queryFn: () => hospital.get<Rules & { canEdit: boolean }>('/attendance/rules') })
export const useMyDays = (month: string) => useQuery({ queryKey: ['hr', 'mine', month], placeholderData: (old) => old, queryFn: () => hospital.get<MyDays>(`/me/attendance?month=${month}`) })
export const useMyShifts = (enabled: boolean) => useQuery({ queryKey: ['hr', 'my-shifts'], enabled, queryFn: () => hospital.get<{ days: MyShift[]; swaps: Swap[] }>('/me/shifts') })
export const useLeaveTypes = () => useQuery({ queryKey: ['hr', 'types'], queryFn: () => hospital.get<{ types: LeaveType[]; canEdit: boolean }>('/leave/types') })
export const useMyLeave = () => useQuery({ queryKey: ['hr', 'my-leave'], queryFn: () => hospital.get<{ year: number; balances: Balance[]; requests: Leave[] }>('/me/leave') })
export const useLeaves = () => useQuery({ queryKey: ['hr', 'leaves'], queryFn: () => hospital.get<{ requests: Leave[] }>('/leave') })
export const useBalances = (userId: string) => useQuery({ queryKey: ['hr', 'balances', userId], enabled: !!userId, queryFn: () => hospital.get<{ year: number; balances: Balance[] }>(`/leave/balances/${userId}`) })
export const useRoster = (week: string) => useQuery({ queryKey: ['hr', 'roster', week], placeholderData: (old) => old, queryFn: () => hospital.get<Roster>(`/roster?week=${week}`) })

export const refreshHR = (qc: QueryClient) => qc.invalidateQueries({ queryKey: ['hr'] })

// Longer than a slow double click. A quick reply turns "Check in" into "Check out" under the
// pointer, so the second click of a pair would check the person out again.
export const DOUBLE_CLICK = 600

/** A one-click action outside a form: no second click while it runs, and a refusal shows as a toast. */
export function useAct() {
  const qc = useQueryClient()
  const { busy, run } = useSubmit()
  const act = (work: () => Promise<void>, failed: string) => run(async () => {
    const held = new Promise((done) => setTimeout(done, DOUBLE_CLICK))
    try {
      await work()
    } catch (e) {
      if (!(e instanceof ApiError) || e.code === 'cancelled' || isSessionOver(e)) throw e
      toast(failed, e.message, 'rose', CircleX)
    }
    await Promise.all([refreshHR(qc), held])
  })
  return { busy, act }
}

/** A dialog's save: refreshes every HR list, says so and closes. */
export function useSave(onClose: () => void) {
  const qc = useQueryClient()
  const submit = useSubmit()
  const save = (work: () => Promise<[title: string, text?: string]>, icon: LucideIcon = Check, tone: Tone = 'teal') => void submit.run(async () => {
    try {
      const [title, text] = await work()
      toast(title, text ?? '', tone, icon)
      onClose()
    } finally {
      void refreshHR(qc) // after a refusal too: the page may be out of date
    }
  })
  return { submit, save }
}
