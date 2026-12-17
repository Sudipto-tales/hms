import { ArrowRight, Check, Eye, EyeOff, Info as InfoIcon, LaptopMinimalCheck, LockKeyhole, UserRound } from 'lucide-react'
import { Fragment, useEffect, useRef, useState } from 'react'
import { Trans, useTranslation } from 'react-i18next'
import { Link, Navigate, useLocation } from 'react-router'
import { fmtDate } from '../../../lib/date.ts'
import { Note } from '../../../ui/display.tsx'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { hospital } from '../api.ts'
import { useHospital, useSession, type Me } from '../session.ts'
import { AuthLayout } from './AuthLayout.tsx'
import { SecondCheck, type CheckInfo } from './SecondCheck.tsx'
import { ErrorBox, INPUT, LINK, Primary, Strong, Tick } from './parts.tsx'

type Step = { at: 'password'; problem?: string } | { at: 'check'; check: CheckInfo } | { at: 'done'; me: Me }

export function LoginPage() {
  const { t } = useTranslation()
  const { name } = useHospital()
  const { state } = useSession()
  const from = (useLocation().state as { from?: string } | null)?.from ?? '/'
  const [step, setStep] = useState<Step>({ at: 'password' })
  const [email, setEmail] = useState('')
  const [captcha, setCaptcha] = useState(false)

  useEffect(() => { document.title = `${t('hlogin.title')} · ${name}` }, [t, name])
  if (state.status === 'in') return <Navigate to={from} replace />

  const restart = (problem?: string) => {
    setCaptcha(false)
    setStep({ at: 'password', problem })
  }
  const stepper = step.at !== 'password' && (step.at === 'check' || step.me.user.admin) && <Stepper captcha={captcha} now={step.at === 'done' ? 'done' : captcha ? 'captcha' : 'verify'} />

  return (
    <AuthLayout stepper={stepper}>
      {step.at === 'password' && <Password email={email} setEmail={setEmail} problem={step.problem} notice={state.status === 'out' ? state.notice : undefined} onCheck={(check) => setStep({ at: 'check', check })} onDone={(me) => setStep({ at: 'done', me })} />}
      {step.at === 'check' && <SecondCheck check={step.check} onCaptcha={setCaptcha} onBack={restart} onDone={(me) => setStep({ at: 'done', me })} />}
      {step.at === 'done' && <Done me={step.me} onOther={() => restart()} />}
    </AuthLayout>
  )
}

const steps = ['password', 'verify', 'captcha', 'done'] as const

function Stepper({ captcha, now }: { captcha: boolean; now: (typeof steps)[number] }) {
  const { t } = useTranslation()
  const shown = steps.filter((s) => s !== 'captcha' || captcha)
  const active = shown.indexOf(now)
  return (
    <ol className="mb-5 flex items-center gap-2 text-xs font-medium" aria-label={t('hlogin.progress')}>
      {shown.map((s, i) => (
        <Fragment key={s}>
          <li className={`flex shrink-0 items-center gap-2 whitespace-nowrap ${i > active ? 'text-slate-400 dark:text-slate-500' : 'text-slate-700 dark:text-slate-200'}`} aria-current={i === active ? 'step' : undefined}>
            <span className={`grid h-5 w-5 shrink-0 place-items-center rounded-full text-[11px] font-semibold ${i > active ? 'bg-slate-200 text-slate-500 dark:bg-slate-800 dark:text-slate-400' : 'bg-teal-600 text-white'}`}>{i < active ? <Check className="h-3 w-3" /> : i + 1}</span>
            <span className={i === active ? '' : 'sr-only sm:not-sr-only'}>{t(`hlogin.steps.${s}`)}</span>
          </li>
          {i < shown.length - 1 && <li className={`h-px min-w-3 flex-1 ${i < active ? 'bg-teal-500' : 'bg-slate-200 dark:bg-slate-800'}`} aria-hidden />}
        </Fragment>
      ))}
    </ol>
  )
}

type PasswordProps = { email: string; setEmail: (v: string) => void; problem?: string; notice?: string; onCheck: (c: CheckInfo) => void; onDone: (me: Me) => void }

