import { createContext, useContext } from 'react'

export type Role = 'owner' | 'finance' | 'support' | 'viewer' | 'developer'
export type Me = { user: { id: string; name: string; email: string; role: Role }; permissions: string[] }

export type SessionState =
  | { status: 'loading' }
  | { status: 'failed' }
  | { status: 'out'; notice?: string }
  | { status: 'in'; me: Me }

export type Session = {
  state: SessionState
  signIn: (me: Me) => void
  signOut: () => Promise<void>
  retry: () => void
}

export const SessionContext = createContext<Session | null>(null)

export function useSession(): Session {
  const s = useContext(SessionContext)
  if (!s) throw new Error('useSession outside SessionProvider')
  return s
}

/** Only inside RequireSession. */
export function useMe(): Me {
  const { state } = useSession()
  if (state.status !== 'in') throw new Error('useMe while signed out')
  return state.me
}

export const useCan = (permission: string) => useMe().permissions.includes(permission)
