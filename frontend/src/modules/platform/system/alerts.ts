import { useQuery } from '@tanstack/react-query'
import { platform } from '../api.ts'

export type Alert = { id: string; key: string; name: string; severity: 'critical' | 'warning'; status: 'open' | 'ack' | 'resolved'; message: string; openedAt: string; ackedBy?: string; ackedAt?: string; resolvedAt?: string; resolvedBy?: string }
export type Show = 'open' | 'resolved' | 'all'

export const useAlerts = (show: Show, enabled = true) => useQuery({ queryKey: ['alerts', show], enabled, queryFn: async () => (await platform.get<{ alerts: Alert[] }>(`/alerts?status=${show}`)).alerts })
