import { useQueryClient } from '@tanstack/react-query'
import { ArrowRight, Check, CircleCheck, CircleX, Info, KeyRound, Minus, Printer, ShieldCheck, UserPlus, X } from 'lucide-react'
import { useState } from 'react'
import { createPortal } from 'react-dom'
import { useTranslation } from 'react-i18next'
import { Note } from '../../../ui/display.tsx'
import { Field, Select, Switch } from '../../../ui/form.tsx'
import { IconButton } from '../../../ui/Button.tsx'
import { TONES } from '../../../ui/styles.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { hospital } from '../api.ts'
import { can, useHospital, useMe } from '../session.ts'
import { signInPage, useSlip } from './actions.ts'
import { CredCard, HowToSend, OnceNote } from './Credentials.tsx'
import { JOBS, jobOf, makeUsername, type Issued, type JobType, type Options } from './staff.ts'

const STEPS = ['job', 'details', 'role', 'login', 'review'] as const
// Which step shows a field, so a refusal from the server opens the right one.
const STEP_OF: Record<string, number> = { jobType: 0, name: 1, phone: 1, email: 1, gender: 1, joinedOn: 1, departmentId: 1, branchId: 1, roleId: 2, 'login.mode': 3, 'login.username': 3 }

type Data = { name: string; phone: string; email: string; gender: string; joinedOn: string; departmentId: string; branchId: string }

