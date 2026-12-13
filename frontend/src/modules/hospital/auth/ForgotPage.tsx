import { CircleX, Clock, KeyRound, LoaderCircle, LockKeyhole, Mail, ShieldX, TimerOff, UserRound } from 'lucide-react'
import { useCallback, useEffect, useRef, useState } from 'react'
import { Trans, useTranslation } from 'react-i18next'
import { Link, useNavigate } from 'react-router'
import { ApiError } from '../../../lib/api.ts'
import { Note } from '../../../ui/display.tsx'
import { Field, Segmented } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { OtpInput } from '../../../ui/OtpInput.tsx'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { doorApi } from '../api.ts'
import { useHospital } from '../session.ts'
import { AuthLayout } from './AuthLayout.tsx'
import { ErrorBox, INPUT, LINK, Primary, Resend, Strong, Tick, Title } from './parts.tsx'
import { Puzzle } from './SecondCheck.tsx'

/** What the server says about this browser's request. The window works only in the browser that asked. */
export type ResetState = {
  state: 'none' | 'pending' | 'approved' | 'otp_sent' | 'otp_ok' | 'done' | 'rejected' | 'expired' | 'replaced' | 'failed'
  seconds?: number
  sentTo?: string
  reason?: string
  wait?: number
}
type View = ResetState & { ends: number }

/** The step's answer means the request moved on: ask the server where it stands. */
const moved = (e: ApiError) => ['reset_expired', 'reset_gone', 'reset_failed', 'reset_wrong_step'].includes(e.code)
const emptyCode = () => Array<string>(6).fill('')

export function ForgotPage() {
  const { t } = useTranslation()
  const { name } = useHospital()
  // Not react-query: the session provider empties that cache when it finds nobody signed in.
  const [data, setData] = useState<View | null>(null)
  const [failed, setFailed] = useState(false)
  const [asked, setAsked] = useState(0)
  // Asking again, or finished: shown here until the server is asked again.
  const [local, setLocal] = useState<'none' | 'done' | null>(null)
  useEffect(() => {
    let live = true
    doorApi.post<ResetState>('/auth/reset/status', {}).then((r) => {
      if (!live) return
      setData({ ...r, ends: Date.now() + (r.seconds ?? 0) * 1000 })
      setLocal(null)
      setFailed(false)
    }, () => { if (live) setFailed(true) })
    return () => { live = false }
  }, [asked])
  const load = useCallback(() => setAsked((n) => n + 1), [])
  // Waiting for the HMS team: look again every few seconds.
  useEffect(() => {
    if (data?.state !== 'pending' || local) return
    const timer = setInterval(load, 3000)
    return () => clearInterval(timer)
  }, [data?.state, local, load])
  useEffect(() => { document.title = `${t('reset.title')} · ${name}` }, [t, name])

  const view: View | null = local ? { state: local, ends: 0 } : data
  const again = () => setLocal('none')
  const setView = (v: View) => setLocal(v.state === 'done' ? 'done' : 'none')
  let body
  if (!view) body = failed ? <ErrorBox>{t('common.offline')}</ErrorBox> : <LoaderCircle className="mx-auto h-6 w-6 animate-spin text-slate-400" aria-label={t('common.loading')} />
  else if (view.state === 'none') body = <Ask onSent={load} />
  else if (view.state === 'pending') body = <Waiting />
  else if (view.state === 'approved') body = <SendCode view={view} onMoved={load} />
  else if (view.state === 'otp_sent') body = <EnterCode view={view} onMoved={load} />
  else if (view.state === 'otp_ok') body = <NewPassword view={view} onMoved={load} onDone={() => setView({ state: 'done', ends: 0 })} />
  else if (view.state === 'done') body = <Done />
  else body = <Ended view={view} onAgain={again} />

  return <AuthLayout><div className="step-in">{body}</div></AuthLayout>
}

