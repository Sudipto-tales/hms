import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowRightLeft, ArrowUpRight, CircleX, Crown, History, KeyRound, MonitorSmartphone, ShieldCheck, Smartphone, UserCog } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { fmtDate, fmtDateTime } from '../../../lib/date.ts'
import { Button } from '../../../ui/Button.tsx'
import { Badge, Note } from '../../../ui/display.tsx'
import { Field, Select } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { Failed, Loading } from '../../../ui/states.tsx'
import { CARD, initials, TONES } from '../../../ui/styles.ts'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import type { AuditRow } from '../../../ui/AuditLog.tsx'
import { hospital } from '../api.ts'

type Mine = { name: string; email: string; phone: string; username: string; passwordChangedAt: string | null; passwordAgeDays: number | null; owner: boolean; ownerName: string; lastLoginAt: string | null; question: boolean; admin: boolean }

/** demo pages-admin renderAccount "Owner & security": the signed-in admin's own account. */
export function OwnerCard() {
  const { t } = useTranslation()
  const q = useQuery({ queryKey: ['account', 'me'], queryFn: () => hospital.get<Mine>('/account/me') })
  const [changing, setChanging] = useState(false)
  const [moving, setMoving] = useState(false)
  const m = q.data
  const row = (Icon: typeof KeyRound, label: string, sub: string, right?: React.ReactNode) => (
    <div className="flex items-center gap-3 py-3"><Icon className="h-4 w-4 shrink-0 text-slate-400" />
      <div className="min-w-0 flex-1"><p className="text-sm font-medium text-slate-900 dark:text-white">{label}</p><p className="text-xs text-slate-500 dark:text-slate-400">{sub}</p></div>{right}</div>
  )
  return (
    <section className={`${CARD} overflow-hidden`}>
      <header className="flex items-center gap-3 border-b border-slate-100 px-5 py-4 dark:border-slate-800">
        <span className={`grid h-10 w-10 place-items-center rounded-xl ${TONES.violet}`}><UserCog className="h-4 w-4" /></span>
        <div className="min-w-0 flex-1"><div className="flex flex-wrap items-center gap-2"><h3 className="font-semibold text-slate-900 dark:text-white">{t('acct.owner.title')}</h3>{m && <Badge tone="emerald" icon={ShieldCheck}>{t('acct.owner.secured')}</Badge>}</div>
          <p className="text-xs text-slate-500 dark:text-slate-400">{t('acct.owner.sub')}</p></div>
      </header>
      {!m ? (q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />) : (
        <div className="p-5">
          <div className="flex items-center gap-3 rounded-xl bg-gradient-to-r from-violet-50 to-transparent p-3 dark:from-violet-500/10">
            <span className={`grid h-11 w-11 shrink-0 place-items-center rounded-full text-sm font-bold ${TONES.violet}`}>{initials(m.name)}</span>
            <div className="min-w-0"><p className="truncate font-semibold text-slate-900 dark:text-white">{m.name}</p><p className="truncate text-xs text-slate-500 dark:text-slate-400">{[m.email, m.phone].filter(Boolean).join(' · ')}</p></div>
          </div>
          <div className="mt-2 divide-y divide-slate-100 dark:divide-slate-800">
            {row(Smartphone, t('acct.owner.check'), t(m.admin ? 'acct.owner.checkOn' : 'acct.owner.checkStaff'))}
            {row(KeyRound, t('acct.owner.password'), m.passwordAgeDays != null ? t('acct.owner.changed', { count: m.passwordAgeDays }) : '—',
              <Button size="h-8 px-3" onClick={() => setChanging(true)}>{t('acct.owner.change')}</Button>)}
            {row(MonitorSmartphone, t('acct.owner.sessions'), m.lastLoginAt ? t('acct.owner.lastLogin', { date: fmtDateTime(m.lastLoginAt) }) : '—')}
            {m.owner
              ? row(ArrowRightLeft, t('acct.owner.transfer'), t('acct.owner.transferSub'), <Button size="h-8 px-3" onClick={() => setMoving(true)}>{t('acct.owner.transferBtn')}</Button>)
              : row(Crown, t('acct.owner.ownerIs'), m.ownerName || '—')}
          </div>
        </div>
      )}
      {changing && <ChangePassword onClose={() => setChanging(false)} />}
      {moving && <Transfer onClose={() => setMoving(false)} />}
    </section>
  )
}

