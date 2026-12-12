import { Ban, HeartPulse, Link2Off, Lock, ShieldAlert, ShieldCheck, TimerOff, type LucideIcon } from 'lucide-react'
import { useEffect, useState, type ReactNode } from 'react'
import { Trans, useTranslation } from 'react-i18next'
import { useLocation } from 'react-router'
import { ApiError } from '../../../lib/api.ts'
import { ThemeButton } from '../../../ui/AppShell.tsx'
import { emptyCode } from '../../../ui/otp.ts'
import { OtpInput } from '../../../ui/OtpInput.tsx'
import { Failed, Loading } from '../../../ui/states.tsx'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { hospital } from '../api.ts'
import { useHospital } from '../session.ts'
import { ErrorBox, Primary, Resend, Strong, Tick } from './parts.tsx'

type Info = { name: string; device: string; ip: string; at: string; sentTo: string; wait: number }
type Step = { at: 'loading' | 'failed' | 'invalid' | 'expired' | 'blocked' | 'done' } | { at: 'ask'; info: Info }

/** Opened on the admin's phone, from the QR code on the computer. */
export function VerifyPage() {
  const { t } = useTranslation()
  const { name } = useHospital()
  const token = useLocation().hash.slice(1)
  useEffect(() => { document.title = `${t('hverify.sub')} · ${name}` }, [t, name])
  return (
    <div className="mx-auto flex min-h-screen w-full max-w-md flex-col px-4 pb-6 pt-4">
      <header className="flex items-center justify-between">
        <div className="flex items-center gap-2.5">
          <div className="grid h-9 w-9 place-items-center rounded-xl bg-gradient-to-br from-teal-500 to-cyan-700 text-white shadow-sm"><HeartPulse className="h-5 w-5" /></div>
          <div className="leading-tight"><p className="text-[15px] font-bold tracking-tight text-slate-900 dark:text-white">{t('brand.name')}</p><p className="text-[11px] text-slate-500">{t('hverify.sub')}</p></div>
        </div>
        <ThemeButton className="grid h-9 w-9 place-items-center rounded-lg border border-slate-200 bg-white text-slate-600 dark:border-slate-800 dark:bg-slate-900 dark:text-slate-300" />
      </header>
      <main className="flex flex-1 flex-col justify-center py-6" aria-live="polite">
        <div className="step-in rounded-3xl border border-slate-200 bg-white p-6 shadow-sm dark:border-slate-800 dark:bg-slate-900"><Steps key={token} token={token} /></div>
      </main>
      <p className="flex items-center justify-center gap-1.5 text-center text-[11px] text-slate-400"><Lock className="h-3 w-3" />{t('hverify.foot')}</p>
    </div>
  )
}

function Steps({ token }: { token: string }) {
  const { t } = useTranslation()
  const [step, setStep] = useState<Step>({ at: token ? 'loading' : 'invalid' })
  const [tries, setTries] = useState(0)

  useEffect(() => {
    if (!token) return
    let gone = false
    hospital.post<Info>('/verify/open', { token }).then(
      (info) => { if (!gone) setStep({ at: 'ask', info }) },
      (e) => {
        if (gone) return
        const code = e instanceof ApiError ? e.code : ''
        setStep({ at: code === 'link_expired' ? 'expired' : code === 'invalid_input' ? 'invalid' : 'failed' })
      },
    )
    return () => { gone = true }
  }, [token, tries])

  switch (step.at) {
    case 'loading':
      return <Loading />
    case 'failed':
      return <Failed onRetry={() => { setStep({ at: 'loading' }); setTries(tries + 1) }} />
    case 'invalid':
      return <End icon={Link2Off} tone="bg-slate-100 text-slate-500 dark:bg-slate-800" title={t('hverify.invalid')} text={t('hverify.invalidText')} />
    case 'expired':
      return <End icon={TimerOff} tone="bg-amber-50 text-amber-600 dark:bg-amber-500/15" title={t('hverify.expired')} text={t('hverify.invalidText')} />
    case 'blocked':
      return <End icon={ShieldAlert} tone="bg-rose-50 text-rose-600 dark:bg-rose-500/15" title={t('hverify.blocked')} text={t('hverify.blockedText')} />
    case 'done':
      return <End tone="bg-teal-50 text-teal-600 dark:bg-teal-500/15 dark:text-teal-400" title={t('hverify.done')} text={t('hverify.doneText')} />
    case 'ask':
      return <Ask token={token} info={step.info} onEnd={(at) => setStep({ at })} />
  }
}

