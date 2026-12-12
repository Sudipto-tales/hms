import { useQuery } from '@tanstack/react-query'
import { platform } from '../api.ts'

export type Storage = { usedBytes: number; limitBytes: number | null; percent: number; warn: boolean; full: boolean }
export type Meter = { used: number; limit: number | null }
export type Usage = {
  storage: Storage
  database: { bytes: number; on: string } | null
  logins: Meter
  branches: Meter
  active30: number
  roles: { name: string; people: number; active: number }[]
  features: { module: string; name: string; days30: number; today: number; lastAt: string }[]
}

export const useUsage = (id: string) => useQuery({ queryKey: ['usage', id], queryFn: () => platform.get<Usage>(`/tenants/${id}/usage`) })

const GB = 2 ** 30
// Storage reads in GB; small amounts in MB so a first upload doesn't show as 0.
export function bytes(n: number): string {
  if (n >= GB / 10) return `${(n / GB).toLocaleString('en-IN', { maximumFractionDigits: 1 })} GB`
  if (n >= 2 ** 20 / 10) return `${(n / 2 ** 20).toLocaleString('en-IN', { maximumFractionDigits: 1 })} MB`
  return n === 0 ? '0 GB' : `${Math.max(1, Math.round(n / 1024)).toLocaleString('en-IN')} KB`
}

export const toneOf = (pct: number) => (pct > 90 ? 'rose' : pct > 75 ? 'amber' : 'teal')
