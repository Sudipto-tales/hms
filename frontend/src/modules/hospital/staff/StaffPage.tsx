import { useQueryClient } from '@tanstack/react-query'
import { CircleCheck, Crown, KeyRound, EllipsisVertical, Hourglass, Lock, Search, ShieldCheck, UserCheck, UserPlus, UserRound, Users, UserX } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useSearchParams } from 'react-router'
import { fmtDate } from '../../../lib/date.ts'
import { Button } from '../../../ui/Button.tsx'
import { Badge, Tile } from '../../../ui/display.tsx'
import { Menu, MenuItem } from '../../../ui/Menu.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { Page } from '../../../ui/Page.tsx'
import { Empty, Failed, Loading, NoAccess } from '../../../ui/states.tsx'
import { CARD, TONES, initials } from '../../../ui/styles.ts'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { hospital } from '../api.ts'
import { can, useHospital, useMe, type Me } from '../session.ts'
import { LOGIN_ICON, loginActions, roleLine, useAct, type Shown } from './actions.ts'
import { AddEmployee } from './AddEmployee.tsx'
import { Credentials, LoginDialog } from './Credentials.tsx'
import { Profile } from './Profile.tsx'
import { JOBS, LOGIN, jobOf, useOptions, useStaff, type Login, type Options, type Staff } from './staff.ts'

/** demo admin renderEmployees + renderEmpRows + openMenu. */
export default function StaffPage() {
  const { t } = useTranslation()
  const me = useMe()
  const { name } = useHospital()
  const find = useSearchParams()[0].get('find') ?? ''
  const crumbs: [string, string?][] = [[name, '/'], [t('hshell.people')]]
  if (!can(me, 'staff:read')) return <Page title={t('hshell.people')} crumbs={crumbs}><div className={CARD}><NoAccess /></div></Page>
  return <Page title={t('hshell.people')} sub={t('staff.sub')} crumbs={crumbs}><Loaded key={find} me={me} find={find} /></Page>
}

type Access = 'all' | Login | 'requested' | 'rolepending'