/** demo admin renderWizard, wizBody, renderWizardDone. */
export function AddEmployee({ opts, onClose, onView }: { opts: Options; onClose: () => void; onView: (id: string) => void }) {
  const { t } = useTranslation()
  const me = useMe()
  const { name: hospitalName } = useHospital()
  const queries = useQueryClient()
  const submit = useSubmit()
  const slip = useSlip()
  const mayAssign = can(me, 'role:assign'), mayIssue = can(me, 'credential:issue')
  const firstBranch = opts.branches.find((b) => b.id === me.branch)?.id ?? opts.branches[0]?.id ?? ''
  const blank: Data = { name: '', phone: '', email: '', gender: '', joinedOn: '', departmentId: '', branchId: firstBranch }
  const [step, setStep] = useState(0)
  const [job, setJob] = useState<JobType | ''>('')
  const [d, setD] = useState<Data>(blank)
  const [role, setRole] = useState('')
  const [login, setLogin] = useState(true)
  const [mode, setMode] = useState<'link' | 'slip'>('slip')
  const [username, setUsername] = useState('')
  const [edited, setEdited] = useState(false)
  const [ask, setAsk] = useState(false)
  const [created, setCreated] = useState<{ id: string; code: string; issued: Issued } | null>(null)

  const set = (k: keyof Data) => (e: { target: { value: string } }) => setD({ ...d, [k]: e.target.value })
  const suggested = (j: JobType) => opts.roles.find((r) => r.systemKey === opts.jobTypes[j])?.id ?? ''
  const pickJob = (j: JobType) => { setJob(j); setRole(suggested(j)) }
  const chosen = opts.roles.find((r) => r.id === role)
  const branchName = opts.branches.find((b) => b.id === d.branchId)?.name ?? ''
  const departments = opts.departments.filter((x) => x.branchId === d.branchId)
  const user = edited ? username : makeUsername(d.name)

  function check(at: number) {
    const bad: Record<string, string> = {}
    if (at === 1) {
      if (!d.name.trim()) bad.name = t('common.required')
      if (!d.phone.trim()) bad.phone = t('common.required')
      if (d.email && !/^\S+@\S+\.\S+$/.test(d.email)) bad.email = t('staff.form.badEmail')
      if (!d.branchId) bad.branchId = t('common.required')
    }
    if (at === 3 && login && mayIssue && mode === 'slip' && user.length < 3) bad['login.username'] = t('staff.form.username')
    submit.fail(bad)
    return Object.keys(bad).length === 0
  }

  function create() {
    void submit.run(async () => {
      const r = await hospital.post<{ id: string; code: string; login: Issued }>('/staff', {
        jobType: job, ...d, roleId: mayAssign ? role : '',
        login: login && mayIssue ? { mode: mode === 'link' && !d.email ? 'slip' : mode, username: mode === 'slip' || edited ? user : '' } : { mode: 'none', username: '' },
        ...(!mayIssue && ask ? { requestLogin: true } : {}),
      })
      void queries.invalidateQueries({ queryKey: ['staff'] })
      setCreated({ id: r.id, code: r.code, issued: r.login })
    }, (e) => {
      const at = Object.keys(e.fields).map((f) => STEP_OF[f] ?? 4).sort()[0]
      if (at !== undefined) setStep(at)
    })
  }

  const next = () => { if (check(step)) setStep(step + 1) }
  const last = step === STEPS.length - 1
  const ty = job ? jobOf(job) : null
  const jobLabel = job ? t(`staff.jobs.${job}`) : ''

  const panel = created ? (
    <div className="relative w-full p-6 text-center sm:p-10 fade-in">
      <div className="absolute right-4 top-4"><IconButton icon={X} label={t('common.close')} onClick={onClose} /></div>
      <span className="mx-auto grid h-14 w-14 place-items-center rounded-2xl bg-emerald-50 text-emerald-600 dark:bg-emerald-500/10"><CircleCheck className="h-7 w-7" /></span>
      <h3 className="mt-4 text-xl font-semibold text-slate-900 dark:text-white">{t('staff.wiz.added', { name: d.name })}</h3>
      <p className="mt-1 text-sm text-slate-500 dark:text-slate-400">{jobLabel} · {chosen && mayAssign ? t('staff.wiz.roleOf', { role: chosen.name }) : t('staff.noRole')} · {created.code}</p>
      {created.issued.password ? (
        <div className="mx-auto mt-6 max-w-md space-y-4 text-left"><CredCard username={created.issued.username ?? ''} password={created.issued.password} /><OnceNote /></div>
      ) : created.issued.emailed ? (
        <p className="mx-auto mt-5 max-w-md rounded-xl bg-slate-50 p-3 text-sm text-slate-600 dark:bg-slate-800/60 dark:text-slate-300">{t('staff.cred.emailed', { email: created.issued.emailed })}</p>
      ) : login && mayIssue ? (
        <div className="mx-auto mt-5 max-w-md"><Note tone="rose" icon={CircleX}>{t('staff.cred.notEmailed')}</Note></div>
      ) : (
        <p className="mx-auto mt-5 max-w-md rounded-xl bg-slate-50 p-3 text-sm text-slate-600 dark:bg-slate-800/60 dark:text-slate-300">{t(!mayIssue && ask ? 'staff.wiz.askedDone' : 'staff.wiz.noLoginDone')}</p>
      )}
      <div className="mt-7 flex flex-wrap justify-center gap-2">
        <button type="button" className="inline-flex h-10 items-center gap-2 rounded-xl border border-slate-200 px-4 text-sm font-semibold hover:bg-slate-50 dark:border-slate-700 dark:hover:bg-slate-800" onClick={() => { setCreated(null); setStep(0); setJob(''); setD(blank); setEdited(false); setUsername('') }}><UserPlus className="h-4 w-4" />{t('staff.wiz.another')}</button>
        {created.issued.password && <button type="button" className="inline-flex h-10 items-center gap-2 rounded-xl border border-slate-200 px-4 text-sm font-semibold hover:bg-slate-50 dark:border-slate-700 dark:hover:bg-slate-800" onClick={() => slip({ name: d.name, code: created.code, job: jobLabel }, created.issued.username ?? '', created.issued.password ?? '')}><Printer className="h-4 w-4" />{t('staff.slip.print')}</button>}
        <button type="button" className="h-10 rounded-xl bg-teal-600 px-5 text-sm font-semibold text-white hover:bg-teal-700" onClick={() => onView(created.id)}>{t('staff.wiz.view')}</button>
      </div>
    </div>
  ) : (
    <>
      <aside className="hidden w-56 shrink-0 border-r border-slate-100 bg-slate-50/70 p-5 md:block dark:border-slate-800 dark:bg-slate-800/30">
        <p className="text-sm font-semibold text-slate-900 dark:text-white">{t('staff.add')}</p><p className="mt-0.5 text-xs text-slate-500">{hospitalName}</p>
        <ol className="mt-6 space-y-1">
          {STEPS.map((s, i) => (
            <li key={s}>
              <button type="button" disabled={i >= step} onClick={() => setStep(i)} className={`flex w-full items-center gap-3 rounded-xl px-2.5 py-2 text-left text-sm transition ${i === step ? 'bg-white font-semibold text-teal-700 shadow-sm dark:bg-slate-800 dark:text-teal-300' : i < step ? 'text-slate-700 hover:bg-white/70 dark:text-slate-200 dark:hover:bg-slate-800/60' : 'cursor-default text-slate-400'}`}>
                <span className={`grid h-7 w-7 shrink-0 place-items-center rounded-full text-xs font-bold ${i < step ? 'bg-emerald-500 text-white' : i === step ? 'bg-teal-600 text-white' : 'bg-slate-200 text-slate-500 dark:bg-slate-700'}`}>{i < step ? <Check className="h-3.5 w-3.5" /> : i + 1}</span>{t(`staff.wiz.steps.${s}`)}
              </button>
            </li>
          ))}
        </ol>
        <p className="mt-8 rounded-xl border border-dashed border-slate-300 p-3 text-[11px] leading-relaxed text-slate-500 dark:border-slate-700">{t('staff.wiz.aside')}</p>
      </aside>
      <form ref={submit.form} noValidate className="flex min-w-0 flex-1 flex-col" onSubmit={(e) => { e.preventDefault(); if (last) create(); else next() }}>
        <div className="flex items-start justify-between gap-3 border-b border-slate-100 px-6 py-4 dark:border-slate-800">
          <div><p className="text-[11px] font-semibold uppercase tracking-wider text-teal-600">{t('staff.wiz.stepOf', { n: step + 1, total: STEPS.length })}</p>
            <h3 id="wiz-title" className="text-lg font-semibold text-slate-900 dark:text-white">{t(`staff.wiz.titles.${STEPS[step]}`)}</h3></div>
          <IconButton icon={X} label={t('common.close')} onClick={onClose} disabled={submit.busy} />
        </div>
        <div className="h-1 bg-slate-100 dark:bg-slate-800"><div className="h-full bg-teal-600 transition-all duration-500" style={{ width: `${((step + 1) / STEPS.length) * 100}%` }} /></div>
        <div className="thin-scroll max-h-[60vh] flex-1 overflow-y-auto px-6 py-5 fade-in">
          {step === 0 && (
            <>
              <p className="mb-4 text-sm text-slate-500 dark:text-slate-400">{t('staff.wiz.pickJob')}</p>
              <div className="grid gap-3 sm:grid-cols-3">
                {JOBS.map((j) => {
                  const Icon = j.icon
                  const r = opts.roles.find((x) => x.id === suggested(j.key))
                  return (
                    <button key={j.key} type="button" aria-pressed={job === j.key} onClick={() => pickJob(j.key)} className={`rounded-2xl border p-4 text-left transition hover:-translate-y-0.5 hover:border-teal-300 ${job === j.key ? 'border-teal-500 bg-teal-50/60 ring-4 ring-teal-500/10 dark:bg-teal-500/10' : 'border-slate-200 dark:border-slate-700'}`}>
                      <span className={`grid h-10 w-10 place-items-center rounded-xl ${TONES[j.tone]}`}><Icon className="h-5 w-5" /></span>
                      <span className="mt-3 block text-sm font-semibold text-slate-900 dark:text-white">{t(`staff.jobs.${j.key}`)}</span>
                      <span className="block text-xs text-slate-500 dark:text-slate-400">{t(`staff.jobDesc.${j.key}`)}</span>
                      {r && <span className="mt-2 block text-[11px] text-slate-400">{t('staff.wiz.suggested', { role: r.name })}</span>}
                    </button>
                  )
                })}
              </div>
            </>
          )}
          {step === 1 && ty && (
            <>
              <div className="mb-5 flex items-center gap-2 rounded-xl bg-slate-50 px-3 py-2 text-sm dark:bg-slate-800/60">
                <ty.icon className="h-4 w-4 text-slate-500" /><span className="font-medium">{jobLabel}</span>
                <button type="button" className="ml-auto text-xs font-semibold text-teal-700 hover:underline dark:text-teal-400" onClick={() => setStep(0)}>{t('staff.wiz.changeType')}</button>
              </div>
              <div className="grid gap-4 sm:grid-cols-2">
                <Field label={t('staff.form.name')} full required maxLength={100} placeholder={job === 'doctor' ? 'Dr. Riya Kapoor' : 'Riya Kapoor'} value={d.name} onChange={set('name')} error={submit.fields.name} />
                <Field label={t('staff.form.phone')} type="tel" required maxLength={16} placeholder="98300 12345" hint={t('staff.form.phoneHint')} value={d.phone} onChange={set('phone')} error={submit.fields.phone} />
                <Field label={t('staff.form.email')} type="email" maxLength={254} placeholder="name@example.com" value={d.email} onChange={set('email')} error={submit.fields.email} />
                <Select label={t('staff.form.gender')} value={d.gender} onChange={set('gender')} error={submit.fields.gender} options={[['', t('staff.form.select')], ['female', t('staff.gender.female')], ['male', t('staff.gender.male')], ['other', t('staff.gender.other')]]} />
                <Field label={t('staff.form.joined')} type="date" value={d.joinedOn} onChange={set('joinedOn')} error={submit.fields.joinedOn} />
                <Select label={t('staff.form.branch')} value={d.branchId} onChange={(e) => setD({ ...d, branchId: e.target.value, departmentId: '' })} error={submit.fields.branchId} options={opts.branches.map((b): [string, string] => [b.id, b.name])} />
                <Select label={t('staff.form.department')} value={d.departmentId} onChange={set('departmentId')} error={submit.fields.departmentId} options={[['', t('staff.form.noDept')], ...departments.map((x): [string, string] => [x.id, x.name])]} />
              </div>
            </>
          )}
          {step === 2 && (
            <>
              {mayAssign ? (
                <div className="grid gap-4 sm:grid-cols-2">
                  <Select label={t('staff.form.role')} value={role} onChange={(e) => setRole(e.target.value)} error={submit.fields.roleId} hint={t('staff.wiz.roleHint', { job: jobLabel })} options={[['', t('staff.wiz.noRoleYet')], ...opts.roles.map((r): [string, string] => [r.id, r.name])]} />
                  <div className="rounded-xl bg-slate-50 p-3 text-xs leading-relaxed text-slate-500 dark:bg-slate-800/60 dark:text-slate-400"><b className="text-slate-700 dark:text-slate-200">{chosen?.systemKey === 'admin' ? t('staff.wiz.everywhere') : t('staff.wiz.appliesAt', { branch: branchName })}</b> {t('staff.wiz.myWork')}</div>
                </div>
              ) : (
                <p className="flex gap-2 rounded-xl bg-violet-50 p-3 text-sm text-violet-800 dark:bg-violet-500/10 dark:text-violet-200"><Info className="mt-0.5 h-4 w-4 shrink-0" />{t('staff.wiz.cantAssign', { name: d.name || t('staff.wiz.thisPerson') })}</p>
              )}
              <PermPreview opts={opts} perms={mayAssign ? chosen?.perms ?? [] : []} title={mayAssign && chosen ? t('staff.wiz.whatCan', { role: chosen.name }) : t('staff.wiz.untilThen')} />
            </>
          )}
          {step === 3 && (mayIssue ? (
            <>
              <div className="flex items-center gap-3 rounded-2xl border border-slate-200 p-4 dark:border-slate-700">
                <span className="grid h-10 w-10 shrink-0 place-items-center rounded-xl bg-amber-50 text-amber-600 dark:bg-amber-500/10"><KeyRound className="h-5 w-5" /></span>
                <div className="min-w-0 flex-1"><p className="text-sm font-semibold">{t('staff.wiz.allow')}</p><p className="text-xs text-slate-500 dark:text-slate-400">{t('staff.wiz.allowText')}</p></div>
                <Switch on={login} onChange={setLogin} label={t('staff.wiz.allow')} />
              </div>
              {login && (
                <div className="mt-5 space-y-5">
                  <HowToSend mode={d.email ? mode : 'slip'} setMode={setMode} email={d.email} error={submit.fields['login.mode']} />
                  <div className="grid gap-4 sm:grid-cols-2">
                    <Field label={t('staff.cred.username')} mono required={mode === 'slip' || !d.email} maxLength={40} value={user} onChange={(e) => { setEdited(true); setUsername(e.target.value.toLowerCase()) }} error={submit.fields['login.username']} hint={t('staff.login.usernameHint', { page: signInPage() })} />
                  </div>
                  <ul className="grid gap-2 text-[13px] text-slate-600 sm:grid-cols-3 dark:text-slate-300">
                    {(['rule1', 'rule2', 'rule3'] as const).map((k) => <li key={k} className="flex items-start gap-2"><ShieldCheck className="mt-0.5 h-4 w-4 shrink-0 text-emerald-600" />{t(`staff.wiz.${k}`)}</li>)}
                  </ul>
                </div>
              )}
            </>
          ) : (
            <>
              <p className="flex gap-2 rounded-xl bg-violet-50 p-3 text-sm text-violet-800 dark:bg-violet-500/10 dark:text-violet-200"><Info className="mt-0.5 h-4 w-4 shrink-0" />{t('staff.wiz.cantIssue')}</p>
              <label className="mt-4 flex items-center gap-3 rounded-2xl border border-slate-200 p-4 dark:border-slate-700"><input type="checkbox" className="h-4 w-4 accent-teal-600" checked={ask} onChange={(e) => setAsk(e.target.checked)} />
                <span><span className="block text-sm font-semibold">{t('staff.wiz.askLogin')}</span><span className="block text-xs text-slate-500">{t('staff.wiz.askLoginSub')}</span></span></label>
            </>
          ))}
          {step === 4 && (
            <div className="grid gap-3 sm:grid-cols-2">
              <Section title={t('staff.wiz.steps.job')} onEdit={() => setStep(0)} rows={[[t('staff.form.type'), jobLabel]]} />
              <Section title={t('staff.wiz.steps.role')} onEdit={() => setStep(2)} rows={[[t('staff.form.role'), mayAssign && chosen ? chosen.name : t('staff.noRole')], [t('staff.wiz.permissions'), String(mayAssign && chosen ? chosen.perms.length : 0)]]} />
              <Section title={t('staff.wiz.steps.details')} onEdit={() => setStep(1)} rows={[[t('staff.form.name'), d.name], [t('staff.form.phone'), d.phone], [t('staff.form.email'), d.email || '—'],
                [t('staff.form.department'), departments.find((x) => x.id === d.departmentId)?.name ?? '—'], [t('staff.form.branch'), branchName], [t('staff.form.joined'), d.joinedOn || '—']]} />
              <Section title={t('staff.wiz.steps.login')} onEdit={() => setStep(3)} rows={!mayIssue ? [[t('staff.wiz.access'), t(ask ? 'staff.wiz.asked' : 'staff.wiz.noLogin')]] : !login ? [[t('staff.wiz.access'), t('staff.wiz.noLogin')]]
                : [[t('staff.cred.username'), user || '—'], [t('staff.wiz.sendBy'), t(mode === 'link' && d.email ? 'staff.wiz.byLink' : 'staff.wiz.bySlip')]]} />
            </div>
          )}
          {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
        </div>
        <div className="flex items-center justify-between gap-2 border-t border-slate-100 bg-slate-50/60 px-6 py-4 dark:border-slate-800 dark:bg-slate-800/30">
          <button type="button" className={`h-10 rounded-xl px-4 text-sm font-semibold text-slate-600 hover:bg-slate-100 dark:text-slate-300 dark:hover:bg-slate-800 ${step === 0 ? 'invisible' : ''}`} onClick={() => setStep(step - 1)}>{t('staff.wiz.back')}</button>
          <button type="submit" disabled={(step === 0 && !job) || submit.busy} className="inline-flex h-10 items-center gap-2 rounded-xl bg-teal-600 px-5 text-sm font-semibold text-white shadow-sm hover:bg-teal-700 disabled:cursor-not-allowed disabled:opacity-50">
            {last ? <><UserPlus className="h-4 w-4" />{t('staff.wiz.create')}</> : <>{t('staff.wiz.continue')}<ArrowRight className="h-4 w-4" /></>}
          </button>
        </div>
      </form>
    </>
  )

  return createPortal(
    <div className="modal overlay-blur fixed inset-0 z-[70] grid place-items-center bg-slate-900/50 p-4" onKeyDown={(e) => { if (e.key === 'Escape' && !submit.busy) onClose() }}>
      <div role="dialog" aria-modal="true" aria-labelledby="wiz-title" aria-label={t('staff.add')} className="modal-panel flex w-full max-w-4xl overflow-hidden rounded-2xl bg-white shadow-2xl dark:bg-slate-900">{panel}</div>
    </div>,
    document.body,
  )
}

function Section({ title, onEdit, rows }: { title: string; onEdit: () => void; rows: [string, string][] }) {
  const { t } = useTranslation()
  return (
    <div className="rounded-2xl border border-slate-200 p-4 dark:border-slate-700">
      <div className="mb-2 flex items-center gap-2"><p className="text-sm font-semibold">{title}</p>
        <button type="button" className="ml-auto text-xs font-semibold text-teal-700 hover:underline dark:text-teal-400" onClick={onEdit}>{t('hset.edit')}</button></div>
      {rows.map(([k, v]) => <div key={k} className="flex justify-between gap-4 py-1.5 text-sm"><span className="text-slate-500 dark:text-slate-400">{k}</span><span className="text-right font-medium text-slate-900 dark:text-white">{v}</span></div>)}
    </div>
  )
}

/** The permission groups, ticked where the role allows. */
export function PermPreview({ opts, perms, title }: { opts: Pick<Options, 'catalogue'>; perms: string[]; title: string }) {
  return (
    <>
      <p className="mb-3 mt-6 text-xs font-semibold uppercase tracking-wider text-slate-400">{title} · {perms.length}</p>
      <div className="grid gap-3 sm:grid-cols-2">
        {opts.catalogue.map((g) => {
          const on = g.perms.filter((p) => perms.includes(p.key)).length
          return (
            <div key={g.name} className={`rounded-xl border border-slate-200 p-3 dark:border-slate-700 ${on ? '' : 'opacity-60'}`}>
              <p className="flex items-center gap-2 text-[13px] font-semibold">{g.name}<span className="ml-auto text-xs font-normal text-slate-400">{on}/{g.perms.length}</span></p>
              <ul className="mt-2 space-y-1">
                {g.perms.map((p) => {
                  const has = perms.includes(p.key)
                  const Icon = has ? Check : Minus
                  return <li key={p.key} className={`flex items-center gap-2 text-xs ${has ? 'text-slate-700 dark:text-slate-200' : 'text-slate-400 dark:text-slate-600'}`}><Icon className={`h-3 w-3 ${has ? 'text-emerald-600' : ''}`} />{p.label}</li>
                })}
              </ul>
            </div>
          )
        })}
      </div>
    </>
  )
}
