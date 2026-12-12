import type { PlanChange } from '../../../ui/QuoteBox.tsx'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { CalendarX, CircleCheck, Hourglass, Receipt, Sparkles, Archive, type LucideIcon } from 'lucide-react'
import { useCallback } from 'react'
import { useTranslation } from 'react-i18next'
import type { Tone } from '../../../ui/styles.ts'
import { platform } from '../api.ts'
import type { Checker, Payment } from './payments.ts'

export type SubStatus = 'trial' | 'active' | 'due' | 'grace' | 'expired' | 'archived'
export type Summary = { status: SubStatus; renewsAt: string; graceEndsAt: string; daysLeft: number }
export type Plan = { name: string; version: number; cycle: 'monthly' | 'yearly'; pricePaise: number | null; limits: { branches: number | null; users: number | null; storageGb: number | null } }
export type Invoice = { id: string; number: string; issuedAt: string; dueAt: string; periodStart: string; periodEnd: string; taxablePaise: number; taxPaise: number; totalPaise: number; paidPaise: number; status: 'issued' | 'partially_paid' | 'paid' | 'cancelled'; byName: string }
export type Row = Summary & { tenantId: string; slug: string; name: string; plan: Plan | null; invoice: Invoice | null }
export type Event = { from: string; to: string; event: string; reason: string; renewsAt: string; byName: string; at: string }
export type One = { subscription: Summary; startedAt: string; plan: Plan | null; events: Event[]; invoices: Invoice[]; canArchive: boolean; payments: Payment[]; creditPaise: number; makerChecker: Checker; change: PlanChange | null }
export type Settings = { legalName: string; gstin: string; state: string; address: string; email: string; invoicePrefix: string; byName?: string; updatedAt?: string }

/** Doc 08 §6, as the demo shows them. */
export const SUB: Record<SubStatus, [Tone, LucideIcon]> = {
  trial: ['sky', Sparkles], active: ['emerald', CircleCheck], due: ['amber', Receipt], grace: ['amber', Hourglass], expired: ['rose', CalendarX], archived: ['slate', Archive],
}
export const isOn = (s: SubStatus) => s !== 'expired' && s !== 'archived'

export const useSubscriptions = () => useQuery({ queryKey: ['subscriptions'], queryFn: async () => (await platform.get<{ subscriptions: Row[] }>('/subscriptions')).subscriptions })
export const useSubscription = (id: string) => useQuery({ queryKey: ['subscription', id], queryFn: () => platform.get<One>(`/tenants/${id}/subscription`) })
export const useSettings = () => useQuery({ queryKey: ['settings', 'invoicing'], queryFn: () => platform.get<{ settings: Settings | null; states: string[]; makerChecker: Checker; approvalAbovePaise: number }>('/settings/invoicing') })

export function useReloadBilling() {
  const queries = useQueryClient()
  return useCallback(() => {
    void queries.invalidateQueries({ queryKey: ['subscriptions'] })
    void queries.invalidateQueries({ queryKey: ['subscription'] })
  }, [queries])
}

/** Opens an invoice's PDF. The link lasts an hour, so it is asked for on each click. */
export async function openPDF(path: string) {
  const tab = window.open('', '_blank')
  try {
    const { url } = await platform.get<{ url: string }>(path)
    if (tab) { tab.opener = null; tab.location.href = url }
    else window.location.href = url
  } catch (e) {
    tab?.close()
    throw e
  }
}

/** "12 days left", "Ends today", "3 days overdue". */
export function useDaysLabel() {
  const { t } = useTranslation()
  return (s: Summary) => (s.daysLeft > 0 ? t('subs.daysLeft', { count: s.daysLeft }) : s.daysLeft === 0 ? t('subs.endsToday') : t('subs.overdue', { count: -s.daysLeft }))
}
