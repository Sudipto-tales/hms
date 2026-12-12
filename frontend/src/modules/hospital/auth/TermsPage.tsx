import { FileCheck, TriangleAlert } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Note } from '../../../ui/display.tsx'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { hospital } from '../api.ts'
import { useHospital, useSession, type Me } from '../session.ts'
import { AuthLayout } from './AuthLayout.tsx'
import { ErrorBox, LINK, Primary, Title } from './parts.tsx'

export function TermsPage({ me }: { me: Me }) {
  const { t } = useTranslation()
  const { name } = useHospital()
  const { signIn, signOut } = useSession()
  const { form, busy, error, run } = useSubmit()
  const [ticked, setTicked] = useState(false)
  useEffect(() => { document.title = `${t('terms.title')} · ${name}` }, [t, name])

  return (
    <AuthLayout>
      <div className="step-in">
        <span className="grid h-11 w-11 place-items-center rounded-2xl bg-teal-50 text-teal-600 dark:bg-teal-500/15 dark:text-teal-300"><FileCheck className="h-5 w-5" /></span>
        <div className="mt-4"><Title sub={t('terms.sub', { hospital: name })}>{t('terms.title')}</Title></div>
        <div className="mt-5"><Note tone="amber" icon={TriangleAlert}>{t('terms.draft')}</Note></div>
        <ul className="mt-5 list-disc space-y-2.5 pl-5 text-sm text-slate-600 dark:text-slate-400">
          {(['data', 'access', 'audit'] as const).map((k) => <li key={k}>{t(`terms.points.${k}`)}</li>)}
        </ul>
        <form ref={form} className="mt-6 space-y-4" noValidate onSubmit={(e) => {
          e.preventDefault()
          void run(async () => {
            await hospital.post('/auth/terms', { version: me.terms })
            signIn({ ...me, terms: '' })
          })
        }}>
          <label className="flex items-start gap-2.5 text-sm font-medium"><input type="checkbox" className="mt-0.5 h-4 w-4 accent-teal-600" checked={ticked} onChange={(e) => setTicked(e.target.checked)} />{t('terms.tick')}</label>
          <ErrorBox>{error}</ErrorBox>
          <Primary busy={busy} disabled={!ticked}>{t('terms.ok')}</Primary>
        </form>
        <p className="mt-4 text-center text-sm"><button type="button" className={LINK} onClick={() => void signOut()}>{t('shell.signOut')}</button></p>
      </div>
    </AuthLayout>
  )
}
