import { BadgeIndianRupee, Smartphone, CalendarCheck, ChartColumn, FileBadge, Wallet, CalendarRange, Fingerprint, Plane, UserCheck, PackageOpen, Siren, Pill, Store, ShoppingBasket, ReceiptText, Boxes, ShoppingCart, Truck, Warehouse, FlaskConical, FlaskRound, Link2, ScanLine, PlugZap, Sheet, BedDouble, BedSingle, CalendarClock, CalendarDays, ClipboardList, FileText, Receipt, ListOrdered, Gem, Package, IdCard, Landmark, LayoutDashboard, LayoutGrid, ScrollText, Settings, ShieldCheck, Stethoscope, Users, type LucideIcon } from 'lucide-react'
import { can, hasEnded, type Me } from './session.ts'

/** Each step adds its own pages here. module: the plan module the page belongs to; none: always there. perm: what it needs. */
export type Entry = {
  to: string
  label: 'dashboard' | 'people' | 'roles' | 'subscription' | 'audit' | 'settings' | 'departments' | 'account' | 'doctors' | 'schedules' | 'beds' | 'wards' | 'patients' | 'appointments' | 'queue' | 'items' | 'consult' | 'prescriptions' | 'lab' | 'labTests' | 'radiology' | 'billing' | 'paylinks' | 'paysheet' | 'gateways' | 'stock' | 'purchase' | 'suppliers' | 'places' | 'pos' | 'rxQueue' | 'pharmSales' | 'pharmacies' | 'emergency' | 'department' | 'attendance' | 'leave' | 'shifts' | 'myAttendance' | 'myLeave' | 'payroll' | 'salaries' | 'analytics' | 'myPayslips' | 'portal'
  icon: LucideIcon
  module?: string
  /** One permission, or any of several. */
  perm?: string | string[]
}

