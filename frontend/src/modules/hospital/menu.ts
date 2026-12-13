import { Gem, IdCard, Landmark, LayoutDashboard, LayoutGrid, ScrollText, Settings, ShieldCheck, type LucideIcon } from 'lucide-react'
import { can, hasEnded, type Me } from './session.ts'

/** Each step adds its own pages here. module: the plan module the page belongs to; none: always there. perm: what it needs. */
export type Entry = {
  to: string
  label: 'dashboard' | 'people' | 'roles' | 'subscription' | 'audit' | 'settings' | 'departments' | 'account'
  icon: LucideIcon
  module?: string
  perm?: string
}

export const MENU: Entry[] = [
  { to: '/', label: 'dashboard', icon: LayoutDashboard },
  { to: '/staff', label: 'people', icon: IdCard, perm: 'staff:read' },
  { to: '/roles', label: 'roles', icon: ShieldCheck, perm: 'role:manage' },
  { to: '/subscription', label: 'subscription', icon: Gem, perm: 'subscription:view' },
  { to: '/audit', label: 'audit', icon: ScrollText, perm: 'audit:view' },
  { to: '/departments', label: 'departments', icon: LayoutGrid, perm: 'settings:manage' },
  { to: '/account', label: 'account', icon: Landmark, perm: 'settings:manage' },
  { to: '/settings', label: 'settings', icon: Settings, perm: 'settings:manage' },
]

/** Pages that still open once the subscription has ended (Doc 08 §6), for admins only. */
export const OPEN_WHEN_ENDED = ['/subscription']

/** A paused module stays in the menu: its page says it is temporarily unavailable. */
export const visible = <E extends { to: string; module?: string; perm?: string }>(entries: E[], me: Pick<Me, 'modules' | 'user' | 'subscription' | 'perms'>) => {
  const ended = hasEnded(me.subscription)
  return entries.filter((e) => (!e.module || e.module in me.modules) && (!e.perm || can(me, e.perm)) && (!ended || (me.user.admin && OPEN_WHEN_ENDED.includes(e.to))))
}
