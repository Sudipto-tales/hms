import type { Tone } from '../../ui/styles.ts'
import type { Role } from './session.ts'

export const ROLES: Role[] = ['owner', 'finance', 'support', 'developer', 'viewer']
export const ROLE_TONE: Record<Role, Tone> = { owner: 'teal', finance: 'amber', support: 'sky', developer: 'violet', viewer: 'slate' }
