import { useQuery } from '@tanstack/react-query'
import { ArrowRight, Info, Smartphone } from 'lucide-react'
import { useEffect, useState } from 'react'
import { Trans, useTranslation } from 'react-i18next'
import { Navigate, useLocation } from 'react-router'
import { Note } from '../../ui/display.tsx'
import { emptyCode } from '../../ui/otp.ts'
import { OtpInput } from '../../ui/OtpInput.tsx'
import { toast } from '../../ui/toast.ts'
import { useSubmit } from '../../ui/useSubmit.ts'
import { AuthLayout } from '../hospital/auth/AuthLayout.tsx'
import { Back, ErrorBox, INPUT, LINK, Primary, Resend, Strong, Title } from '../hospital/auth/parts.tsx'
import { useHospital } from '../hospital/session.ts'
import { door, mobileOf, portal, useSession, type Me } from './portal.ts'

type Sent = { phone: string; ticket: string; wait: number; n: number }

/** No demo screen: a mobile number, then the code sent to it. */
export function SignIn() {
  const { t } = useTranslation()
  const { name } = useHospital()
  const { state } = useSession()
  const from = (useLocation().state as { from?: string } | null)?.from ?? '/'
  const [phone, setPhone] = useState('')
  const [sent, setSent] = useState<Sent | null>(null)
  useEffect(() => { document.title = `${t('portal.door.title')} · ${name}` }, [t, name])
  if (state.status === 'in') return <Navigate to={from} replace />
  return (
    <AuthLayout patient>
      {sent
        ? <Code key={sent.n} sent={sent} onSent={setSent} onBack={() => setSent(null)} />
        : <Phone phone={phone} setPhone={setPhone} onSent={setSent} notice={state.status === 'out' ? state.notice : undefined} />}
    </AuthLayout>
  )
}

const ask = (phone: string) => door.post<{ ticket: string; wait: number }>('/auth/code', { phone })

function Phone({ phone, setPhone, onSent, notice }: { phone: string; setPhone: (v: string) => void; onSent: (s: Sent) => void; notice?: string }) {
  const { t } = useTranslation()
  const { name } = useHospital()
  const { form, busy, error, fields, run, fail } = useSubmit()
  const open = useQuery({ queryKey: ['door'], queryFn: () => door.get<{ canSend: boolean; readOnly: boolean }>('/door') })
  const send = () => {
    const number = mobileOf(phone)
    if (!number) return fail({ phone: t('portal.door.badPhone') })
    void run(async () => {
      const r = await ask(number)
      onSent({ phone: number, ...r, n: 1 })
    })
  }
  return (
    <div className={error ? 'shake' : 'step-in'}>
      <h1 className="text-2xl font-bold tracking-tight text-slate-900 dark:text-white">{t('portal.door.title')}</h1>
      <p className="mt-1.5 text-sm text-slate-500 dark:text-slate-400"><Trans i18nKey="portal.door.welcome" values={{ hospital: name }} components={{ b: <Strong /> }} shouldUnescape /></p>
      <form ref={form} className="mt-7 space-y-4" noValidate onSubmit={(e) => { e.preventDefault(); send() }}>
        {notice && <Note tone="amber" icon={Info}>{notice}</Note>}
        {open.data?.readOnly && <Note tone="amber" icon={Info}>{t('portal.door.readOnly')}</Note>}
        {(open.data && !open.data.canSend) || open.isError ? <Note tone="amber" icon={Info}>{open.isError ? open.error.message : t('portal.door.noTexts')}</Note> : null}
        <div>
          <label htmlFor="phone" className="mb-1.5 block text-sm font-medium text-slate-700 dark:text-slate-300">{t('portal.door.phone')}</label>
          <div className="relative">
            <Smartphone className="pointer-events-none absolute left-3.5 top-1/2 h-4 w-4 -translate-y-1/2 text-slate-400" />
            <input id="phone" type="tel" inputMode="tel" autoComplete="tel-national" autoFocus maxLength={20} value={phone} onChange={(e) => setPhone(e.target.value)}
              aria-invalid={!!fields.phone} aria-describedby={fields.phone ? 'phone-err' : 'phone-hint'} className={`${INPUT} pl-10 ${fields.phone ? 'invalid' : ''}`} />
          </div>
          {fields.phone ? <span id="phone-err" className="mt-1 block text-xs font-medium text-rose-600 dark:text-rose-400">{fields.phone}</span>
            : <span id="phone-hint" className="mt-1 block text-xs text-slate-500">{t('portal.door.phoneHint')}</span>}
        </div>
        <ErrorBox>{error}</ErrorBox>
        <Primary busy={busy} disabled={open.data?.canSend === false}>{t('portal.door.send')}{!busy && <ArrowRight className="h-4 w-4" />}</Primary>
      </form>
      <p className="mt-5 text-center text-sm text-slate-500">{t('portal.door.staff')} <a href="/login" className={LINK}>{t('portal.door.toStaff')}</a></p>
    </div>
  )
}

function Code({ sent, onSent, onBack }: { sent: Sent; onSent: (s: Sent) => void; onBack: () => void }) {
  const { t } = useTranslation()
  const { signIn } = useSession()
  const { form, busy, error, fields, run, fail } = useSubmit()
  const again = useSubmit()
  const [digits, setDigits] = useState(emptyCode)
  const verify = (code: string) => {
    if (code.length < 6) return fail({ code: t('common.required') })
    void run(async () => {
      await door.post('/auth/verify', { ticket: sent.ticket, code })
      signIn(await portal.get<Me>('/auth/me'))
    }, () => { setDigits(emptyCode) })
  }
  const resend = () => void again.run(async () => {
    const r = await ask(sent.phone)
    onSent({ ...sent, ...r, n: sent.n + 1 })
    toast(t('portal.door.sent'))
  })
  return (
    <div className={error || fields.code ? 'shake' : 'step-in'}>
      <Back onClick={onBack}>{t('portal.door.other')}</Back>
      <Title sub={<Trans i18nKey="portal.door.codeSub" values={{ phone: sent.phone }} components={{ b: <Strong /> }} />}>{t('portal.door.codeTitle')}</Title>
      <form ref={form} className="mt-6 space-y-4" noValidate onSubmit={(e) => { e.preventDefault(); verify(digits.join('')) }}>
        <OtpInput digits={digits} onChange={setDigits} onComplete={verify} disabled={busy} invalid={!!fields.code} />
        <ErrorBox>{fields.code || error || again.error}</ErrorBox>
        <Primary busy={busy}>{t('portal.door.verify')}</Primary>
      </form>
      <p className="mt-5 text-center text-sm text-slate-500"><Resend wait={sent.wait} onClick={resend} /></p>
      <p className="mt-2 text-center text-xs text-slate-500">{t('portal.door.noCode')}</p>
    </div>
  )
}
