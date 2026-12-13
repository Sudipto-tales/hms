import { createContext, useContext } from 'react'
import type { Theme } from '../../lib/theme.ts'
import { useMeOf, useSessionOf } from '../../lib/session.ts'

export type Me = {
  user: { id: string; name: string; email: string; admin: boolean; mustChangePassword?: boolean; passwordExpired?: boolean }
  /** Where the person has a role; the browser picks one and sends it with every call. */
  branches?: Branch[]
  branch?: string | null
  /** What they may do at that branch. */
  perms?: string[]
  /** The hospital's idle sign-out (Settings › Security). */
  idleMinutes?: number
  /** A module that is off isn't listed. */
  modules: Record<string, 'on' | 'paused'>
  /** The version still to accept; empty: none. */
  terms: string
  trustedUntil: string | null
  /** null: no plan yet. */
  subscription: Subscription | null
  /** Staff only, once the subscription has ended: whom to call. */
  contact: { name: string; phone: string } | null
  /** Set: the HMS team is viewing as this user (persona access). */
  persona?: { by: string; write: boolean; ends: string } | null
}

export type Branch = { id: string; name: string; area: string; main: boolean; active: boolean }

export const can = (me: Pick<Me, 'perms'>, perm: string) => (me.perms ?? []).includes(perm)

export type Subscription = { status: 'trial' | 'active' | 'due' | 'grace' | 'expired' | 'archived'; renewsAt: string; graceEndsAt: string; daysLeft: number }
export const hasEnded = (s: Subscription | null) => s?.status === 'expired' || s?.status === 'archived'

export const useSession = () => useSessionOf<Me>()
export const useMe = () => useMeOf<Me>()

export type Hospital = { name: string; slug: string; status: string; theme?: Theme | null }
export const HospitalContext = createContext<Hospital | null>(null)

export function useHospital(): Hospital {
  const h = useContext(HospitalContext)
  if (!h) throw new Error('useHospital outside HospitalApp')
  return h
}
