// No refetchInterval on signed-in pages: each poll counts as activity and the idle sign-out would never come.
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { platform } from '../api.ts'

export type ResetStatus = 'pending' | 'approved' | 'otp_sent' | 'otp_ok' | 'done' | 'rejected' | 'expired' | 'replaced' | 'failed'
export type ResetRow = {
  id: string; tenantId: string; hospital: string; slug: string; userName: string; email: string; phone: string
  status: ResetStatus; attempt: number; ip: string; requestedAt: string; decidedBy: string; decidedAt: string | null
  reason: string; windowEnds: string | null; finishedAt: string | null
}
export type PersonaStatus = 'waiting' | 'active' | 'ended' | 'expired' | 'unused'
export type PersonaRow = {
  id: string; tenantId: string; hospital: string; slug: string; userName: string; by: string; reason: string; write: boolean
  status: PersonaStatus; started: string; expires: string; ended: string | null; endedHow: string
}

/** The window is open from approval until the password is set or the 5 minutes end. */
export const windowOpen = (s: ResetStatus) => s === 'approved' || s === 'otp_sent' || s === 'otp_ok'

export const REJECT_REASONS = ['unverified', 'notAsked', 'duplicate', 'other'] as const

// Asked often: a request waits for someone to act within minutes.
export const useResets = (enabled: boolean) => useQuery({ queryKey: ['access', 'resets'], enabled, queryFn: async () => (await platform.get<{ requests: ResetRow[] }>('/access/resets')).requests })
export const usePersonas = (enabled: boolean) => useQuery({ queryKey: ['access', 'personas'], enabled, queryFn: async () => (await platform.get<{ sessions: PersonaRow[] }>('/access/personas')).sessions })

export function useReloadAccess() {
  const queries = useQueryClient()
  return () => void queries.invalidateQueries({ queryKey: ['access'] })
}
