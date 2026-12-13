import { useQuery } from '@tanstack/react-query'
import { hospital } from '../api.ts'

export type Profile = { legalName: string; regNo: string; phone: string; email: string; address: string }
export type ProfileReply = { profile: Profile; name: string; slug: string; gstin: string; state: string }
export type Branch = { id: string; name: string; area: string; main: boolean; active: boolean }
export type TaxRule = { id: string | null; service: string; code: string; exempt: boolean; rateBp: number }
export type Tax = { rules: TaxRule[]; invoicePrefix: string; rounding: 'rupee' | 'none'; fyStart: 1 | 4; reviewed: boolean }
export type Span = { opens: string; closes: string }
export type Holiday = { id: string; name: string; day: string }
export type Hours = { hours: Record<HourKey, Span>; holidays: Holiday[]; saved: boolean }
export type Security = { idleMinutes: number; staffSecondCheck: boolean; supportAccess: 'approval' | 'never'; passwordDays: number }
export type PlanReply = { plan: string; limits: { branches: number | null; users: number | null; storageGb: number | null }; modules: { key: string; name: string; status: 'on' | 'paused' | 'off' }[] }
export type Step = { key: string; title: string; sub: string; icon: string; nav: string; required: boolean; done: boolean }

export const HOUR_KEYS = ['opd', 'lab', 'pharmacy'] as const
export type HourKey = (typeof HOUR_KEYS)[number]

export const TABS = ['profile', 'branches', 'billing', 'prices', 'hours', 'security', 'plan'] as const
export type Tab = (typeof TABS)[number]

export const useProfile = () => useQuery({ queryKey: ['settings', 'profile'], queryFn: () => hospital.get<ProfileReply>('/settings/profile') })
export const useBranches = () => useQuery({ queryKey: ['settings', 'branches'], queryFn: () => hospital.get<{ branches: Branch[]; limit: number | null }>('/settings/branches') })
export const useTax = () => useQuery({ queryKey: ['settings', 'tax'], queryFn: () => hospital.get<Tax>('/settings/tax') })
export const useHours = (branch: string) => useQuery({ queryKey: ['settings', 'hours', branch], queryFn: () => hospital.get<Hours>(`/settings/hours/${branch}`), enabled: !!branch })
export const useSecurity = () => useQuery({ queryKey: ['settings', 'security'], queryFn: () => hospital.get<Security>('/settings/security') })
export const usePlan = () => useQuery({ queryKey: ['settings', 'plan'], queryFn: () => hospital.get<PlanReply>('/settings/plan') })
export const useSetup = (enabled: boolean) => useQuery({ queryKey: ['setup'], queryFn: async () => (await hospital.get<{ steps: Step[] }>('/setup')).steps, enabled })

export type Person = { id: string; name: string }
export type Department = { id: string; branchId: string; name: string; location: string; clinical: boolean; headId: string | null; active: boolean; services: string[] }
export type Tariff = { id: string; code: string; name: string; departmentId: string | null; taxRuleId: string; pricePaise: number; branchPaise: number | null; active: boolean }

export const useDepartments = () => useQuery({ queryKey: ['settings', 'departments'], queryFn: () => hospital.get<{ departments: Department[]; people: Person[] }>('/settings/departments') })
export const useTariffs = (branch: string) => useQuery({ queryKey: ['settings', 'tariffs', branch], queryFn: async () => (await hospital.get<{ tariffs: Tariff[] }>(`/settings/tariffs?branch=${branch}`)).tariffs, enabled: !!branch })

/** Problems from a refused import, in row order: "3.price" → row 3, column price. */
export function importProblems(fields: Record<string, string>) {
  return Object.entries(fields).map(([k, problem]) => {
    const dot = k.indexOf('.')
    return { row: Number(k.slice(0, dot)), column: k.slice(dot + 1), problem }
  }).sort((a, b) => a.row - b.row || a.column.localeCompare(b.column))
}

/** Basis points to the percent an admin types: 500 → "5", 25 → "0.25". */
export const bpToPercent = (bp: number) => String(bp / 100)
