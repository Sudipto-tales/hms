import { CircleX, Copy, Download, KeyRound, Link2Off, LockKeyhole, RefreshCw, Smartphone } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useLocation, useNavigate } from 'react-router'
import { Button } from '../../../ui/Button.tsx'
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

type Setup = { secret: string; qr: string }
type Step =
  | { at: 'password'; problem?: string }
  | { at: 'scan'; ticket: string; setup: Setup | null }
  | { at: 'codes'; me: Me; codes: string[] }
  | { at: 'bad'; why: string }

export function InvitePage() {
  const { t } = useTranslation()
  const token = useLocation().hash.slice(1)
  // A second link opened in the same tab starts over.
  return <AuthLayout><Invite key={token} token={token} bad={t('invite.badText')} /></AuthLayout>
}

function Invite({ token, bad }: { token: string; bad: string }) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const { signIn } = useSession()
  const [step, setStep] = useState<Step>(token ? { at: 'password' } : { at: 'bad', why: bad })

  useEffect(() => { document.title = `${t('invite.title')} · HMS` }, [t])
  const dead = (why: string) => setStep({ at: 'bad', why })
  const restart = (problem: string) => setStep({ at: 'password', problem })

  switch (step.at) {
    case 'password':
      return <PasswordStep token={token} problem={step.problem} onBad={dead} onTicket={(ticket, setup) => setStep({ at: 'scan', ticket, setup })} />
    case 'scan':
      return <ScanStep ticket={step.ticket} first={step.setup} onBad={dead} onRestart={restart} onDone={(me, codes) => setStep({ at: 'codes', me, codes })} />
    case 'codes':
      return <CodesStep codes={step.codes} onDone={() => { signIn(step.me); void navigate('/', { replace: true }) }} />
    case 'bad':
      return (
        <>
          <Heading icon={Link2Off} title={t('invite.badTitle')} sub={step.why} />
          <BigButton type="button" className="mt-6" onClick={() => void navigate('/login')}>{t('invite.toSignIn')}</BigButton>
        </>
      )
  }
}

const newSetup = (ticket: string) => platform.post<Setup>('/mfa/setup', { ticket })

type PasswordProps = { token: string; problem?: string; onBad: (why: string) => void; onTicket: (ticket: string, setup: Setup | null) => void }

function PasswordStep({ token, problem, onBad, onTicket }: PasswordProps) {
  const { t } = useTranslation()
  const { form, busy, error, fields, run, fail } = useSubmit()
  const [password, setPassword] = useState('')
  const [repeat, setRepeat] = useState('')

  function send() {
    if ([...password].length < 12) return fail({ password: t('invite.short') })
    if (password !== repeat) return fail({ repeat: t('invite.mismatch') })
    void run(async () => {
      const { ticket } = await platform.post<{ ticket: string }>('/invites/accept', { token, password })
      // The password is already saved, so a failure here must not ask for it again.
      onTicket(ticket, await newSetup(ticket).catch(() => null))
    }, (e) => {
      // A damaged link fails the token check; there is no field to show that under.
      if (e.code !== 'invite_invalid' && !e.fields.token) return false
      onBad(e.fields.token ? t('invite.badText') : e.message)
      return true
    })
  }

  return (
    <>
      <Heading icon={LockKeyhole} title={t('invite.title')} sub={t('invite.sub')} />
      <form ref={form} className="mt-6 space-y-4" noValidate onSubmit={(e) => { e.preventDefault(); send() }}>
        <Field label={t('invite.password')} hint={t('invite.hint')} type="password" autoComplete="new-password" autoFocus maxLength={128} value={password} onChange={(e) => setPassword(e.target.value)} error={fields.password} />
        <Field label={t('invite.repeat')} type="password" autoComplete="new-password" maxLength={128} value={repeat} onChange={(e) => setRepeat(e.target.value)} error={fields.repeat} />
        {(error || problem) && <Note tone="rose" icon={CircleX}>{error || problem}</Note>}
        <BigButton disabled={busy}>{t('login.continue')}</BigButton>
      </form>
    </>
  )
}

type ScanProps = { ticket: string; first: Setup | null; onBad: (why: string) => void; onRestart: (why: string) => void; onDone: (me: Me, codes: string[]) => void }

