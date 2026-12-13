import { useQuery } from '@tanstack/react-query'
import { hospital } from '../api.ts'

export type ReviewStatus = 'pending' | 'verified' | 'rejected'
export type Review = { status: ReviewStatus; reason: string; reviewedAt: string | null; reviewedBy?: string }
export type Org = { legalName: string; displayName: string; businessType: string; pan: string; gstin: string; cin: string; regNo: string; website: string }
export type Contact = { name: string; designation: string; email: string; mobile: string; alt: string; line1: string; line2: string; city: string; state: string; pin: string }
export type Bank = Review & { holder: string; last4: string; ifsc: string; type: 'current' | 'savings'; changedAt: string }
export type Doc = Review & { kind: Kind; fileName: string; size: number; uploadedAt: string }
export type Account = { org: Org; contact: Contact; bank: Bank | null; docs: Doc[]; slug: string }

export const KINDS = ['pan', 'gst', 'registration', 'cheque'] as const
export type Kind = (typeof KINDS)[number]
export const BUSINESS = ['private_limited', 'llp', 'partnership', 'proprietorship', 'trust', 'government'] as const

export const MAX_DOC = 5 << 20
export const DOC_TYPES = ['application/pdf', 'image/png', 'image/jpeg']

export const useAccount = (enabled = true) => useQuery({ queryKey: ['account'], queryFn: () => hospital.get<Account>('/account'), enabled })

/** The GST certificate is asked for only when the hospital has a GSTIN. */
export const required = (k: Kind, a: Account) => k !== 'gst' || !!a.org.gstin

/** What the hero's checks show; done means sent, not yet verified (KYC review blocks nothing). */
export function checks(a: Account) {
  const docs = KINDS.filter((k) => required(k, a))
  return {
    org: !!a.org.pan && !!a.org.legalName,
    contact: !!a.contact.email && !!a.contact.pin,
    bank: !!a.bank,
    docs: docs.every((k) => a.docs.some((d) => d.kind === k)),
    verified: !!a.bank && a.bank.status === 'verified' && docs.every((k) => a.docs.some((d) => d.kind === k && d.status === 'verified')),
  }
}