function Password({ email, setEmail, problem, notice, onCheck, onDone }: PasswordProps) {
  const { t } = useTranslation()
  const { name } = useHospital()
  const { form, busy, error, fields, run } = useSubmit()
  const [password, setPassword] = useState('')
  const [show, setShow] = useState(false)
  const [tried, setTried] = useState(false)
  const shown = error || (tried ? '' : problem)
  const EyeIcon = show ? EyeOff : Eye
  const described = (field: string) => ({ 'aria-invalid': !!fields[field], 'aria-describedby': fields[field] ? `${field}-err` : undefined })
  const below = (field: string) => fields[field] && <span id={`${field}-err`} className="mt-1 block text-xs font-medium text-rose-600 dark:text-rose-400">{fields[field]}</span>

  return (
    <div className={error ? 'shake' : 'step-in'}>
      <h1 className="text-2xl font-bold tracking-tight text-slate-900 dark:text-white">{t('hlogin.title')}</h1>
      <p className="mt-1.5 text-sm text-slate-500 dark:text-slate-400"><Trans i18nKey="hlogin.welcome" values={{ hospital: name }} components={{ b: <Strong /> }} shouldUnescape /></p>
      <form ref={form} className="mt-7 space-y-4" noValidate onSubmit={(e) => {
        e.preventDefault()
        setTried(true)
        void run(async () => {
          const r = await hospital.post<{ me?: Me; check?: CheckInfo }>('/auth/login', { login: email, password })
          if (r.me) onDone(r.me)
          else onCheck(r.check!)
        })
      }}>
        {notice && !tried && !problem && <Note tone="amber" icon={InfoIcon}>{notice}</Note>}
        <div>
          <label htmlFor="login" className="mb-1.5 block text-sm font-medium text-slate-700 dark:text-slate-300">{t('hlogin.email')}</label>
          <div className="relative">
            <UserRound className="pointer-events-none absolute left-3.5 top-1/2 h-4 w-4 -translate-y-1/2 text-slate-400" />
            <input id="login" type="text" autoCapitalize="none" spellCheck={false} autoComplete="username" autoFocus maxLength={254} value={email} onChange={(e) => setEmail(e.target.value)} {...described('login')} className={`${INPUT} pl-10 ${fields.login ? 'invalid' : ''}`} />
          </div>
          {below('login')}
        </div>
        <div>
          <div className="mb-1.5 flex items-center justify-between">
            <label htmlFor="password" className="block text-sm font-medium text-slate-700 dark:text-slate-300">{t('hlogin.password')}</label>
            <Link to="/forgot" className={`text-sm ${LINK}`}>{t('hlogin.forgot')}</Link>
          </div>
          <div className="relative">
            <LockKeyhole className="pointer-events-none absolute left-3.5 top-1/2 h-4 w-4 -translate-y-1/2 text-slate-400" />
            <input id="password" type={show ? 'text' : 'password'} autoComplete="current-password" placeholder="••••••••" maxLength={128} value={password} onChange={(e) => setPassword(e.target.value)} {...described('password')} className={`${INPUT} pl-10 pr-11 ${fields.password ? 'invalid' : ''}`} />
            <button type="button" onClick={() => setShow(!show)} aria-label={t(show ? 'hlogin.hide' : 'hlogin.show')} className="absolute right-2 top-1/2 grid h-8 w-8 -translate-y-1/2 place-items-center rounded-lg text-slate-400 hover:bg-slate-100 hover:text-slate-600 dark:hover:bg-slate-800"><EyeIcon className="h-4 w-4" /></button>
          </div>
          {below('password')}
        </div>
        <ErrorBox>{shown}</ErrorBox>
        <Primary busy={busy}>{t('hlogin.submit')}{!busy && <ArrowRight className="h-4 w-4" />}</Primary>
      </form>
      <p className="mt-5 text-center text-sm text-slate-500">{t('portal.door.patient')} <a href="/portal" className={LINK}>{t('portal.door.toPortal')}</a></p>
    </div>
  )
}

/** Signed in already; goes on to the dashboard by itself after 5 seconds. */
function Done({ me, onOther }: { me: Me; onOther: () => void }) {
  const { t } = useTranslation()
  const { name } = useHospital()
  const { signIn } = useSession()
  const { busy, run } = useSubmit()
  const [left, setLeft] = useState(5)
  const enter = useRef(() => signIn(me))

  useEffect(() => {
    const timer = setTimeout(() => (left > 0 ? setLeft(left - 1) : enter.current()), 1000)
    return () => clearTimeout(timer)
  }, [left])

  return (
    <div className="step-in text-center">
      <span className="mx-auto grid h-16 w-16 place-items-center rounded-full bg-teal-50 text-teal-600 ring-8 ring-teal-50/50 dark:bg-teal-500/15 dark:text-teal-400 dark:ring-teal-500/5"><Tick /></span>
      <h1 className="mt-5 text-xl font-bold tracking-tight text-slate-900 dark:text-white">{t('hlogin.hello', { name: me.user.name })}</h1>
      <p className="mt-1 text-sm text-slate-500 dark:text-slate-400">{me.user.admin ? t('hlogin.who', { hospital: name }) : name}</p>
      {me.trustedUntil && (
        <div className="mt-5 flex items-start gap-2.5 rounded-xl bg-slate-50 p-3 text-left text-sm text-slate-600 dark:bg-slate-950/60 dark:text-slate-400">
          <LaptopMinimalCheck className="mt-0.5 h-4 w-4 shrink-0 text-teal-600" />
          <span><Trans i18nKey="hlogin.trusted" values={{ date: fmtDate(me.trustedUntil) }} components={{ b: <Strong /> }} /></span>
        </div>
      )}
      <Primary type="button" className="mt-6" onClick={() => signIn(me)}>{t('hlogin.toDashboard')} <span className="font-normal opacity-80">({left})</span></Primary>
      <button type="button" disabled={busy} className={`mt-3 text-sm ${LINK}`} onClick={() => void run(async () => { await hospital.post('/auth/logout'); onOther() })}>{t('hlogin.someoneElse')}</button>
    </div>
  )
}