function ScanStep({ ticket, first, onBad, onRestart, onDone }: ScanProps) {
  const { t } = useTranslation()
  const { form, busy, error, fields, run, fail } = useSubmit()
  const [setup, setSetup] = useState(first)
  const [digits, setDigits] = useState(emptyCode)

  const work = (job: () => Promise<void>) => run(job, (e) => {
    setDigits(emptyCode)
    if (e.code === 'invite_invalid') onBad(e.message)
    else if (e.code === 'ticket_expired') onRestart(e.message)
    else return false
    return true
  })
  const send = (code: string) => {
    if (!/^\d{6}$/.test(code)) return fail({}, t('login.sixDigits'))
    return work(async () => {
      const { recoveryCodes, ...me } = await platform.post<Me & { recoveryCodes: string[] }>('/mfa/confirm', { ticket, code })
      onDone(me, recoveryCodes)
    })
  }
  const problem = fields.code || error

  return (
    <>
      <Heading icon={Smartphone} title={t('invite.scanTitle')} sub={t('invite.scanSub')} />
      {!setup && (
        <div className="mt-6 space-y-4">
          <Note tone="rose" icon={CircleX}>{error || t('invite.qrFailed')}</Note>
          <Button icon={RefreshCw} disabled={busy} onClick={() => void work(async () => setSetup(await newSetup(ticket)))}>{t('common.tryAgain')}</Button>
        </div>
      )}
      {setup && (
        <form ref={form} className="mt-6" noValidate onSubmit={(e) => { e.preventDefault(); void send(digits.join('')) }}>
          <div className="mx-auto w-fit rounded-2xl bg-white p-3 ring-1 ring-slate-200 dark:ring-slate-700"><img src={setup.qr} alt={t('invite.qrAlt')} width={192} height={192} /></div>
          <p className="mt-4 text-xs text-slate-500 dark:text-slate-400">{t('invite.cantScan')}</p>
          <p className="mt-1 select-all break-all rounded-xl bg-slate-100 px-3 py-2 font-mono text-xs dark:bg-slate-800">{setup.secret}</p>
          <div className="mt-5"><OtpInput digits={digits} onChange={setDigits} onComplete={send} disabled={busy} invalid={!!problem} /></div>
          {problem && <div className="mt-3"><Note tone="rose" icon={CircleX}>{problem}</Note></div>}
          <BigButton className="mt-5" disabled={busy}>{t('invite.confirm')}</BigButton>
        </form>
      )}
    </>
  )
}

function CodesStep({ codes, onDone }: { codes: string[]; onDone: () => void }) {
  const { t } = useTranslation()
  const [saved, setSaved] = useState(false)
  const text = codes.join('\n')

  useEffect(() => {
    const warn = (e: BeforeUnloadEvent) => e.preventDefault()
    window.addEventListener('beforeunload', warn)
    return () => window.removeEventListener('beforeunload', warn)
  }, [])

  async function copy() {
    try {
      await navigator.clipboard.writeText(text)
      toast(t('invite.copied'))
    } catch {
      toast(t('invite.copyFailed'), '', 'rose', CircleX)
    }
  }
  function download() {
    const url = URL.createObjectURL(new Blob([text + '\n'], { type: 'text/plain' }))
    const a = document.createElement('a')
    a.href = url
    a.download = 'hms-recovery-codes.txt'
    a.click()
    setTimeout(() => URL.revokeObjectURL(url), 1000)
  }

  return (
    <>
      <Heading icon={KeyRound} title={t('invite.codesTitle')} sub={t('invite.codesSub')} />
      <ul className="mt-6 grid grid-cols-2 gap-2 rounded-2xl border border-slate-200 bg-white p-4 font-mono text-xs dark:border-slate-800 dark:bg-slate-900">
        {codes.map((c) => <li key={c} className="select-all break-all">{c}</li>)}
      </ul>
      <div className="mt-3 flex gap-2">
        <Button icon={Copy} onClick={() => void copy()}>{t('invite.copy')}</Button>
        <Button icon={Download} onClick={download}>{t('invite.download')}</Button>
      </div>
      <label className="mt-5 flex items-center gap-2 text-sm font-medium"><input type="checkbox" className="h-4 w-4 accent-teal-600" checked={saved} onChange={(e) => setSaved(e.target.checked)} />{t('invite.saved')}</label>
      <BigButton type="button" className="mt-5" disabled={!saved} onClick={onDone}>{t('invite.finish')}</BigButton>
    </>
  )
}
