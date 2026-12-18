import { useQuery } from '@tanstack/react-query'
import { hospital } from '../api.ts'
import type { Appt } from '../appointments/appointments.ts'
import { can, type Me } from '../session.ts'

export type Kind = 'overview' | 'doctor' | 'pharmacy' | 'desk' | 'finance' | 'hr' | 'lab' | 'imaging' | 'store' | 'ward' | 'mine'

/** Which home someone gets. It follows what they may do, not the role's name, so a hospital's own roles get one too. */
export function kindOf(me: Pick<Me, 'perms' | 'user'>): Kind {
  const any = (...perms: string[]) => perms.some((p) => can(me, p))
  if (me.user.admin || (any('staff:read') && any('report:finance') && any('appointment:read'))) return 'overview'
  if (any('encounter:write')) return 'doctor'
  if (any('pos:sell', 'pharmacy:manage')) return 'pharmacy'
  if (any('appointment:create')) return 'desk'
  if (any('report:finance', 'payment:refund', 'payment:collect')) return 'finance'
  if (any('staff:create', 'payroll:process', 'leave:approve', 'shift:manage')) return 'hr'
  if (any('lab:result', 'lab:verify')) return 'lab'
  if (any('rad:work', 'rad:report')) return 'imaging'
  if (any('stock:receive')) return 'store'
  if (any('bed:manage', 'emergency:manage', 'encounter:read')) return 'ward'
  return 'mine'
}

export type Widget = { module?: string; perm?: string }
/** A module that is off or paused has no widgets: its questions would only be refused. */
export const shows = (w: Widget, me: Pick<Me, 'perms' | 'modules'>) => (!w.module || me.modules[w.module] === 'on') && (!w.perm || can(me, w.perm))

export type Trend = {
  days: { day: string; billedPaise: number; collectedPaise: number }[]; modes: Record<'upi' | 'cash' | 'card' | 'other', number>
  duePaise: number; dueBills: number; owed: { id: string; number: string; patient: string; patientId: string; at: string; duePaise: number; part: boolean }[]
}
// Under 'bills', so that a payment refreshes it.
export const useTrend = () => useQuery({ queryKey: ['bills', 'trend'], queryFn: () => hospital.get<Trend>('/billing/trend') })

const hour = new Intl.DateTimeFormat('en-GB', { timeZone: 'Asia/Kolkata', hour: '2-digit', hourCycle: 'h23' })
export const partOfDay = (now = new Date()) => {
  const h = Number(hour.format(now))
  return h < 12 ? 'morning' : h < 17 ? 'afternoon' : 'evening'
}

export const longToday = () => new Date().toLocaleDateString('en-IN', { weekday: 'long', day: 'numeric', month: 'long', timeZone: 'Asia/Kolkata' })
export const isAhead = (iso: string, now = Date.now()) => new Date(iso).getTime() > now
/** Booked, not arrived, and 15 minutes past the time. */
export const isLate = (a: Pick<Appt, 'status' | 'startsAt'>, now = Date.now()) => a.status === 'booked' && new Date(a.startsAt).getTime() < now - 15 * 60_000

const short = new Intl.NumberFormat('en-IN', { notation: 'compact', maximumFractionDigits: 1 })
/** ₹1.2L: for a chart's axis. */
export const shortRupees = (paise: number) => `₹${short.format(paise / 100)}`
