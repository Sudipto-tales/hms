import { useMeOf, useSessionOf } from '../../lib/session.ts'

export type Role = 'owner' | 'finance' | 'support' | 'viewer' | 'developer'
export type Me = { user: { id: string; name: string; email: string; role: Role }; permissions: string[] }

export const useSession = () => useSessionOf<Me>()
export const useMe = () => useMeOf<Me>()
export const useCan = (permission: string) => useMe().permissions.includes(permission)