export const MENU: Entry[] = [
  { to: '/', label: 'dashboard', icon: LayoutDashboard },
  { to: '/analytics', label: 'analytics', icon: ChartColumn, module: 'reports', perm: 'report:finance' },
  { to: '/staff', label: 'people', icon: IdCard, perm: 'staff:read' },
  { to: '/roles', label: 'roles', icon: ShieldCheck, perm: 'role:manage' },
  { to: '/attendance', label: 'attendance', icon: UserCheck, module: 'attendance', perm: 'attendance:read' },
  { to: '/leave', label: 'leave', icon: CalendarCheck, module: 'attendance', perm: 'leave:approve' },
  { to: '/shifts', label: 'shifts', icon: CalendarRange, module: 'shifts', perm: 'shift:manage' },
  { to: '/payroll', label: 'payroll', icon: BadgeIndianRupee, module: 'payroll', perm: 'payroll:read' },
  { to: '/salaries', label: 'salaries', icon: Wallet, module: 'payroll', perm: 'payroll:read' },
  { to: '/me/attendance', label: 'myAttendance', icon: Fingerprint, module: 'attendance' },
  { to: '/me/leave', label: 'myLeave', icon: Plane, module: 'attendance' },
  { to: '/me/payslips', label: 'myPayslips', icon: FileBadge, module: 'payroll' },
  { to: '/patients', label: 'patients', icon: Users, module: 'patients', perm: 'patient:read' },
  { to: '/patient-portal', label: 'portal', icon: Smartphone, module: 'portal', perm: 'portal:approve' },
  { to: '/appointments', label: 'appointments', icon: CalendarDays, module: 'appointments', perm: 'appointment:read' },
  { to: '/appointments/queue', label: 'queue', icon: ListOrdered, module: 'appointments', perm: 'appointment:read' },
  { to: '/consult', label: 'consult', icon: ClipboardList, module: 'emr', perm: 'encounter:read' },
  { to: '/prescriptions', label: 'prescriptions', icon: FileText, module: 'prescriptions', perm: 'prescription:read' },
  { to: '/lab', label: 'lab', icon: FlaskRound, module: 'lab', perm: 'lab:read' },
  { to: '/lab/tests', label: 'labTests', icon: FlaskConical, module: 'lab', perm: 'lab:setup' },
  { to: '/radiology', label: 'radiology', icon: ScanLine, module: 'radiology', perm: 'rad:read' },
  { to: '/billing', label: 'billing', icon: Receipt, module: 'billing', perm: 'invoice:create' },
  { to: '/payments/links', label: 'paylinks', icon: Link2, module: 'billing', perm: 'payment:collect' },
  { to: '/payments/sheet', label: 'paysheet', icon: Sheet, module: 'billing', perm: 'report:finance' },
  { to: '/payments/gateways', label: 'gateways', icon: PlugZap, module: 'billing', perm: 'settings:manage' },
  { to: '/doctors', label: 'doctors', icon: Stethoscope, module: 'doctors', perm: 'doctor:read' },
  { to: '/doctors/schedules', label: 'schedules', icon: CalendarClock, module: 'doctors', perm: 'doctor:read' },
  { to: '/pharmacy', label: 'pos', icon: ShoppingBasket, module: 'pos', perm: 'pos:sell' },
  { to: '/pharmacy/queue', label: 'rxQueue', icon: Pill, module: 'dispense', perm: 'pharmacy:manage' },
  { to: '/pharmacy/sales', label: 'pharmSales', icon: ReceiptText, module: 'dispense', perm: 'pharmacy:manage' },
  { to: '/pharmacies', label: 'pharmacies', icon: Store, module: 'dispense', perm: 'pharmacy:admin' },
  { to: '/items', label: 'items', icon: Package, module: 'inventory', perm: 'stock:view' },
  { to: '/stock', label: 'stock', icon: Boxes, module: 'inventory', perm: 'stock:view' },
  { to: '/purchase', label: 'purchase', icon: ShoppingCart, module: 'inventory', perm: 'stock:view' },
  { to: '/suppliers', label: 'suppliers', icon: Truck, module: 'inventory', perm: 'stock:view' },
  { to: '/stock/places', label: 'places', icon: Warehouse, module: 'inventory', perm: 'stock:view' },
  { to: '/department', label: 'department', icon: PackageOpen, module: 'department_use', perm: ['item:request', 'item:issue', 'item:use', 'stock:view'] },
  { to: '/emergency', label: 'emergency', icon: Siren, module: 'emergency', perm: 'emergency:manage' },
  { to: '/beds', label: 'beds', icon: BedDouble, module: 'ipd', perm: 'bed:manage' },
  { to: '/beds/setup', label: 'wards', icon: BedSingle, module: 'ipd', perm: 'ward:manage' },
  { to: '/subscription', label: 'subscription', icon: Gem, perm: 'subscription:view' },
  { to: '/audit', label: 'audit', icon: ScrollText, perm: 'audit:view' },
  { to: '/departments', label: 'departments', icon: LayoutGrid, perm: 'settings:manage' },
  { to: '/account', label: 'account', icon: Landmark, perm: 'settings:manage' },
  { to: '/settings', label: 'settings', icon: Settings, perm: 'settings:manage' },
]

/** Pages that still open once the subscription has ended (Doc 08 §6), for admins only. */
export const OPEN_WHEN_ENDED = ['/subscription']

/** A paused module stays in the menu: its page says it is temporarily unavailable. */
export const visible = <E extends { to: string; module?: string; perm?: string | string[] }>(entries: E[], me: Pick<Me, 'modules' | 'user' | 'subscription' | 'perms'>) => {
  const ended = hasEnded(me.subscription)
  return entries.filter((e) => (!e.module || e.module in me.modules) && (!e.perm || [e.perm].flat().some((p) => can(me, p))) && (!ended || (me.user.admin && OPEN_WHEN_ENDED.includes(e.to))))
}
