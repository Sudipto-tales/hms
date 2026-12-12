import { Gem, LayoutDashboard, LayoutGrid, ScrollText, Settings, type LucideIcon } from 'lucide-react'
import { hasEnded, type Me } from './session.ts'

/** Each step adds its own pages here. module: the plan module the page belongs to; none: always there. */
export type Entry = { to: string; label: 'dashboard' | 'subscription' | 'audit' | 'settings' | 'departments'; icon: LucideIcon; module?: string; admin?: boolean }

export const MENU: Entry[] = [
  { to: '/', label: 'dashboard', icon: LayoutDashboard },
  { to: '/subscription', label: 'subscription', icon: Gem, admin: true },
  { to: '/audit', label: 'audit', icon: ScrollText, admin: true },
  { to: '/departments', label: 'departments', icon: LayoutGrid, admin: true },
  { to: '/settings', label: 'settings', icon: Settings, admin: true },
]

/** Pages that still open once the subscription has ended (Doc 08 §6), for admins only. */
export const OPEN_WHEN_ENDED = ['/subscription']

/** A paused module stays in the menu: its page says it is temporarily unavailable. */
export const visible = <E extends { to: string; module?: string; admin?: boolean }>(entries: E[], me: Pick<Me, 'modules' | 'user' | 'subscription'>) => {
  const ended = hasEnded(me.subscription)
  return entries.filter((e) => (!e.module || e.module in me.modules) && (!e.admin || me.user.admin) && (!ended || (me.user.admin && OPEN_WHEN_ENDED.includes(e.to))))
}
