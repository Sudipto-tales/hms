import { useQuery } from '@tanstack/react-query'
import type { AuditRow } from '../../ui/AuditLog.tsx'
import { platform } from './api.ts'

export type Item = { kind: 'check' | 'setup' | 'approval' | 'payment' | 'reset' | 'grace' | 'expired' | 'renewing'; tenantId?: string; slug?: string; name?: string; person?: string; amountPaise?: number; method?: string; utr?: string; daysLeft: number; renewsAt?: string; status?: string; count?: number; check?: string; value?: string }
export type Board = {
  tiles: { live: number; total: number; mrrPaise: number; payments: number | null; requests: number | null; alerts: number | null; renewing7: number; stuck: number }
  attention: Item[]
  categories: { key: 'hospital' | 'clinic' | 'shop'; live: number; total: number; mrrPaise: number }[]
  subs: { active: number; grace: number; expired: number }
  activity: AuditRow[]
}

// The dashboard and the bell share one cached answer. No polling: it would keep an idle session awake.
export const useBoard = () => useQuery({ queryKey: ['dashboard'], queryFn: () => platform.get<Board>('/dashboard'), staleTime: 60_000 })
