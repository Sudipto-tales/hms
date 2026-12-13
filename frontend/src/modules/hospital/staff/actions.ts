import { useQueryClient } from '@tanstack/react-query'
import type { TFunction } from 'i18next'
import { Ban, CircleCheck, CircleX, KeyRound, Lock, LockOpen, LogOut, Mail, Minus, Printer, RotateCcw, Send, UserCheck, type LucideIcon } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { ApiError } from '../../../lib/api.ts'
import { toast } from '../../../ui/toast.ts'
import { hospital } from '../api.ts'
import { can, useHospital, type Me } from '../session.ts'
import { printSlip, type Issued, type Login, type Options, type Staff } from './staff.ts'

export type Shown = { kind: 'profile'; id: string } | { kind: 'issued'; person: Staff; issued: Issued; mode: 'create' | 'reset' } | { kind: 'login'; person: Staff } | { kind: 'confirm'; person: Staff; act: 'disable' | 'deactivate' }

export const LOGIN_ICON: Record<Login, LucideIcon> = { active: CircleCheck, invited: Mail, none: Minus, disabled: Ban }

export const signInPage = () => window.location.host


export function useSlip() {
  const { t } = useTranslation()
  const { name } = useHospital()
  return (e: Pick<Staff, 'name' | 'code'> & { job: string }, username: string, password: string) => {
    const ok = printSlip({ hospital: name, title: t('staff.slip.title'), forWhom: t('staff.slip.for', { name: e.name, code: e.code, job: e.job }), page: window.location.origin, username, password,
      rules: t('staff.slip.rules'), labels: [t('staff.cred.page'), t('staff.cred.username'), t('staff.cred.password')] })
    if (!ok) toast(t('staff.slip.blocked'), t('staff.slip.blockedText'), 'amber', Printer)
  }
}

export function roleLine(e: Staff, opts: Options, t: TFunction) {
  if (e.roles.length === 0) return { name: t('staff.noRole'), sub: t('staff.noRoleSub') }
  const where = (b: string | null) => (b ? opts.branches.find((x) => x.id === b)?.name ?? '' : t('staff.everyBranch'))
  const first = e.roles[0]
  const role = opts.roles.find((r) => r.id === first.roleId)
  const more = e.roles.length > 1 ? ` +${e.roles.length - 1}` : ''
  return { name: first.name + more, sub: `${role?.systemKey === 'admin' ? t('staff.allPerms') : t('staff.perms', { count: role?.perms.length ?? 0 })} · ${where(first.branchId)}` }
}

type DoKey = 'createLogin' | 'resend' | 'reset' | 'disable' | 'enable' | 'signout' | 'requestLogin'

export function loginActions(e: Staff, me: Me): [act: 'create' | 'reset' | 'disable' | 'enable' | 'signout' | 'request', icon: LucideIcon, label: DoKey][] {
  if (e.self || !e.employed) return []
  if (!can(me, 'credential:issue')) return e.login === 'none' && !e.loginRequested && can(me, 'staff:update') ? [['request', KeyRound, 'requestLogin']] : []
  const a: ReturnType<typeof loginActions> = []
  if (e.login === 'none') a.push(['create', KeyRound, 'createLogin'])
  if (e.login === 'invited') a.push(['reset', Send, 'resend'])
  if (e.login === 'active') a.push(['reset', RotateCcw, 'reset'])
  if (e.login === 'active' || e.login === 'invited') a.push(['disable', Lock, 'disable'])
  if (e.login === 'disabled') a.push(['enable', LockOpen, 'enable'])
  if (e.login === 'active') a.push(['signout', LogOut, 'signout'])
  return a
}

/** The row menu's and the profile's actions. */
export function useAct() {
  const { t } = useTranslation()
  const queries = useQueryClient()
  return async (a: 'create' | 'reset' | 'disable' | 'enable' | 'signout' | 'reactivate' | 'request', e: Staff, show: (s: Shown) => void) => {
    if (a === 'create' || a === 'reset') return show({ kind: 'login', person: e })
    if (a === 'disable') return show({ kind: 'confirm', person: e, act: 'disable' })
    const path = { enable: 'login/enable', signout: 'signout', reactivate: 'reactivate', request: 'login/request' }[a]
    try {
      await hospital.post(`/staff/${e.id}/${path}`)
      toast(t(`staff.done.${a}`), e.name, a === 'signout' ? 'slate' : a === 'request' ? 'violet' : 'emerald', a === 'signout' ? LogOut : a === 'enable' ? LockOpen : a === 'request' ? KeyRound : UserCheck)
    } catch (err) {
      toast(err instanceof ApiError ? err.message : t('common.serverError'), '', 'rose', CircleX)
    } finally {
      void queries.invalidateQueries({ queryKey: ['staff'] })
    }
  }
}

