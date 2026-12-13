import { CircleX, KeyRound } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Note } from '../../../ui/display.tsx'
import { Field, Select } from '../../../ui/form.tsx'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { hospital } from '../api.ts'
import { useHospital, useSession, type Me } from '../session.ts'
import { AuthLayout } from './AuthLayout.tsx'
import { LINK, Primary, Title } from './parts.tsx'

const QUESTIONS = ['birth_city', 'first_school', 'childhood_friend', 'first_job_city', 'favourite_teacher'] as const

/** Signed in with a printed slip's temporary password: nothing else opens until they choose their own. */
export function OwnPasswordPage({ me }: { me: Me }) {
  const { t } = useTranslation()
  const { name } = useHospital()
  const { signIn, signOut } = useSession()
  const { form, busy, error, fields, run, fail } = useSubmit()
  const [password, setPassword] = useState('')
  const [repeat, setRepeat] = useState('')
  const [question, setQuestion] = useState('')
  const [answer, setAnswer] = useState('')
  const expired = !!me.user.passwordExpired
  useEffect(() => { document.title = `${t('ownpw.title')} · ${name}` }, [t, name])

  function send() {
    const bad: Record<string, string> = {}
    if ([...password].length < 12) bad.password = t('invite.short')
    else if (password !== repeat) bad.repeat = t('invite.mismatch')
    if (!expired && !question) bad.question = t('hinvite.choose')
    if (!expired && answer.trim().length < 3) bad.answer = t('hinvite.shortAnswer')
    if (Object.keys(bad).length) return fail(bad)
    void run(async () => {
      const r = await hospital.post<{ signInAgain: boolean }>('/auth/password', expired ? { password } : { password, question, answer })
      // Admins pass the second check on their next sign-in, now that they have a question.
      if (r.signInAgain) await signOut()
      else signIn({ ...me, user: { ...me.user, mustChangePassword: false } })
    })
  }

  return (
    <AuthLayout>
      <div className="step-in">
        <span className="grid h-11 w-11 place-items-center rounded-2xl bg-teal-50 text-teal-600 dark:bg-teal-500/15 dark:text-teal-300"><KeyRound className="h-5 w-5" /></span>
        <div className="mt-4"><Title sub={t(expired ? 'ownpw.expiredSub' : 'ownpw.sub', { name: me.user.name })}>{t(expired ? 'ownpw.expired' : 'ownpw.title')}</Title></div>
        <form ref={form} className="mt-6 space-y-4" noValidate onSubmit={(e) => { e.preventDefault(); send() }}>
          <Field label={t('invite.password')} hint={t('invite.hint')} type="password" autoComplete="new-password" autoFocus maxLength={128} value={password} onChange={(e) => setPassword(e.target.value)} error={fields.password} />
          <Field label={t('invite.repeat')} type="password" autoComplete="new-password" maxLength={128} value={repeat} onChange={(e) => setRepeat(e.target.value)} error={fields.repeat} />
          {!expired && <><Select label={t('hinvite.question')} value={question} onChange={(e) => setQuestion(e.target.value)} error={fields.question} options={[['', t('hinvite.choose')], ...QUESTIONS.map((q): [string, string] => [q, t(`questions.${q}`)])]} />
          <Field label={t('hinvite.answer')} hint={t('hinvite.answerHint')} autoComplete="off" maxLength={100} value={answer} onChange={(e) => setAnswer(e.target.value)} error={fields.answer} /></>}
          {error && <Note tone="rose" icon={CircleX}>{error}</Note>}
          <Primary busy={busy}>{t('ownpw.submit')}</Primary>
        </form>
        <button type="button" className={`mt-4 text-sm ${LINK}`} onClick={() => void signOut()}>{t('shell.signOut')}</button>
      </div>
    </AuthLayout>
  )
}
