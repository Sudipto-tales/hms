import { ArrowLeft, CircleX, Info, KeyRound, ShieldCheck, Smartphone, TriangleAlert } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Navigate, useLocation } from 'react-router'
import { Note } from '../../../ui/display.tsx'
import { Field } from '../../../ui/form.tsx'
import { emptyCode } from '../../../ui/otp.ts'
import { OtpInput } from '../../../ui/OtpInput.tsx'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { platform } from '../api.ts'
import { useSession, type Me } from '../session.ts'
import { AuthLayout } from './AuthLayout.tsx'
import { BigButton, Heading } from './parts.tsx'

export function LoginPage() {
  const { t } = useTranslation()
  const { state } = useSession()
  const from = (useLocation().state as { from?: string } | null)?.from ?? '/'
  const [email, setEmail] = useState('')
  const [ticket, setTicket] = useState('')
  const [problem, setProblem] = useState('')

  useEffect(() => { document.title = `${t('login.title')} · HMS` }, [t])
  if (state.status === 'in') return <Navigate to={from} replace />

  return (
    <AuthLayout>
      {ticket
        ? <CodeStep ticket={ticket} onBack={(why) => { setTicket(''); setProblem(why) }} />
        : <PasswordStep email={email} setEmail={setEmail} problem={problem} notice={state.status === 'out' ? state.notice : undefined} onTicket={setTicket} />}
    </AuthLayout>
  )
}

type PasswordProps = { email: string; setEmail: (v: string) => void; problem: string; notice?: string; onTicket: (ticket: string) => void }

function PasswordStep({ email, setEmail, problem, notice, onTicket }: PasswordProps) {
  const { t } = useTranslation()
  const { form, busy, error, fields, run } = useSubmit()
  const [password, setPassword] = useState('')
  const [tried, setTried] = useState(false)
  const shown = error || (tried ? '' : problem)

  return (
    <div className={error ? 'shake' : ''}>
      <Heading title={t('login.title')} sub={t('login.sub')} />
      <form ref={form} className="mt-6 space-y-4" noValidate onSubmit={(e) => {
        e.preventDefault()
        setTried(true)
        void run(async () => onTicket((await platform.post<{ ticket: string }>('/auth/login', { email, password })).ticket))
      }}>
        {notice && !tried && !problem && <Note tone="amber" icon={Info}>{notice}</Note>}
        <Field label={t('login.email')} type="email" autoComplete="username" autoFocus maxLength={254} value={email} onChange={(e) => setEmail(e.target.value)} error={fields.email} />
        <Field label={t('login.password')} type="password" placeholder="••••••••" autoComplete="current-password" maxLength={128} value={password} onChange={(e) => setPassword(e.target.value)} error={fields.password} />
        {shown && <Note tone="rose" icon={CircleX}>{shown}</Note>}
        <BigButton disabled={busy}>{t('login.continue')}</BigButton>
      </form>
    </div>
  )
}

function CodeStep({ ticket, onBack }: { ticket: string; onBack: (why: string) => void }) {
  const { t } = useTranslation()
  const { signIn } = useSession()
  const { form, busy, error, fields, run, fail } = useSubmit()
  const [digits, setDigits] = useState(emptyCode)
  const [recovery, setRecovery] = useState('')
  const [lostPhone, setLostPhone] = useState(false)

  const send = (code: string) => {
    if (!lostPhone && !/^\d{6}$/.test(code)) return fail({}, t('login.sixDigits'))
    return run(async () => {
      const { recoveryCodesLeft: left, ...me } = await platform.post<Me & { recoveryCodesLeft?: number }>('/auth/mfa', { ticket, code })
      toast(t('login.signedIn'), `${me.user.name} · ${t(`roles.${me.user.role}`)}`, 'teal', ShieldCheck)
      if (left !== undefined) toast(t('login.codesLeft'), t('login.codesLeftText', { count: left }), 'amber', TriangleAlert)
      signIn(me)
    }, (e) => {
      setDigits(emptyCode)
      if (e.code !== 'ticket_expired') return false
      onBack(e.message)
      return true
    })
  }
  const problem = fields.code || error

  return (
    <>
      <button type="button" className="mb-4 inline-flex items-center gap-1 text-sm text-slate-500 hover:text-slate-800 dark:hover:text-slate-200" onClick={() => onBack('')}><ArrowLeft className="h-4 w-4" />{t('common.back')}</button>
      <Heading icon={lostPhone ? KeyRound : Smartphone} title={t(lostPhone ? 'login.recoveryTitle' : 'login.codeTitle')} sub={t(lostPhone ? 'login.recoverySub' : 'login.codeSub')} />
      <form ref={form} className="mt-6" noValidate onSubmit={(e) => {
        e.preventDefault()
        void send(lostPhone ? recovery : digits.join(''))
      }}>
        {lostPhone
          ? <Field label={t('login.recoveryCode')} mono autoFocus autoComplete="off" maxLength={40} value={recovery} onChange={(e) => setRecovery(e.target.value)} error={fields.code} />
          : <OtpInput digits={digits} onChange={setDigits} onComplete={send} disabled={busy} invalid={!!problem} />}
        {(lostPhone ? error : problem) && <div className="mt-3"><Note tone="rose" icon={CircleX}>{lostPhone ? error : problem}</Note></div>}
        <BigButton className="mt-5" disabled={busy}>{t('login.verify')}</BigButton>
        <button type="button" disabled={busy} className="mt-4 w-full text-center text-sm font-semibold text-teal-700 hover:underline dark:text-teal-400" onClick={() => { fail({}); setDigits(emptyCode); setLostPhone(!lostPhone) }}>{t(lostPhone ? 'login.useApp' : 'login.useRecovery')}</button>
      </form>
    </>
  )
}
