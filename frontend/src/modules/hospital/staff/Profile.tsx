import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Briefcase, CircleX, KeyRound, LifeBuoy, Pencil, Plus, ShieldCheck, Trash2, UserRound, X } from 'lucide-react'
import { useState } from 'react'
import { createPortal } from 'react-dom'
import { useTranslation } from 'react-i18next'
import { fmtDate } from '../../../lib/date.ts'
import { Button, IconButton } from '../../../ui/Button.tsx'
import { Badge, Note } from '../../../ui/display.tsx'
import { Field, Select } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { TONES, initials } from '../../../ui/styles.ts'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { hospital } from '../api.ts'
import { can, type Me } from '../session.ts'
import { LOGIN_ICON, loginActions, useAct, type Shown } from './actions.ts'
import { JOBS, LOGIN, jobOf, showPhone, type Options, type Staff } from './staff.ts'

/** demo admin renderProfile */
export function Profile({ e, me, opts, onShow, onClose }: { e: Staff; me: Me; opts: Options; onShow: (s: Shown) => void; onClose: () => void }) {
  const { t } = useTranslation()
  const act = useAct()
  const [editing, setEditing] = useState(false)
  const job = jobOf(e.jobType)
  const JobIcon = job.icon
  const dept = opts.departments.find((d) => d.id === e.departmentId)?.name ?? '—'
  const branch = opts.branches.find((b) => b.id === e.branchId)?.name ?? '—'
  const dl = (k: string, v: string) => <div><dt className="text-xs text-slate-500 dark:text-slate-400">{k}</dt><dd className="mt-0.5 break-words text-sm font-medium text-slate-900 dark:text-white">{v}</dd></div>
  const kv = (k: string, v: React.ReactNode) => <div className="flex items-center justify-between gap-3"><span className="text-slate-500 dark:text-slate-400">{k}</span><span className="text-right">{v}</span></div>
  const acts = loginActions(e, me)
  if (editing) return <EditDialog e={e} opts={opts} onClose={() => setEditing(false)} />

  return createPortal(
    <div className="modal overlay-blur fixed inset-0 z-[70] grid place-items-center bg-slate-900/50 p-4" onMouseDown={(x) => { if (x.target === x.currentTarget) onClose() }} onKeyDown={(x) => { if (x.key === 'Escape') onClose() }}>
      <div role="dialog" aria-modal="true" aria-label={e.name} className="modal-panel thin-scroll max-h-[92vh] w-full max-w-3xl overflow-y-auto rounded-2xl bg-white shadow-2xl dark:bg-slate-900">
        <div className="flex items-start gap-4 border-b border-slate-100 p-6 dark:border-slate-800">
          <span className={`grid h-14 w-14 shrink-0 place-items-center rounded-full text-base font-bold ${TONES[job.tone]}`}>{initials(e.name)}</span>
          <div className="min-w-0 flex-1">
            <div className="flex flex-wrap items-center gap-2"><h3 className="text-lg font-semibold text-slate-900 dark:text-white">{e.name}</h3><Badge tone={job.tone} icon={JobIcon}>{t(`staff.jobs.${e.jobType}`)}</Badge>{!e.employed && <Badge tone="rose">{t('staff.inactive')}</Badge>}</div>
            <p className="mt-0.5 text-sm text-slate-500 dark:text-slate-400">{e.code} · {dept} · {branch}</p>
          </div>
          <IconButton icon={X} label={t('common.close')} onClick={onClose} />
        </div>
        <div className="grid gap-6 p-6 md:grid-cols-2">
          <section>
            <h4 className="mb-3 flex items-center gap-2 text-sm font-semibold text-slate-900 dark:text-white"><Briefcase className="h-4 w-4 text-slate-400" />{t('staff.prof.employment')}</h4>
            <dl className="grid grid-cols-2 gap-4">
              {dl(t('staff.form.type'), t(`staff.jobs.${e.jobType}`))}{dl(t('staff.form.department'), dept)}{dl(t('staff.form.joined'), e.joinedOn ? fmtDate(e.joinedOn) : '—')}{dl(t('staff.form.branch'), branch)}
              {dl(t('staff.form.phone'), showPhone(e.phone) || '—')}{dl(t('staff.form.email'), e.email || '—')}
            </dl>
            <p className="mt-4 rounded-xl bg-slate-50 p-3 text-xs leading-relaxed text-slate-500 dark:bg-slate-800/60 dark:text-slate-400">{t('staff.prof.recordNote')}</p>
          </section>
          <section className="space-y-6">
            <Roles e={e} me={me} opts={opts} />
            <div>
              <h4 className="mb-3 flex items-center gap-2 text-sm font-semibold text-slate-900 dark:text-white"><KeyRound className="h-4 w-4 text-slate-400" />{t('staff.prof.login')}</h4>
              <div className="space-y-2.5 rounded-xl border border-slate-200 p-4 text-sm dark:border-slate-700">
                {kv(t('staff.prof.status'), <Badge tone={LOGIN[e.login]} icon={LOGIN_ICON[e.login]}>{t(`staff.login.${e.login}`)}</Badge>)}
                {e.username && kv(t('staff.cred.username'), <span className="font-mono text-[13px]">{e.username}</span>)}
                {e.login !== 'none' && kv(t('staff.cred.page'), <span className="font-mono text-[13px]">{window.location.host}</span>)}
                {e.temporary && kv(t('staff.prof.password'), t('staff.prof.temporary'))}
                {kv(t('staff.col.last'), e.lastLogin ? fmtDate(e.lastLogin) : '—')}
              </div>
              {me.user.admin && !me.persona && e.login === 'active' && !e.roles.some((r) => r.admin) && <Support e={e} />}
              <div className="mt-3 flex flex-wrap gap-2">
                {acts.map(([a, Icon, label]) => <Button key={a} icon={Icon} onClick={() => void act(a, e, onShow)}>{t(`staff.do.${label}`)}</Button>)}
                {acts.length === 0 && e.employed && !can(me, 'credential:issue') && <p className="text-xs text-slate-500">{t('staff.prof.onlyAdmin')}</p>}
              </div>
            </div>
          </section>
        </div>
        <div className="flex items-center justify-between gap-2 border-t border-slate-100 px-6 py-4 dark:border-slate-800">
          {can(me, 'staff:deactivate') && !e.self ? (e.employed
            ? <button type="button" className="text-sm font-semibold text-rose-600 hover:underline dark:text-rose-400" onClick={() => onShow({ kind: 'confirm', person: e, act: 'deactivate' })}>{t('staff.do.deactivate')}</button>
            : <button type="button" className="text-sm font-semibold text-emerald-600 hover:underline" onClick={() => void act('reactivate', e, onShow)}>{t('staff.do.reactivate')}</button>) : <span />}
          <div className="flex gap-2">
            <button type="button" className="h-9 rounded-xl border border-slate-200 px-4 text-sm font-semibold hover:bg-slate-50 dark:border-slate-700 dark:hover:bg-slate-800" onClick={onClose}>{t('common.close')}</button>
            {can(me, 'staff:update') && <Button kind="primary" icon={Pencil} onClick={() => setEditing(true)}>{t('staff.prof.edit')}</Button>}
          </div>
        </div>
      </div>
    </div>,
    document.body,
  )
}

