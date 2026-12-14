import { useQuery } from '@tanstack/react-query'
import { hospital } from '../api.ts'

export type Provider = 'razorpay' | 'fake'
export type Gateway = { id: string; provider: Provider; mode: 'test' | 'live'; keyHint: string; enabled: boolean; isDefault: boolean; lastEvent: string; lastEventAt: string | null; webhookUrl: string }
export type LinkStatus = 'pending' | 'paid' | 'cancelled' | 'expired'
export type PayLink = {
  id: string; billId: string; billNumber: string; patient: string; kind: 'link' | 'counter'; amountPaise: number; purpose: string; phone: string; url: string
  status: LinkStatus; provider: Provider; mode: 'test' | 'live'; expiresAt: string; paidAt: string | null; by: string; createdAt: string
}
export type SheetRow = { id: string; at: string; number: string; billNumber: string; patient: string; method: string; provider: Provider; reference: string; amountPaise: number; feePaise: number; feeTaxPaise: number; netPaise: number }

export const useGateways = () => useQuery({ queryKey: ['gateways'], queryFn: () => hospital.get<{ gateways: Gateway[]; providers: Provider[] }>('/billing/gateways') })
/** watch: poll while a QR is on screen, so the counter sees the payment arrive. */
// No polling (lib/polling.test.ts): the cashier asks again with "Check payment".
export const useLinks = (bill = '') => useQuery({ queryKey: ['bills', 'links', bill], queryFn: () => hospital.get<{ links: PayLink[] }>(`/billing/links${bill ? `?bill=${bill}` : ''}`) })
export const useSheet = (from: string, to: string) => useQuery({ queryKey: ['bills', 'sheet', from, to], queryFn: () => hospital.get<{ from: string; to: string; rows: SheetRow[] }>(`/billing/online?from=${from}&to=${to}`) })

export const LINK_TONE: Record<LinkStatus, 'amber' | 'emerald' | 'slate' | 'rose'> = { pending: 'amber', paid: 'emerald', cancelled: 'slate', expired: 'rose' }

/** The sheet as CSV, quoted so commas and quotes in names survive; a leading =,+,-,@ is defused for spreadsheets. */
export function sheetCsv(rows: SheetRow[]) {
  const cell = (v: string | number) => {
    let s = String(v)
    if (typeof v === 'string' && /^[=+\-@]/.test(s)) s = `'${s}`
    return /[",\n]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s
  }
  const rupees = (p: number) => (p / 100).toFixed(2)
  const head = ['Date', 'Receipt', 'Bill', 'Patient', 'Method', 'Gateway', 'Reference', 'Gross', 'Fee', 'GST on fee', 'Net']
  return [head, ...rows.map((r) => [r.at.slice(0, 10), r.number, r.billNumber, r.patient, r.method, r.provider, r.reference, rupees(r.amountPaise), rupees(r.feePaise), rupees(r.feeTaxPaise), rupees(r.netPaise)])]
    .map((r) => r.map(cell).join(',')).join('\r\n')
}

/** A wa.me link: opens the person's own WhatsApp with the message ready; nothing is sent by us. */
export const waLink = (phone: string, text: string) => `https://wa.me/${phone ? `91${phone}` : ''}?text=${encodeURIComponent(text)}`