function End({ icon: Icon, tone, title, text }: { icon?: LucideIcon; tone: string; title: string; text: string }) {
  return (
    <div className="py-4 text-center">
      <span className={`mx-auto grid h-16 w-16 place-items-center rounded-full ${tone}`}>{Icon ? <Icon className="h-7 w-7" /> : <Tick />}</span>
      <h1 className="mt-5 text-xl font-bold tracking-tight text-slate-900 dark:text-white">{title}</h1>
      <p className="mx-auto mt-2 max-w-xs text-sm text-slate-500 dark:text-slate-400">{text}</p>
    </div>
  )
}

function Ask({ token, info, onEnd }: { token: string; info: Info; onEnd: (at: 'done' | 'blocked' | 'expired') => void }) {
  const { t } = useTranslation()
  const { name } = useHospital()
  const { busy, error, fields, run, fail } = useSubmit()
  const [digits, setDigits] = useState(emptyCode)
  const [sent, setSent] = useState({ nth: 0, wait: info.wait })

  const work = (job: () => Promise<void>) => run(job, (e) => {
    setDigits(emptyCode)
    if (e.code !== 'link_expired') return false
    onEnd('expired')
    return true
  })
  const send = (code: string) => {
    if (!/^\d{6}$/.test(code)) return fail({}, t('login.sixDigits'))
    void work(async () => {
      await hospital.post('/verify/code', { token, code })
      onEnd('done')
    })
  }
  const problem = fields.code || error
  const rows: [string, ReactNode][] = [
    [t('hverify.name'), info.name], [t('hverify.device'), info.device], [t('hverify.ip'), info.ip],
    [t('hverify.time'), new Date(info.at).toLocaleTimeString('en-IN', { hour: 'numeric', minute: '2-digit' })],
  ]

  return (
    <>
      <div className="flex items-center gap-3">
        <span className="grid h-11 w-11 shrink-0 place-items-center rounded-2xl bg-amber-50 text-amber-600 dark:bg-amber-500/15 dark:text-amber-300"><ShieldCheck className="h-5 w-5" /></span>
        <div><h1 className="text-lg font-bold tracking-tight text-slate-900 dark:text-white">{t('hverify.title')}</h1><p className="text-xs text-slate-500">{t('hverify.account', { hospital: name })}</p></div>
      </div>
      <dl className="mt-5 divide-y divide-slate-100 rounded-2xl border border-slate-200 text-sm dark:divide-slate-800 dark:border-slate-800">
        {rows.map(([k, v]) => <div key={k} className="flex items-center justify-between gap-3 px-3.5 py-2.5"><dt className="text-slate-500">{k}</dt><dd className="truncate font-medium text-slate-800 dark:text-slate-200">{v}</dd></div>)}
      </dl>
      <form className="mt-6" noValidate onSubmit={(e) => { e.preventDefault(); send(digits.join('')) }}>
        <p className="block text-sm font-medium text-slate-700 dark:text-slate-300"><Trans i18nKey="hverify.code" values={{ email: info.sentTo }} components={{ b: <Strong /> }} shouldUnescape /></p>
        <div className="mt-2.5"><OtpInput digits={digits} onChange={setDigits} onComplete={send} disabled={busy} invalid={!!problem} /></div>
        <div className="mt-3"><ErrorBox>{problem}</ErrorBox></div>
        <Primary busy={busy} className="mt-4 !h-12">{t('hverify.submit')}</Primary>
      </form>
      <div className="mt-4 flex items-center justify-between text-sm">
        <span className="text-slate-500">{t('hverify.noCode')}</span>
        <Resend key={sent.nth} wait={sent.wait} onClick={() => void work(async () => {
          const { wait } = await hospital.post<{ wait: number }>('/verify/resend', { token })
          setSent({ nth: sent.nth + 1, wait })
          toast(t('hlogin.sent'), t('hlogin.sentText'))
        })} />
      </div>
      <button type="button" disabled={busy} onClick={() => void work(async () => { await hospital.post('/verify/deny', { token }); onEnd('blocked') })} className="mt-6 inline-flex w-full items-center justify-center gap-2 rounded-xl border border-rose-200 px-4 py-2.5 text-sm font-semibold text-rose-600 transition hover:bg-rose-50 dark:border-rose-500/30 dark:text-rose-400 dark:hover:bg-rose-500/10"><Ban className="h-4 w-4" />{t('hverify.notMe')}</button>
    </>
  )
}
