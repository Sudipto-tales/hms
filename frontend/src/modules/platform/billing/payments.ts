import { useQuery, useQueryClient } from '@tanstack/react-query'
import { BadgeCheck, Clock, Split, UserCheck, X, type LucideIcon } from 'lucide-react'
import { useCallback } from 'react'
import type { Tone } from '../../../ui/styles.ts'
import { platform } from '../api.ts'

export type PayStatus = 'pending' | 'approval' | 'verified' | 'partial' | 'rejected'
export type Method = 'upi' | 'bank' | 'neft' | 'imps' | 'rtgs' | 'cheque' | 'credit'
export type Payment = {
  id: string; number: string; tenantId: string; tenantName?: string; tenantSlug?: string
  invoiceId: string; invoiceNumber: string; invoiceTotalPaise: number; invoiceBalancePaise: number
  source: 'hospital' | 'console' | 'credit'; method: Method; utr: string; amountPaise: number; paidOn: string
  accountId: string | null; accountLabel: string; hasProof: boolean; byName: string; submittedAt: string
  status: PayStatus; receivedPaise: number | null; creditedOn?: string; verifiedName?: string; approvedName?: string
  rejectReason?: string; decidedByName?: string; decidedAt: string | null; receiptNumber?: string
  duplicate?: boolean; duplicateVerified?: boolean
}
export type Approval = {
  id: string; kind: 'payment' | 'activation'; tenantId: string; tenantName: string; paymentId: string | null; receivedPaise: number | null
  renewsAt: string | null; reason: string; requestedBy: string; requestedName: string; requestedAt: string
}
export type Checker = { wanted: boolean; works: boolean; eligible: number }
export type Queue = { payments: Payment[]; approvals: Approval[]; verified30Paise: number; makerChecker: Checker; approvalAbovePaise: number; rejectReasons: string[]; me: string }
export type Account = {
  id: string; kind: 'bank' | 'upi'; label: string; masked: string; holder: string; bank?: string; last4?: string; ifsc?: string; branch?: string; vpa?: string
  active: boolean; isDefault: boolean; byName: string; createdAt: string
}

/** Demo: payStatus. */
export const PAY: Record<PayStatus, [Tone, LucideIcon]> = {
  pending: ['amber', Clock], verified: ['emerald', BadgeCheck], rejected: ['rose', X], partial: ['violet', Split], approval: ['violet', UserCheck],
}

export const usePayments = () => useQuery({ queryKey: ['payments'], queryFn: () => platform.get<Queue>('/payments') })
export const useAccounts = (enabled = true) => useQuery({ queryKey: ['accounts'], enabled, queryFn: async () => (await platform.get<{ accounts: Account[] }>('/accounts')).accounts })

export function useReloadPayments() {
  const queries = useQueryClient()
  return useCallback(() => {
    for (const key of ['payments', 'subscriptions', 'subscription', 'accounts']) void queries.invalidateQueries({ queryKey: [key] })
  }, [queries])
}

export { cleanUTR, rupeesOf, toPaise, today } from '../../../lib/money.ts'
