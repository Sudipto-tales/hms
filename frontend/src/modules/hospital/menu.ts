import { LayoutDashboard, type LucideIcon } from 'lucide-react'
import type { Me } from './session.ts'

/** Each step adds its own pages here. module: the plan module the page belongs to; none: always there. */
export type Entry = { to: string; label: 'dashboard'; icon: LucideIcon; module?: string }

export const MENU: Entry[] = [{ to: '/', label: 'dashboard', icon: LayoutDashboard }]

/** A paused module stays in the menu: its page says it is temporarily unavailable. */
export const visible = <E extends { module?: string }>(entries: E[], me: Pick<Me, 'modules'>) => entries.filter((e) => !e.module || e.module in me.modules)