function Ask({ onSent }: { onSent: () => void }) {
  const { t } = useTranslation()
  const { form, busy, error, fields, run } = useSubmit()
  const [email, setEmail] = useState('')
  const [as, setAs] = useState<'staff' | 'admin'>('staff')
  return (
    <div>
      <span className="grid h-11 w-11 place-items-center rounded-2xl bg-teal-50 text-teal-600 dark:bg-teal-500/15 dark:text-teal-300"><KeyRound className="h-5 w-5" /></span>
      <div className="mt-4"><Title sub={t(as === 'staff' ? 'reset.askStaffSub' : 'reset.askSub')}>{t('reset.title')}</Title></div>
      <form ref={form} className="mt-6 space-y-4" noValidate onSubmit={(e) => {
        e.preventDefault()
        void run(async () => {
          await doorApi.post('/auth/reset/request', { login: email, as })
          onSent()
        })
      }}>
        <Segmented label={t('reset.who')} value={as} onChange={setAs} options={[['staff', t('reset.asStaff')], ['admin', t('reset.asAdmin')]]} />
        <div>
          <label htmlFor="reset-email" className="mb-1.5 block text-sm font-medium text-slate-700 dark:text-slate-300">{t('hlogin.resetEmail')}</label>
          <div className="relative">
            <UserRound className="pointer-events-none absolute left-3.5 top-1/2 h-4 w-4 -translate-y-1/2 text-slate-400" />
            <input id="reset-email" type="text" autoCapitalize="none" spellCheck={false} autoComplete="username" autoFocus maxLength={254} value={email} onChange={(e) => setEmail(e.target.value)}
              aria-invalid={!!fields.login} aria-describedby={fields.login ? 'reset-email-err' : undefined} className={`${INPUT} pl-10 ${fields.login ? 'invalid' : ''}`} />
          </div>
          {fields.login && <span id="reset-email-err" className="mt-1 block text-xs font-medium text-rose-600 dark:text-rose-400">{fields.login}</span>}
        </div>
        <ErrorBox>{error}</ErrorBox>
        <Primary busy={busy}>{t(as === 'staff' ? 'reset.askStaff' : 'reset.ask')}</Primary>
      </form>
      <div className="mt-5"><Note tone="sky" icon={LockKeyhole}>{t(as === 'staff' ? 'reset.staffNote' : 'reset.adminNote')}</Note></div>
      <BackToSignIn />
    </div>
  )
}

function BackToSignIn() {
  const { t } = useTranslation()
  return <p className="mt-5 text-center text-sm"><Link to="/login" className={LINK}>{t('reset.backToSignIn')}</Link></p>
}

function Waiting() {
  const { t } = useTranslation()
  return (
    <div className="text-center">
      <span className="mx-auto grid h-16 w-16 place-items-center rounded-full bg-amber-50 text-amber-600 ring-8 ring-amber-50/50 dark:bg-amber-500/15 dark:text-amber-300 dark:ring-amber-500/5"><Clock className="h-7 w-7" /></span>
      <div className="mt-5"><Title sub={t('reset.waitingSub')}>{t('reset.waiting')}</Title></div>
      <p className="mt-5 inline-flex items-center gap-2 text-sm text-slate-500" role="status"><LoaderCircle className="h-4 w-4 animate-spin" />{t('reset.waitingFor')}</p>
      <div className="mt-5 text-left"><Note tone="amber" icon={LockKeyhole}>{t('reset.keepOpen')}</Note></div>
      <BackToSignIn />
    </div>
  )
}

/** Minutes and seconds left in the window; asks the server again when it reaches zero. */
function Countdown({ ends, onEnd }: { ends: number; onEnd: () => void }) {
  const { t } = useTranslation()
  const [now, setNow] = useState(() => Date.now())
  const end = useRef(onEnd)
  useEffect(() => { end.current = onEnd }, [onEnd])
  const left = Math.max(0, Math.round((ends - now) / 1000))
  useEffect(() => {
    if (left <= 0) {
      end.current()
      return
    }
    const timer = setTimeout(() => setNow(Date.now()), 1000)
    return () => clearTimeout(timer)
  }, [left])
  const time = `${Math.floor(left / 60)}:${String(left % 60).padStart(2, '0')}`
  return (
    <p className={`mt-4 inline-flex items-center gap-2 rounded-lg px-2.5 py-1 font-mono text-sm font-bold ${left < 60 ? 'bg-rose-50 text-rose-700 dark:bg-rose-500/10 dark:text-rose-300' : 'bg-violet-50 text-violet-700 dark:bg-violet-500/10 dark:text-violet-300'}`} role="timer" aria-label={t('reset.left', { time })}>
      <Clock className="h-4 w-4" />{time}
    </p>
  )
}

type Step = { view: View; onMoved: () => void }

