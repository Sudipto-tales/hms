import { useQuery } from '@tanstack/react-query'
import { hospital } from '../api.ts'

export const PERIODS = ['month', 'last_month', 'quarter', 'year'] as const
export type Period = (typeof PERIODS)[number]
export type Totals = { revenuePaise: number; counterPaise: number; takenPaise: number; bills: number; averagePaise: number; visits: number; reversedPaise: number }
export type Part = { name: string; paise: number; count: number }
export type Report = {
  period: Period; from: string; to: string; beforeFrom: string; beforeTo: string; now: Totals; before: Totals; duePaise: number; dueBills: number; stock: { paise: number; items: number } | null
  step: 'day' | 'week' | 'month'; series: { from: string; to: string; revenuePaise: number; takenPaise: number }[]; departments: Part[]; services: Part[]; doctors: { id: string; name: string; specialty: string; seen: number; paise: number }[]; modes: Part[]
}

export const useReport = (period: Period, enabled: boolean) => useQuery({ enabled, queryKey: ['analytics', period], queryFn: () => hospital.get<Report>(`/analytics?period=${period}`) })

/** Change in whole per cent; null when there was nothing to compare with. */
export const change = (now: number, before: number) => (before > 0 ? Math.round((now - before) / before * 100) : null)

/** The largest few, and the rest as one row, so the shares still add up. */
export function topOf(list: Part[], n: number): { shown: Part[]; rest: Part | null } {
  if (list.length <= n + 1) return { shown: list, rest: null }
  const left = list.slice(n)
  return { shown: list.slice(0, n), rest: { name: '', paise: left.reduce((s, p) => s + p.paise, 0), count: left.reduce((s, p) => s + p.count, 0) } }
}

const fmt = (opts: Intl.DateTimeFormatOptions) => (iso: string) => new Date(`${iso}T00:00:00Z`).toLocaleDateString('en-IN', { timeZone: 'UTC', ...opts })
export const longDay = fmt({ day: 'numeric', month: 'short', year: 'numeric' })
export const shortDay = fmt({ day: 'numeric', month: 'short' })
export const monthOf = fmt({ month: 'short' })
export const monthYear = fmt({ month: 'long', year: 'numeric' })