function ChangePassword({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation()
  const queries = useQueryClient()
  const submit = useSubmit()
  const [password, setPassword] = useState('')
  const [repeat, setRepeat] = useState('')
  const send = () => {
    if ([...password].length < 12) return submit.fail({ password: t('invite.short') })
    if (password !== repeat) return submit.fail({ repeat: t('invite.mismatch') })
    void submit.run(async () => {
      await hospital.post('/auth/password/change', { password })
      void queries.invalidateQueries({ queryKey: ['account', 'me'] })
      toast(t('acct.owner.changedToast'), '', 'teal', KeyRound)
      onClose()
    })
  }
  return (
    <Modal title={t('acct.owner.changeTitle')} icon={KeyRound} ok={t('acct.owner.change')} submit={submit} onSubmit={send} onClose={onClose}>
      <div className="space-y-4">
        <Field label={t('invite.password')} hint={t('invite.hint')} type="password" autoComplete="new-password" maxLength={128} value={password} onChange={(e) => setPassword(e.target.value)} error={submit.fields.password} />
        <Field label={t('invite.repeat')} type="password" autoComplete="new-password" maxLength={128} value={repeat} onChange={(e) => setRepeat(e.target.value)} error={submit.fields.repeat} />
        {submit.error && <Note tone="rose" icon={CircleX}>{submit.error}</Note>}
      </div>
    </Modal>
  )
}

/** demo "Recent changes": this page's own entries from the audit log. */
export function RecentCard() {
  const { t } = useTranslation()
  const q = useQuery({ queryKey: ['account', 'history'], queryFn: () => hospital.get<{ rows: AuditRow[]; people: { id: string; name: string }[] }>('/audit?action=settings.account.') })
  const name = (id: string | null) => q.data?.people.find((p) => p.id === id)?.name ?? t('audit.system')
  return (
    <section className={`${CARD} overflow-hidden`}>
      <header className="flex items-center gap-3 border-b border-slate-100 px-5 py-4 dark:border-slate-800">
        <span className={`grid h-10 w-10 place-items-center rounded-xl ${TONES.slate}`}><History className="h-4 w-4" /></span>
        <div className="flex-1"><h3 className="font-semibold text-slate-900 dark:text-white">{t('acct.recent.title')}</h3><p className="text-xs text-slate-500 dark:text-slate-400">{t('acct.recent.sub')}</p></div>
        <Link to="/audit" aria-label={t('acct.recent.open')} className="grid h-8 w-8 place-items-center rounded-xl border border-slate-200 text-slate-500 hover:bg-slate-50 dark:border-slate-700 dark:hover:bg-slate-800"><ArrowUpRight className="h-4 w-4" /></Link>
      </header>
      {!q.data ? (q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />) : q.data.rows.length === 0 ? (
        <p className="px-5 py-6 text-sm text-slate-500">{t('acct.recent.none')}</p>
      ) : (
        <ol className="relative mx-5 my-4 space-y-4 border-l border-slate-200 pl-5 dark:border-slate-700">
          {q.data.rows.slice(0, 6).map((r) => (
            <li key={r.seq} className="relative">
              <span className="absolute -left-[27px] top-1 h-3 w-3 rounded-full border-2 border-white bg-teal-500 dark:border-slate-900" />
              <p className="text-sm font-medium text-slate-900 dark:text-white">{t(`acct.recent.actions.${r.action.replace('settings.account.', '') as 'org_saved'}`, { defaultValue: r.action })}</p>
              <p className="text-xs text-slate-500 dark:text-slate-400">{name(r.userId)} · {fmtDate(r.at)}</p>
            </li>
          ))}
        </ol>
      )}
    </section>
  )
}

type Person = { id: string; name: string; login: string; employed: boolean; self: boolean; roles: { admin: boolean }[] }

/** Hand ownership to another admin: the password again, then a code to each of the two people. */
function Transfer({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation()
  const queries = useQueryClient()
  const submit = useSubmit()
  const staff = useQuery({ queryKey: ['staff'], queryFn: () => hospital.get<{ staff: Person[] }>('/staff') })
  const admins = (staff.data?.staff ?? []).filter((p) => !p.self && p.employed && p.login === 'active' && p.roles.some((r) => r.admin))
  const [to, setTo] = useState('')
  const [sent, setSent] = useState<string | null>(null)
  const [mine, setMine] = useState('')
  const [theirs, setTheirs] = useState('')
  const start = () => {
    if (!to) return submit.fail({ to: t('acct.owner.pick') })
    void submit.run(async () => {
      const r = await hospital.post<{ to: string }>('/account/owner/transfer', { to })
      setSent(r.to)
    })
  }
  const confirm = () => {
    const bad: Record<string, string> = {}
    if (!/^\d{6}$/.test(mine)) bad.mine = t('login.sixDigits')
    if (!/^\d{6}$/.test(theirs)) bad.theirs = t('login.sixDigits')
    if (Object.keys(bad).length) return submit.fail(bad)
    void submit.run(async () => {
      const r = await hospital.post<{ owner: string }>('/account/owner/transfer/confirm', { mine, theirs })
      void queries.invalidateQueries({ queryKey: ['account', 'me'] })
      void queries.invalidateQueries({ queryKey: ['staff'] })
      toast(t('acct.owner.moved'), r.owner, 'violet', Crown)
      onClose()
    }, (e) => {
      if (e.code !== 'transfer_failed' && e.code !== 'transfer_gone') return false
      setSent(null)
      setMine('')
      setTheirs('')
      submit.fail({}, e.message)
      return true
    })
  }
  return (
    <Modal title={t('acct.owner.transferTitle')} icon={ArrowRightLeft} tone="violet" ok={t(sent ? 'acct.owner.confirm' : 'acct.owner.sendCodes')} submit={submit} onSubmit={sent ? confirm : start} onClose={onClose}>
      <div className="space-y-4">
        {!sent ? (
          <>
            <p className="text-sm text-slate-600 dark:text-slate-300">{t('acct.owner.transferText')}</p>
            {staff.isError ? <Failed onRetry={() => void staff.refetch()} /> : !staff.data ? <Loading />
              : admins.length === 0 ? <Note tone="amber" icon={CircleX}>{t('acct.owner.noAdmins')}</Note>
              : <Select label={t('acct.owner.newOwner')} value={to} onChange={(e) => setTo(e.target.value)} error={submit.fields.to} options={[['', t('acct.owner.pick')], ...admins.map((p): [string, string] => [p.id, p.name])]} />}
          </>
        ) : (
          <>
            <p className="text-sm text-slate-600 dark:text-slate-300">{t('acct.owner.codesSent', { name: sent })}</p>
            <Field label={t('acct.owner.yourCode')} inputMode="numeric" autoComplete="one-time-code" maxLength={6} mono value={mine} onChange={(e) => setMine(e.target.value.replace(/\D/g, ''))} error={submit.fields.mine} />
            <Field label={t('acct.owner.theirCode', { name: sent })} inputMode="numeric" autoComplete="off" maxLength={6} mono value={theirs} onChange={(e) => setTheirs(e.target.value.replace(/\D/g, ''))} error={submit.fields.theirs} />
          </>
        )}
        {submit.error && <Note tone="rose" icon={CircleX}>{submit.error}</Note>}
      </div>
    </Modal>
  )
}