function Loaded({ me, find }: { me: Me; find: string }) {
  const { t } = useTranslation()
  const staff = useStaff()
  const opts = useOptions()
  const [q, setQ] = useState(find)
  const [job, setJob] = useState('all')
  const [access, setAccess] = useState<Access>('all')
  const [adding, setAdding] = useState(false)
  const [shown, setShown] = useState<Shown | null>(null)
  const all = useMemo(() => staff.data?.staff ?? [], [staff.data])
  const rows = useMemo(() => {
    const needle = q.trim().toLowerCase()
    const fits = (e: Staff) => access === 'all' || (access === 'requested' ? e.loginRequested : access === 'rolepending' ? e.rolePending : e.login === access)
    return all.filter((e) => (job === 'all' || e.jobType === job) && fits(e)
      && (!needle || [e.name, e.code, e.username, e.email].some((v) => v.toLowerCase().includes(needle))))
  }, [all, q, job, access])

  if (!staff.data || !opts.data) {
    return <div className={CARD}>{staff.isError || opts.isError ? <Failed onRetry={() => { void staff.refetch(); void opts.refetch() }} /> : <Loading />}</div>
  }
  const n = (f: (e: Staff) => boolean) => all.filter(f).length
  const th = 'px-3 py-3 font-semibold'
  return (
    <div className="fade-in space-y-5">
      <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
        <Tile icon={Users} tone="teal" label={t('staff.tiles.employed')} value={n((e) => e.employed)} />
        <Tile icon={CircleCheck} tone="emerald" label={t('staff.tiles.canSignIn')} value={n((e) => e.employed && e.login === 'active')} />
        <Tile icon={Hourglass} tone="amber" label={t('staff.tiles.pending')} value={n((e) => e.employed && (e.login === 'invited' || e.loginRequested || e.rolePending))} />
        <Tile icon={UserX} tone="slate" label={t('staff.tiles.noLogin')} value={n((e) => e.login === 'none' || e.login === 'disabled')} />
      </div>
      <div className={CARD}>
        <div className="flex flex-wrap items-center gap-2 border-b border-slate-100 px-4 py-3 dark:border-slate-800">
          <div className="relative min-w-[200px] flex-1 sm:max-w-xs">
            <Search className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-slate-400" />
            <input type="search" value={q} onChange={(e) => setQ(e.target.value)} placeholder={t('staff.search')} className="adm-select w-full !pl-9" aria-label={t('staff.searchLabel')} maxLength={100} />
          </div>
          <select className="adm-select" value={job} onChange={(e) => setJob(e.target.value)} aria-label={t('staff.jobType')}>
            <option value="all">{t('staff.allJobs')}</option>
            {JOBS.map((j) => <option key={j.key} value={j.key}>{t(`staff.jobs.${j.key}`)}</option>)}
          </select>
          <select className="adm-select" value={access} onChange={(e) => setAccess(e.target.value as Access)} aria-label={t('staff.access')}>
            {(['all', 'active', 'invited', 'requested', 'rolepending', 'none', 'disabled'] as const).map((v) => <option key={v} value={v}>{t(`staff.accessFilter.${v}`)}</option>)}
          </select>
          <span className="flex-1" />
          {can(me, 'staff:create') && <Button kind="primary" icon={UserPlus} onClick={() => setAdding(true)}>{t('staff.add')}</Button>}
        </div>
        <div className="relative overflow-x-auto thin-scroll">
          <table className="w-full min-w-[860px] text-left text-sm">
            <thead className="text-[11px] uppercase tracking-wider text-slate-500 dark:text-slate-400">
              <tr className="border-b border-slate-100 dark:border-slate-800">
                <th className="px-5 py-3 font-semibold">{t('staff.col.employee')}</th>
                <th className={th}>{t('staff.col.job')}</th>
                <th className={th}>{t('staff.col.role')}</th>
                <th className={th}>{t('staff.col.login')}</th>
                <th className={th}>{t('staff.col.last')}</th>
                <th className="px-5 py-3"><span className="sr-only">{t('staff.col.actions')}</span></th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-100 dark:divide-slate-800">
              {rows.map((e) => <Row key={e.id} e={e} me={me} opts={opts.data} onShow={setShown} />)}
            </tbody>
          </table>
        </div>
        {rows.length === 0 && (all.length === 0
          ? <Empty icon={Users} tone="teal" title={t('staff.none')} text={t('staff.noneText')} />
          : <div className="px-5 py-12 text-center text-sm text-slate-500">{t('staff.noMatch')}</div>)}
        <div className="border-t border-slate-100 px-5 py-3 text-xs text-slate-500 dark:border-slate-800 dark:text-slate-400">{t('staff.showing', { n: rows.length, total: all.length })}</div>
      </div>
      {adding && <AddEmployee opts={opts.data} onClose={() => setAdding(false)} onView={(id) => { setAdding(false); setShown({ kind: 'profile', id }) }} />}
      <Shown shown={shown} setShown={setShown} me={me} opts={opts.data} staff={all} />
    </div>
  )
}

function Row({ e, me, opts, onShow }: { e: Staff; me: Me; opts: Options; onShow: (s: Shown) => void }) {
  const { t } = useTranslation()
  const job = jobOf(e.jobType)
  const JobIcon = job.icon
  const role = roleLine(e, opts, t)
  const dept = opts.departments.find((d) => d.id === e.departmentId)?.name ?? '—'
  return (
    <tr className={`transition hover:bg-slate-50 dark:hover:bg-slate-800/40 ${e.employed ? '' : 'opacity-50'}`}>
      <td className="px-5 py-3">
        <button type="button" className="flex items-center gap-3 text-left" onClick={() => onShow({ kind: 'profile', id: e.id })}>
          <span className={`grid h-9 w-9 shrink-0 place-items-center rounded-full text-xs font-bold ${TONES[job.tone]}`}>{initials(e.name)}</span>
          <span className="min-w-0"><span className="flex items-center gap-1.5"><span className="truncate font-medium text-slate-900 dark:text-white">{e.name}</span>{e.owner && <Badge tone="violet" icon={Crown}>{t('staff.owner')}</Badge>}</span><span className="block text-xs text-slate-500 dark:text-slate-400">{e.code}{e.employed ? '' : ` · ${t('staff.inactive')}`}</span></span>
        </button>
      </td>
      <td className="px-3 py-3"><span className="inline-flex items-center gap-1.5 text-slate-700 dark:text-slate-200"><JobIcon className="h-3.5 w-3.5 text-slate-400" />{t(`staff.jobs.${e.jobType}`)}</span><p className="text-xs text-slate-500 dark:text-slate-400">{dept}</p></td>
      <td className="px-3 py-3">{e.rolePending ? <Badge tone="violet" icon={Hourglass}>{t('staff.rolePending')}</Badge>
        : <><span className="font-medium text-slate-700 dark:text-slate-200">{role.name}</span><p className="text-xs text-slate-500 dark:text-slate-400">{role.sub}</p></>}</td>
      <td className="px-3 py-3">{e.loginRequested && e.login === 'none' ? <Badge tone="violet" icon={KeyRound}>{t('staff.login.requested')}</Badge> : <Badge tone={LOGIN[e.login]} icon={LOGIN_ICON[e.login]}>{t(`staff.login.${e.login}`)}</Badge>}{e.username && <p className="mt-1 font-mono text-[11px] text-slate-500">{e.username}</p>}</td>
      <td className="px-3 py-3 text-[13px] text-slate-500 dark:text-slate-400">{e.lastLogin ? fmtDate(e.lastLogin) : '—'}</td>
      <td className="px-5 py-3 text-right"><RowMenu e={e} me={me} onShow={onShow} /></td>
    </tr>
  )
}

