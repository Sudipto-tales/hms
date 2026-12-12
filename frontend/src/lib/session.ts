import { createContext, useContext } from 'react'

/** idleMinutes: the server's own idle sign-out, when it differs per hospital. */
export type Person = { user: { id: string }; idleMinutes?: number }

export type SessionState<M> =
  | { status: 'loading' }
  | { status: 'failed' }
  | { status: 'out'; notice?: string }
  | { status: 'in'; me: M }

export type Session<M> = {
  state: SessionState<M>
  signIn: (me: M) => void
  signOut: () => Promise<void>
  retry: () => void
}

// eslint-disable-next-line @typescript-eslint/no-explicit-any -- each app knows what its own "me" holds
export const SessionContext = createContext<Session<any> | null>(null)

/** The console and the hospital app each wrap this with their own type. */
export function useSessionOf<M extends Person>(): Session<M> {
  const s = useContext(SessionContext)
  if (!s) throw new Error('useSession outside SessionProvider')
  return s
}

/** Only inside RequireSession. */
export function useMeOf<M extends Person>(): M {
  const { state } = useSessionOf<M>()
  if (state.status !== 'in') throw new Error('useMe while signed out')
  return state.me
}
