import { CircleX, Link2Off, LockKeyhole } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useLocation, useNavigate } from 'react-router'
import { ApiError } from '../../../lib/api.ts'
import { Note } from '../../../ui/display.tsx'
import { Field, Select } from '../../../ui/form.tsx'
import { Failed, Loading } from '../../../ui/states.tsx'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { hospital } from '../api.ts'
import { useHospital } from '../session.ts'
import { AuthLayout } from './AuthLayout.tsx'
import { Primary, Tick, Title } from './parts.tsx'

type Question = 'birth_city' | 'first_school' | 'childhood_friend' | 'first_job_city' | 'favourite_teacher'
type Invite = { name: string; email: string; questions: Question[] }
type Step = { at: 'loading' } | { at: 'failed' } | { at: 'form'; invite: Invite } | { at: 'done' } | { at: 'bad' }

export function InvitePage() {
  const token = useLocation().hash.slice(1)
  // A second link opened in the same tab starts over.
  return <AuthLayout><Steps key={token} token={token} /></AuthLayout>
}

// 422: the link was damaged on the way.
const dead = (e: unknown) => e instanceof ApiError && (e.code === 'invite_invalid' || !!e.fields.token)

function Steps({ token }: { token: string }) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const { name } = useHospital()
  const [step, setStep] = useState<Step>(token ? { at: 'loading' } : { at: 'bad' })
  const [tries, setTries] = useState(0)
  useEffect(() => { document.title = `${t('hinvite.title')} · ${name}` }, [t, name])

  useEffect(() => {
    if (!token) return
    let gone = false
    hospital.post<Invite>('/invites/open', { token }).then(
      (invite) => { if (!gone) setStep({ at: 'form', invite }) },
      (e) => { if (!gone) setStep({ at: dead(e) ? 'bad' : 'failed' }) },
    )
    return () => { gone = true }
  }, [token, tries])

  switch (step.at) {
    case 'loading':
      return <Loading />
    case 'failed':
      return <Failed onRetry={() => { setStep({ at: 'loading' }); setTries(tries + 1) }} />
    case 'form':
      return <Form token={token} invite={step.invite} onDone={() => setStep({ at: 'done' })} onBad={() => setStep({ at: 'bad' })} />
    case 'done':
      return (
        <div className="step-in text-center">
          <span className="mx-auto grid h-16 w-16 place-items-center rounded-full bg-teal-50 text-teal-600 dark:bg-teal-500/15 dark:text-teal-400"><Tick /></span>
          <div className="mt-5"><Title sub={t('hinvite.doneText')}>{t('hinvite.done')}</Title></div>
          <Primary type="button" className="mt-6" onClick={() => void navigate('/login', { replace: true })}>{t('invite.toSignIn')}</Primary>
        </div>
      )
    case 'bad':
      return (
        <div className="text-center">
          <span className="mx-auto grid h-16 w-16 place-items-center rounded-full bg-slate-100 text-slate-500 dark:bg-slate-800"><Link2Off className="h-7 w-7" /></span>
          <div className="mt-5"><Title sub={t('hinvite.badText')}>{t('invite.badTitle')}</Title></div>
          <Primary type="button" className="mt-6" onClick={() => void navigate('/login')}>{t('invite.toSignIn')}</Primary>
        </div>
      )
  }
}

function Form({ token, invite, onDone, onBad }: { token: string; invite: Invite; onDone: () => void; onBad: () => void }) {
  const { t } = useTranslation()
  const { form, busy, error, fields, run, fail } = useSubmit()
  const [password, setPassword] = useState('')
  const [repeat, setRepeat] = useState('')
  const [question, setQuestion] = useState('')
  const [answer, setAnswer] = useState('')

  function send() {
    const bad: Record<string, string> = {}
    if ([...password].length < 12) bad.password = t('invite.short')
    else if (password !== repeat) bad.repeat = t('invite.mismatch')
    if (!question) bad.question = t('hinvite.choose')
    if (answer.trim().length < 3) bad.answer = t('hinvite.shortAnswer')
    if (Object.keys(bad).length) return fail(bad)
    void run(async () => {
      await hospital.post('/invites/accept', { token, password, question, answer })
      onDone()
    }, (e) => {
      if (!dead(e)) return false
      onBad()
      return true
    })
  }

  return (
    <div className="step-in">
      <span className="grid h-11 w-11 place-items-center rounded-2xl bg-teal-50 text-teal-600 dark:bg-teal-500/15 dark:text-teal-300"><LockKeyhole className="h-5 w-5" /></span>
      <div className="mt-4"><Title sub={t('hinvite.sub', { name: invite.name, email: invite.email })}>{t('hinvite.title')}</Title></div>
      <form ref={form} className="mt-6 space-y-4" noValidate onSubmit={(e) => { e.preventDefault(); send() }}>
        <input type="hidden" autoComplete="username" value={invite.email} readOnly />
        <Field label={t('invite.password')} hint={t('invite.hint')} type="password" autoComplete="new-password" autoFocus maxLength={128} value={password} onChange={(e) => setPassword(e.target.value)} error={fields.password} />
        <Field label={t('invite.repeat')} type="password" autoComplete="new-password" maxLength={128} value={repeat} onChange={(e) => setRepeat(e.target.value)} error={fields.repeat} />
        <Select label={t('hinvite.question')} value={question} onChange={(e) => setQuestion(e.target.value)} error={fields.question} options={[['', t('hinvite.choose')], ...invite.questions.map((q): [string, string] => [q, t(`questions.${q}`)])]} />
        <Field label={t('hinvite.answer')} hint={t('hinvite.answerHint')} autoComplete="off" maxLength={100} value={answer} onChange={(e) => setAnswer(e.target.value)} error={fields.answer} />
        {error && <Note tone="rose" icon={CircleX}>{error}</Note>}
        <Primary busy={busy}>{t('hinvite.submit')}</Primary>
      </form>
    </div>
  )
}
