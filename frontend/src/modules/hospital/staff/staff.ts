import { useQuery } from '@tanstack/react-query'
import { Briefcase, Building2, Calculator, ConciergeBell, FlaskRound, HardHat, HeartPulse, Pill, Stethoscope, type LucideIcon } from 'lucide-react'
import type { Tone } from '../../../ui/styles.ts'
import { hospital } from '../api.ts'
import type { Branch } from '../session.ts'

export type Login = 'none' | 'invited' | 'active' | 'disabled'
export type RoleHeld = { roleId: string; name: string; admin: boolean; branchId: string | null }
export type Staff = {
  id: string; code: string; name: string; email: string; phone: string; username: string
  jobType: JobType; departmentId: string | null; branchId: string | null; gender: string; joinedOn: string
  employed: boolean; login: Login; temporary: boolean; loginRequested: boolean; rolePending: boolean; owner?: boolean; linkOpen: boolean; lastLogin: string | null; roles: RoleHeld[]; self: boolean
}
export type Role = { id: string; name: string; systemKey: string; description: string; perms: string[]; people: number }
export type Perm = { key: string; label: string; module?: string }
export type PermGroup = { name: string; icon: string; perms: Perm[] }
export type Department = { id: string; branchId: string; name: string; active: boolean }
export type Options = { jobTypes: Record<JobType, string>; branches: Branch[]; departments: Department[]; roles: Role[]; catalogue: PermGroup[]; slug: string }
export type Issued = { username?: string; password?: string; emailed?: string }

export type JobType = 'doctor' | 'nurse' | 'hr' | 'receptionist' | 'accountant' | 'pharmacist' | 'lab_tech' | 'administration' | 'support'

/** demo STAFF_TYPES: what someone does, in the demo's order. */
export const JOBS: { key: JobType; icon: LucideIcon; tone: Tone }[] = [
  { key: 'doctor', icon: Stethoscope, tone: 'teal' },
  { key: 'nurse', icon: HeartPulse, tone: 'rose' },
  { key: 'hr', icon: Briefcase, tone: 'violet' },
  { key: 'receptionist', icon: ConciergeBell, tone: 'sky' },
  { key: 'accountant', icon: Calculator, tone: 'amber' },
  { key: 'pharmacist', icon: Pill, tone: 'emerald' },
  { key: 'lab_tech', icon: FlaskRound, tone: 'sky' },
  { key: 'administration', icon: Building2, tone: 'slate' },
  { key: 'support', icon: HardHat, tone: 'slate' },
]
export const jobOf = (k: string) => JOBS.find((j) => j.key === k) ?? JOBS[JOBS.length - 1]

/** demo LOGIN */
export const LOGIN: Record<Login, Tone> = { active: 'emerald', invited: 'amber', none: 'slate', disabled: 'rose' }

export const useStaff = () => useQuery({ queryKey: ['staff'], queryFn: () => hospital.get<{ staff: Staff[] }>('/staff') })
export const useOptions = () => useQuery({ queryKey: ['staff', 'options'], queryFn: () => hospital.get<Options>('/staff/options') })

/** demo makeUsername: "Dr. Riya Kapoor" → riya.kapoor. The server says if it is taken, with a free one. */
export function makeUsername(name: string) {
  const base = name.replace(/^Dr\.?\s*/i, '').toLowerCase().replace(/[^a-z ]/g, '').trim().replace(/\s+/g, '.')
  return base.slice(0, 40)
}

/** Indian mobile as the server keeps it: +919830012345 → 98300 12345. */
export const showPhone = (p: string) => (p.startsWith('+91') ? `${p.slice(3, 8)} ${p.slice(8)}` : p)

const escape = (s: string) => s.replace(/[&<>"']/g, (c) => `&#${c.charCodeAt(0)};`)

/** demo printSlip. Returns false when the browser blocked the window. */
export function printSlip(texts: { hospital: string; title: string; forWhom: string; page: string; username: string; password: string; rules: string; labels: [string, string, string] }) {
  const w = window.open('', '_blank', 'width=520,height=640')
  if (!w) return false
  const x = { ...texts, ...Object.fromEntries(Object.entries(texts).filter(([, v]) => typeof v === 'string').map(([k, v]) => [k, escape(v as string)])) } as typeof texts
  const [l1, l2, l3] = texts.labels.map(escape)
  w.document.write(`<!doctype html><meta charset="utf-8"><title>${x.title}</title>
    <body style="font-family:system-ui,sans-serif;padding:36px;color:#0f172a">
    <h2 style="margin:0">${x.hospital}</h2><p style="color:#64748b;margin-top:4px">${x.title}</p>
    <p>${x.forWhom}</p>
    <table cellpadding="8" style="border:1px solid #cbd5e1;border-collapse:collapse;font-size:15px">
    <tr><td style="color:#64748b">${l1}</td><td><b>${x.page}</b></td></tr>
    <tr><td style="color:#64748b">${l2}</td><td><b>${x.username}</b></td></tr>
    <tr><td style="color:#64748b">${l3}</td><td><b style="font-family:monospace">${x.password}</b></td></tr></table>
    <p style="font-size:13px;color:#475569;margin-top:20px">${x.rules}</p></body>`)
  w.document.close()
  w.focus()
  w.print()
  return true
}