function SendCode({ view, onMoved }: Step) {
  const { t } = useTranslation()
  const { busy, error, run } = useSubmit()
  const send = () => void run(async () => {
    await doorApi.post('/auth/reset/send', {})
    onMoved()
  }, (e) => { if (!moved(e)) return false; onMoved(); return true })
  return (
    <div>
      <span className="grid h-11 w-11 place-items-center rounded-2xl bg-violet-50 text-violet-600 dark:bg-violet-500/15 dark:text-violet-300"><Mail className="h-5 w-5" /></span>
      <div className="mt-4">{view.sentTo
        ? <Title sub={<Trans i18nKey="reset.approvedSub" values={{ email: view.sentTo }} components={{ b: <Strong /> }} shouldUnescape />}>{t('reset.approved')}</Title>
        : <Title sub={t('reset.staffSendSub')}>{t('reset.staffSend')}</Title>}</div>
      <Countdown ends={view.ends} onEnd={() => onMoved()} />
      <div className="mt-6 space-y-4">
        <ErrorBox>{error}</ErrorBox>
        <Primary type="button" busy={busy} onClick={send}>{t('reset.send')}</Primary>
      </div>
    </div>
  )
}

function EnterCode({ view, onMoved }: Step) {
  const { t } = useTranslation()
  const { busy, error, fields, run, fail } = useSubmit()
  const [digits, setDigits] = useState(emptyCode)
  const [sent, setSent] = useState({ nth: 0, wait: view.wait ?? 0 })
  const goOn = (e: ApiError) => { if (!moved(e)) return false; onMoved(); return true }

  const check = (code: string) => {
    if (!/^\d{6}$/.test(code)) return fail({}, t('login.sixDigits'))
    void run(async () => {
      await doorApi.post('/auth/reset/code', { code })
      onMoved()
    }, (e) => { setDigits(emptyCode()); return goOn(e) })
  }
  const resend = () => void run(async () => {
    const { wait } = await doorApi.post<{ wait: number }>('/auth/reset/send', {})
    setSent((s) => ({ nth: s.nth + 1, wait }))
  }, goOn)
  const problem = fields.code || error

  return (
    <div>
      <span className="grid h-11 w-11 place-items-center rounded-2xl bg-sky-50 text-sky-600 dark:bg-sky-500/15 dark:text-sky-300"><Mail className="h-5 w-5" /></span>
      <div className="mt-4"><Title sub={view.sentTo ? <Trans i18nKey="hlogin.codeSub" values={{ email: view.sentTo }} components={{ b: <Strong /> }} shouldUnescape /> : t('reset.staffCodeSub')}>{t('hlogin.codeTitle')}</Title></div>
      <Countdown ends={view.ends} onEnd={() => onMoved()} />
      <form className="mt-6 space-y-4" noValidate onSubmit={(e) => { e.preventDefault(); check(digits.join('')) }}>
        <OtpInput digits={digits} onChange={setDigits} onComplete={check} disabled={busy} invalid={!!problem} />
        <ErrorBox>{problem}</ErrorBox>
        <Primary busy={busy}>{t('hlogin.verifyCode')}</Primary>
      </form>
      <div className="mt-5 flex items-center justify-between text-sm">
        <span className="text-slate-500">{t('hlogin.noCode')}</span><Resend key={sent.nth} wait={sent.wait} onClick={resend} />
      </div>
    </div>
  )
}