type Pick = { roleId: string; branchId: string }

/** Roles held, each at one branch or at every branch. */
function Roles({ e, me, opts }: { e: Staff; me: Me; opts: Options }) {
  const { t } = useTranslation()
  const queries = useQueryClient()
  const submit = useSubmit()
  const held = e.roles.map((r) => ({ roleId: r.roleId, branchId: r.branchId ?? '' }))
  const [list, setList] = useState<Pick[]>(held)
  const [add, setAdd] = useState<Pick>({ roleId: '', branchId: e.branchId ?? '' })
  const editable = can(me, 'role:assign') && e.employed && !e.self
  const dirty = JSON.stringify(list) !== JSON.stringify(held)
  const where = (b: string) => (b ? opts.branches.find((x) => x.id === b)?.name ?? '—' : t('staff.everyBranch'))
  const role = (id: string) => opts.roles.find((r) => r.id === id)
  const perms = [...new Set(list.flatMap((p) => role(p.roleId)?.perms ?? []))]
  const isAdmin = (id: string) => role(id)?.systemKey === 'admin'

  const save = () => void submit.run(async () => {
    await hospital.put(`/staff/${e.id}/roles`, { roles: list })
    void queries.invalidateQueries({ queryKey: ['staff'] })
    toast(t('staff.prof.rolesSaved'), e.name, 'teal', ShieldCheck)
  })

  return (
    <div>
      <h4 className="mb-3 flex items-center gap-2 text-sm font-semibold text-slate-900 dark:text-white"><ShieldCheck className="h-4 w-4 text-slate-400" />{t('staff.prof.role')}</h4>
      {list.length === 0 && <p className="text-sm text-slate-500">{t('staff.noRoleSub')}</p>}
      <ul className="space-y-1.5">
        {list.map((p, i) => (
          <li key={`${p.roleId}@${p.branchId}`} className="flex items-center gap-2 rounded-xl border border-slate-200 px-3 py-2 text-sm dark:border-slate-700">
            <span className="min-w-0 flex-1"><span className="font-semibold">{role(p.roleId)?.name ?? '—'}</span> <span className="text-xs text-slate-500">· {where(p.branchId)}</span></span>
            {editable && <IconButton icon={Trash2} label={t('staff.prof.removeRole', { role: role(p.roleId)?.name ?? '' })} onClick={() => setList(list.filter((_, j) => j !== i))} />}
          </li>
        ))}
      </ul>
      {editable && (
        <div className="mt-3 grid gap-2 sm:grid-cols-[1fr_1fr_auto] sm:items-end">
          <Select label={t('staff.form.role')} value={add.roleId} onChange={(x) => setAdd({ roleId: x.target.value, branchId: isAdmin(x.target.value) ? '' : add.branchId })} options={[['', t('staff.form.select')], ...opts.roles.map((r): [string, string] => [r.id, r.name])]} />
          <Select label={t('staff.prof.at')} value={add.branchId} disabled={isAdmin(add.roleId)} onChange={(x) => setAdd({ ...add, branchId: x.target.value })} options={[['', t('staff.everyBranch')], ...opts.branches.map((b): [string, string] => [b.id, b.name])]} />
          <Button icon={Plus} disabled={!add.roleId || list.some((p) => p.roleId === add.roleId && p.branchId === add.branchId)} onClick={() => { setList([...list, add]); setAdd({ roleId: '', branchId: e.branchId ?? '' }) }}>{t('staff.prof.addRole')}</Button>
        </div>
      )}
      <div className="mt-3 flex flex-wrap gap-1.5">
        {perms.slice(0, 9).map((p) => <span key={p} className="rounded-md bg-slate-100 px-2 py-0.5 font-mono text-[11px] text-slate-600 dark:bg-slate-800 dark:text-slate-300">{p}</span>)}
        {perms.length > 9 && <span className="text-[11px] text-slate-400">{t('staff.prof.more', { n: perms.length - 9 })}</span>}
        {list.length > 0 && perms.length === 0 && <span className="text-xs text-slate-500">{t('staff.prof.selfService')}</span>}
      </div>
      {submit.error && <div className="mt-3"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
      {editable && dirty && (
        <div className="mt-3 flex justify-end gap-2">
          <Button onClick={() => setList(held)} disabled={submit.busy}>{t('roles2.discard')}</Button>
          <Button kind="primary" onClick={save} disabled={submit.busy}>{t('staff.prof.saveRoles')}</Button>
        </div>
      )}
    </div>
  )
}

function EditDialog({ e, opts, onClose }: { e: Staff; opts: Options; onClose: () => void }) {
  const { t } = useTranslation()
  const queries = useQueryClient()
  const submit = useSubmit()
  const [d, setD] = useState({ jobType: e.jobType as string, name: e.name, phone: showPhone(e.phone), email: e.email, gender: e.gender, joinedOn: e.joinedOn, departmentId: e.departmentId ?? '', branchId: e.branchId ?? '' })
  const set = (k: keyof typeof d) => (x: { target: { value: string } }) => setD({ ...d, [k]: x.target.value })
  const departments = opts.departments.filter((x) => x.branchId === d.branchId)
  return (
    <Modal title={t('staff.prof.editTitle', { name: e.name })} sub={e.code} icon={UserRound} size="max-w-2xl" submit={submit} onClose={onClose}
      onSubmit={() => {
        if (!d.name.trim() || !d.phone.trim()) return submit.fail({ ...(d.name.trim() ? {} : { name: t('common.required') }), ...(d.phone.trim() ? {} : { phone: t('common.required') }) })
        void submit.run(async () => {
          await hospital.put(`/staff/${e.id}`, d)
          void queries.invalidateQueries({ queryKey: ['staff'] })
          toast(t('staff.prof.saved'), d.name, 'teal', UserRound)
          onClose()
        })
      }}>
      <div className="grid gap-4 sm:grid-cols-2">
        <Select label={t('staff.form.type')} value={d.jobType} onChange={set('jobType')} error={submit.fields.jobType} options={JOBS.map((j): [string, string] => [j.key, t(`staff.jobs.${j.key}`)])} />
        <Field label={t('staff.form.name')} required maxLength={100} value={d.name} onChange={set('name')} error={submit.fields.name} />
        <Field label={t('staff.form.phone')} type="tel" required maxLength={16} value={d.phone} onChange={set('phone')} error={submit.fields.phone} />
        <Field label={t('staff.form.email')} type="email" maxLength={254} value={d.email} onChange={set('email')} error={submit.fields.email} />
        <Select label={t('staff.form.gender')} value={d.gender} onChange={set('gender')} error={submit.fields.gender} options={[['', t('staff.form.select')], ['female', t('staff.gender.female')], ['male', t('staff.gender.male')], ['other', t('staff.gender.other')]]} />
        <Field label={t('staff.form.joined')} type="date" value={d.joinedOn} onChange={set('joinedOn')} error={submit.fields.joinedOn} />
        <Select label={t('staff.form.branch')} value={d.branchId} onChange={(x) => setD({ ...d, branchId: x.target.value, departmentId: '' })} error={submit.fields.branchId} options={opts.branches.map((b): [string, string] => [b.id, b.name])} />
        <Select label={t('staff.form.department')} value={d.departmentId} onChange={set('departmentId')} error={submit.fields.departmentId} options={[['', t('staff.form.noDept')], ...departments.map((x): [string, string] => [x.id, x.name])]} />
        {submit.error && <div className="sm:col-span-2"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
      </div>
    </Modal>
  )
}

/** Doc 09 §1: an admin may let HMS support view as a staff member, for a limited time. */
function Support({ e }: { e: Staff }) {
  const { t } = useTranslation()
  const queries = useQueryClient()
  const q = useQuery({ queryKey: ['staff', e.id], queryFn: () => hospital.get<Staff & { support: boolean; supportUntil: string | null }>(`/staff/${e.id}`) })
  const submit = useSubmit()
  const set = (allow: boolean, hours = 0) => void submit.run(async () => {
    await hospital.put(`/staff/${e.id}/support-access`, allow ? { allow, hours } : { allow })
    await queries.invalidateQueries({ queryKey: ['staff', e.id] })
    toast(t(allow ? 'staff.prof.supportOn' : 'staff.prof.supportOff'), e.name, allow ? 'violet' : 'slate', LifeBuoy)
  })
  const on = q.data?.support
  return (
    <div className="mt-3 rounded-xl border border-slate-200 p-3 text-sm dark:border-slate-700">
      <p className="flex items-center gap-2 font-medium"><LifeBuoy className="h-4 w-4 text-slate-400" />{t('staff.prof.support')}</p>
      <p className="mt-1 text-xs text-slate-500">{on && q.data?.supportUntil ? t('staff.prof.supportUntil', { date: fmtDate(q.data.supportUntil) }) : t('staff.prof.supportText')}</p>
      <div className="mt-2 flex flex-wrap gap-2">
        {on ? <Button size="h-8 px-3" disabled={submit.busy} onClick={() => set(false)}>{t('staff.prof.supportStop')}</Button> : <>
          <Button size="h-8 px-3" disabled={submit.busy || !q.data} onClick={() => set(true, 24)}>{t('staff.prof.support24')}</Button>
          <Button size="h-8 px-3" disabled={submit.busy || !q.data} onClick={() => set(true, 168)}>{t('staff.prof.support7')}</Button></>}
      </div>
      {submit.error && <p className="mt-2 text-xs font-medium text-rose-600 dark:text-rose-400" role="alert">{submit.error}</p>}
    </div>
  )
}