/** demo loginActions */
function RowMenu({ e, me, onShow }: { e: Staff; me: Me; onShow: (s: Shown) => void }) {
  const { t } = useTranslation()
  const act = useAct()
  const acts = loginActions(e, me)
  return (
    <Menu label={t('staff.actionsFor', { name: e.name })} className="rounded-lg p-1.5 text-slate-400 hover:bg-slate-100 hover:text-slate-700 dark:hover:bg-slate-700 dark:hover:text-white" trigger={<EllipsisVertical className="h-4 w-4" />}>
      {(close) => (
        <>
          <MenuItem icon={UserRound} onClick={() => { close(); onShow({ kind: 'profile', id: e.id }) }}>{t('staff.do.profile')}</MenuItem>
          {e.employed && can(me, 'role:assign') && !e.self && <MenuItem icon={ShieldCheck} onClick={() => { close(); onShow({ kind: 'profile', id: e.id }) }}>{t(e.roles.length ? 'staff.do.changeRole' : 'staff.do.assignRole')}</MenuItem>}
          {acts.map(([a, icon, label]) => <MenuItem key={a} icon={icon} onClick={() => { close(); void act(a, e, onShow) }}>{t(`staff.do.${label}`)}</MenuItem>)}
          {can(me, 'staff:deactivate') && !e.self && (e.employed
            ? <MenuItem icon={UserX} danger onClick={() => { close(); onShow({ kind: 'confirm', person: e, act: 'deactivate' }) }}>{t('staff.do.deactivate')}</MenuItem>
            : <MenuItem icon={UserCheck} onClick={() => { close(); void act('reactivate', e, onShow) }}>{t('staff.do.reactivate')}</MenuItem>)}
        </>
      )}
    </Menu>
  )
}

function Shown({ shown, setShown, me, opts, staff }: { shown: Shown | null; setShown: (s: Shown | null) => void; me: Me; opts: Options; staff: Staff[] }) {
  if (!shown) return null
  const close = () => setShown(null)
  switch (shown.kind) {
    case 'profile': {
      const e = staff.find((x) => x.id === shown.id)
      return e ? <Profile e={e} me={me} opts={opts} onShow={setShown} onClose={close} /> : null
    }
    case 'issued':
      return <Credentials person={shown.person} issued={shown.issued} mode={shown.mode} onClose={close} />
    case 'login':
      return <LoginDialog person={shown.person} onIssued={(issued) => setShown({ kind: 'issued', person: shown.person, issued, mode: shown.person.login === 'none' ? 'create' : 'reset' })} onClose={close} />
    case 'confirm':
      return <Confirm person={shown.person} act={shown.act} onClose={close} />
  }
}

function Confirm({ person: e, act, onClose }: { person: Staff; act: 'disable' | 'deactivate'; onClose: () => void }) {
  const { t } = useTranslation()
  const queries = useQueryClient()
  const submit = useSubmit()
  return (
    <Modal title={t(`staff.confirm.${act}Title`, { name: e.name })} icon={act === 'disable' ? Lock : UserX} tone="rose" danger ok={t(`staff.confirm.${act}Ok`)} submit={submit} onClose={onClose}
      onSubmit={() => void submit.run(async () => {
        await hospital.post(`/staff/${e.id}/${act === 'disable' ? 'login/disable' : 'deactivate'}`)
        void queries.invalidateQueries({ queryKey: ['staff'] })
        toast(t(`staff.done.${act}`), e.name, 'rose', act === 'disable' ? Lock : UserX)
        onClose()
      })}>
      <p className="text-sm text-slate-600 dark:text-slate-300">{t(`staff.confirm.${act}Text`)}</p>
      {submit.error && <p className="mt-3 text-sm font-medium text-rose-600 dark:text-rose-400" role="alert">{submit.error}</p>}
    </Modal>
  )
}