function NewPassword({ view, onMoved, onDone }: Step & { onDone: () => void }) {
  const { t } = useTranslation()
  const submit = useSubmit()
  const [password, setPassword] = useState('')
  const [repeat, setRepeat] = useState('')
  const [sum, setSum] = useState('')
  const goOn = (e: ApiError) => { if (!moved(e)) return false; onMoved(); return true }

  const send = () => {
    const bad: Record<string, string> = {}
    if ([...password].length < 12) bad.password = t('invite.short')
    else if (password !== repeat) bad.repeat = t('invite.mismatch')
    if (Object.keys(bad).length) return submit.fail(bad)
    void submit.run(async () => {
      const r = await doorApi.post<{ done: boolean; sum: string }>('/auth/reset/password', { password })
      setSum(r.sum)
    }, goOn)
  }

  return (
    <div>
      <span className="grid h-11 w-11 place-items-center rounded-2xl bg-teal-50 text-teal-600 dark:bg-teal-500/15 dark:text-teal-300"><LockKeyhole className="h-5 w-5" /></span>
      <div className="mt-4"><Title sub={t('reset.newSub')}>{t('reset.newTitle')}</Title></div>
      <Countdown ends={view.ends} onEnd={() => onMoved()} />
      <form ref={submit.form} className="mt-6 space-y-4" noValidate onSubmit={(e) => { e.preventDefault(); send() }}>
        <Field label={t('invite.password')} hint={t('invite.hint')} type="password" autoComplete="new-password" autoFocus maxLength={128} value={password} onChange={(e) => setPassword(e.target.value)} error={submit.fields.password} />
        <Field label={t('invite.repeat')} type="password" autoComplete="new-password" maxLength={128} value={repeat} onChange={(e) => setRepeat(e.target.value)} error={submit.fields.repeat} />
        <ErrorBox>{submit.error}</ErrorBox>
        <Primary busy={submit.busy}>{t('reset.change')}</Primary>
      </form>
      {sum && <Captcha password={password} first={sum} onDone={onDone} onMoved={(e) => goOn(e)} onClose={() => setSum('')} />}
    </div>
  )
}

/** The arithmetic check before the password is changed (Doc 06 §2 step 6). */
function Captcha({ password, first, onDone, onMoved, onClose }: { password: string; first: string; onDone: () => void; onMoved: (e: ApiError) => boolean; onClose: () => void }) {
  const { t } = useTranslation()
  const submit = useSubmit()
  const [sum, setSum] = useState(first)
  const [answer, setAnswer] = useState('')
  const send = () => {
    if (!answer.trim()) return submit.fail({ answer: t('hlogin.sumFirst') })
    void submit.run(async () => {
      const r = await doorApi.post<{ done: boolean; sum: string }>('/auth/reset/password', { password, answer: answer.trim() })
      if (r.done) return onDone()
      setSum(r.sum)
      setAnswer('')
      submit.fail({ answer: t('hlogin.sumWrong') })
    }, onMoved)
  }
  return (
    <Modal title={t('hlogin.sumTitle')} sub={t('hlogin.sumSub')} size="max-w-sm" ok={t('reset.change')} submit={submit} onSubmit={send} onClose={onClose}>
      <div className="space-y-4">
        <div className="flex"><Puzzle text={sum} /></div>
        <Field label={t('hlogin.answer')} inputMode="numeric" autoComplete="off" maxLength={5} mono value={answer} onChange={(e) => setAnswer(e.target.value)} error={submit.fields.answer} />
        {submit.error && <Note tone="rose" icon={CircleX}>{submit.error}</Note>}
      </div>
    </Modal>
  )
}

function Done() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  return (
    <div className="text-center">
      <span className="mx-auto grid h-16 w-16 place-items-center rounded-full bg-teal-50 text-teal-600 ring-8 ring-teal-50/50 dark:bg-teal-500/15 dark:text-teal-400 dark:ring-teal-500/5"><Tick /></span>
      <div className="mt-5"><Title sub={t('reset.doneSub')}>{t('reset.done')}</Title></div>
      <Primary type="button" className="mt-6" onClick={() => void navigate('/login')}>{t('invite.toSignIn')}</Primary>
    </div>
  )
}

function Ended({ view, onAgain }: { view: View; onAgain: () => void }) {
  const { t } = useTranslation()
  const state = view.state as 'rejected' | 'expired' | 'replaced' | 'failed'
  const rejected = state === 'rejected'
  const Icon = rejected ? ShieldX : TimerOff
  return (
    <div className="text-center">
      <span className={`mx-auto grid h-16 w-16 place-items-center rounded-full ${rejected ? 'bg-rose-50 text-rose-600 dark:bg-rose-500/15 dark:text-rose-300' : 'bg-slate-100 text-slate-500 dark:bg-slate-800'}`}><Icon className="h-7 w-7" /></span>
      <div className="mt-5"><Title sub={t(`reset.ended.${state}Text`)}>{t(`reset.ended.${state}`)}</Title></div>
      {rejected && view.reason && <div className="mt-4 text-left"><Note tone="rose" icon={ShieldX}>{t('reset.reason', { reason: view.reason })}</Note></div>}
      <Primary type="button" className="mt-6" onClick={onAgain}>{t('reset.again')}</Primary>
      <BackToSignIn />
    </div>
  )
}
