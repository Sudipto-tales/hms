import { useQuery } from '@tanstack/react-query'
import { Ban, Bed, BedDouble, Sparkles, type LucideIcon } from 'lucide-react'
import type { Tone } from '../../../ui/styles.ts'
import { hospital } from '../api.ts'
import type { Branch } from '../session.ts'

export type BedStatus = 'available' | 'occupied' | 'cleaning' | 'blocked'
export type BedRow = { id: string; code: string; status: BedStatus; blockReason: string; active: boolean }
export const KINDS = ['general', 'semi_private', 'private', 'icu', 'hdu', 'nicu', 'picu', 'maternity', 'isolation', 'daycare'] as const
export type Kind = (typeof KINDS)[number]
export type Ward = { id: string; name: string; kind: Kind; floor: string; tariffId: string | null; pricePaise: number | null; active: boolean; beds: BedRow[] }
export type Price = { id: string; code: string; name: string; pricePaise: number; active: boolean }
export type Board = { branch: Branch; wards: Ward[]; kinds: Kind[]; canSetUp: boolean; canBoard: boolean; prices?: Price[] }

export const useBoard = () => useQuery({ queryKey: ['beds', 'board'], queryFn: () => hospital.get<Board>('/beds') })
export const useWards = () => useQuery({ queryKey: ['beds', 'wards'], queryFn: () => hospital.get<Board>('/wards') })

/** demo pages-ops BST, with the statuses beds have here (Doc i21). */
export const BST: Record<BedStatus, { tone: Tone; icon: LucideIcon; border: string }> = {
  available: { tone: 'emerald', icon: Bed, border: 'border-emerald-200' },
  occupied: { tone: 'sky', icon: BedDouble, border: 'border-sky-200' },
  cleaning: { tone: 'slate', icon: Sparkles, border: 'border-slate-200' },
  blocked: { tone: 'rose', icon: Ban, border: 'border-rose-200' },
}
export const STATUSES = Object.keys(BST) as BedStatus[]

/** The bed codes a batch makes, as the server does: prefix + number. */
export function batchCodes(prefix: string, from: number, count: number) {
  const p = prefix.trim().toUpperCase()
  return Array.from({ length: Math.max(0, count) }, (_, i) => `${p}${from + i}`)
}

/** Client checks for the add-beds form; values are i18n keys. */
export function checkBatch(prefix: string, from: string, count: string) {
  const errors: Record<string, `beds.err.${'prefix' | 'from' | 'count' | 'last'}`> = {}
  const f = Number(from), c = Number(count)
  if (prefix.trim() && !/^[A-Z0-9][A-Z0-9-]{0,5}$/.test(prefix.trim().toUpperCase())) errors.prefix = 'beds.err.prefix'
  if (!Number.isInteger(f) || f < 1 || f > 9999) errors.from = 'beds.err.from'
  if (!Number.isInteger(c) || c < 1 || c > 100) errors.count = 'beds.err.count'
  else if (!errors.from && f + c - 1 > 9999) errors.count = 'beds.err.last'
  return errors
}

export const occupancy = (w: Ward) => {
  const beds = w.beds.filter((b) => b.active)
  const occ = beds.filter((b) => b.status === 'occupied').length
  return { occ, total: beds.length, pct: beds.length ? (occ / beds.length) * 100 : 0 }
}
