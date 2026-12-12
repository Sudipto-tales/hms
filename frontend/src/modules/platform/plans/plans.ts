import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Hospital, Pill, Stethoscope, type LucideIcon } from 'lucide-react'
import { useCallback } from 'react'
import { useTranslation } from 'react-i18next'
import { inr } from '../../../lib/money.ts'
import type { Tone } from '../../../ui/styles.ts'
import { platform } from '../api.ts'

export type Category = 'hospital' | 'clinic' | 'shop'
export type Offer = 'included' | 'addon' | 'no'
/** null: unlimited */
export type Limits = { branches: number | null; users: number | null; storageGb: number | null }
/** Prices in paise before GST; null: custom. */
export type Prices = { priceMonth: number | null; priceYear: number | null }
export type Version = Prices & { version: number; rev: number; limits: Limits; modules: string[]; publishedAt: string | null }
export type Plan = { id: string; category: Category; name: string; popular: boolean; retired: boolean; hospitals: number; current: Version | null; draft: Version | null }
export type HospitalRef = { id: string; slug: string; name: string; category: Category }
export type Module = { key: string; name: string; group: string; core: boolean; built: boolean; needs: string[]; offers: Record<Category, Offer> }
/** hospital null: everyone */
export type Pause = { hospital: HospitalRef | null; reason: string; by: string; at: string }
export type CatalogueModule = Module & { pauses: Pause[] }
export type TenantModule = Module & {
  offer: Offer; inPlan: boolean; on: boolean; paused: boolean
  override: { enabled: boolean; billed: boolean; reason: string; by: string; at: string } | null
}
export type TenantPlan = Prices & { id: string; name: string; version: number; latest: number; limits: Limits; cycle?: 'monthly' | 'yearly' | null; trialEndsAt?: string | null }
type Plans = { categories: { code: Category; name: string }[]; plans: Plan[] }
type TenantModules = { tenant: HospitalRef; plan: TenantPlan | null; modules: TenantModule[] }

export const CATEGORY: Record<Category, [LucideIcon, Tone]> = { hospital: [Hospital, 'violet'], clinic: [Stethoscope, 'sky'], shop: [Pill, 'emerald'] }
/** "core" holds sign-in and settings, so it can't be paused. */
export const ROOT = 'core'

const PLANS = 'plans', MODULES = 'modules', HOSPITALS = 'pause-hospitals', TENANT = 'tenant-modules'

export const usePlans = (enabled = true) => useQuery({ queryKey: [PLANS], queryFn: () => platform.get<Plans>('/plans'), enabled })
export const useModules = () => useQuery({ queryKey: [MODULES], queryFn: async () => (await platform.get<{ modules: CatalogueModule[] }>('/modules')).modules })
export const useHospitals = () => useQuery({ queryKey: [HOSPITALS], queryFn: async () => (await platform.get<{ hospitals: HospitalRef[] }>('/modules/hospitals')).hospitals })
export const useTenantModules = (id: string) => useQuery({ queryKey: [TENANT, id], queryFn: () => platform.get<TenantModules>(`/tenants/${id}/modules`) })

/** One change here can show on any of these pages. */
export function useReloadPlans() {
  const queries = useQueryClient()
  return useCallback(() => { for (const key of [PLANS, MODULES, TENANT]) void queries.invalidateQueries({ queryKey: [key] }) }, [queries])
}

export function byGroup<M extends Module>(modules: M[]): [group: string, modules: M[]][] {
  return [...new Set(modules.map((m) => m.group))].map((g) => [g, modules.filter((m) => m.group === g)])
}

export function usePriceText() {
  const { t } = useTranslation()
  return (p: Prices) => (p.priceMonth === null ? t('plans.custom') : t('plans.perMonthShort', { price: inr(p.priceMonth) }))
}
