import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useCallback } from 'react'
import type { Theme } from '../../../lib/theme.ts'
import { platform } from '../api.ts'

export const OFF_REASONS = ['non_payment', 'contract_ended', 'policy', 'security', 'own_request', 'other'] as const
export const ON_REASONS = ['payment_received', 'issue_resolved', 'contract_renewed', 'by_mistake', 'other'] as const
export type Reason = (typeof OFF_REASONS)[number] | (typeof ON_REASONS)[number]

export type Tenant = {
  id: string
  slug: string
  name: string
  category: 'hospital' | 'clinic' | 'shop'
  status: 'provisioning' | 'setup' | 'live' | 'inactive'
  slugFixed: boolean
  createdAt: string
  theme?: Theme | null
  lastChange: { to: string; reason: Reason; note: string; by: string; at: string } | null
}

/** One hospital, for its own page. */
export type TenantDetails = Tenant & { city: string; state: string; gstin: string; address: string; branches: number; history: NonNullable<Tenant['lastChange']>[] }

const key = ['tenants']

export const useTenants = () => useQuery({ queryKey: key, queryFn: async () => (await platform.get<{ tenants: Tenant[] }>('/tenants')).tenants })

export const useTenant = (id: string) => useQuery({ queryKey: [...key, id], queryFn: async () => (await platform.get<{ tenant: TenantDetails }>(`/tenants/${id}`)).tenant })

/** The list, and every hospital's own page. */
export function useReloadTenants() {
  const queries = useQueryClient()
  return useCallback(() => void queries.invalidateQueries({ queryKey: key }), [queries])
}

/** A hospital's address, next to the console's own: admin.hms.com → sun.hms.com. */
export const hostOf = (slug: string) => window.location.host.replace(/^admin\./, `${slug}.`)
