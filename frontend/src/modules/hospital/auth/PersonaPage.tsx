import { LoaderCircle, VenetianMask } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'
import { ApiError } from '../../../lib/api.ts'
import { doorApi } from '../api.ts'
import { useSession, type Me } from '../session.ts'
import { AuthLayout } from './AuthLayout.tsx'
import { Primary, Title } from './parts.tsx'

/** Opened by the HMS Console: trades the one-time code after "#" for a support session. */
export function PersonaPage() {
  const { t } = useTranslation()
  const { signIn } = useSession()
  const navigate = useNavigate()
  const [code] = useState(() => window.location.hash.slice(1))
  const [problem, setProblem] = useState(() => (code ? '' : t('persona.noCode')))
  const begun = useRef(false)

  useEffect(() => {
    if (begun.current || !code) return
    begun.current = true
    // Out of the address bar and history at once: the code works only once anyway.
    window.history.replaceState(null, '', window.location.pathname)
    doorApi.post<{ me: Me }>('/persona/redeem', { code }).then(({ me }) => {
      signIn(me)
      void navigate('/', { replace: true })
    }, (e: unknown) => setProblem(e instanceof ApiError ? e.message : t('common.serverError')))
  }, [code, t, signIn, navigate])

  return (
    <AuthLayout>
      <div className="step-in text-center">
        <span className="mx-auto grid h-16 w-16 place-items-center rounded-full bg-violet-50 text-violet-600 dark:bg-violet-500/15 dark:text-violet-300"><VenetianMask className="h-7 w-7" /></span>
        <div className="mt-5">
          <Title sub={problem || undefined}>{problem ? t('persona.failed') : t('persona.opening')}</Title>
        </div>
        {!problem && <LoaderCircle className="mx-auto mt-5 h-6 w-6 animate-spin text-slate-400" aria-label={t('common.loading')} />}
        {problem && <Primary type="button" className="mt-6" onClick={() => void navigate('/login')}>{t('invite.toSignIn')}</Primary>}
      </div>
    </AuthLayout>
  )
}
