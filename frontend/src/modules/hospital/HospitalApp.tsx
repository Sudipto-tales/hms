import { QueryClient, QueryClientProvider, useQuery } from '@tanstack/react-query'
import { Compass, Lock } from 'lucide-react'
import { lazy, useEffect, useLayoutEffect, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { BrowserRouter, Route, Routes } from 'react-router'
import { ApiError } from '../../lib/api.ts'
import { SessionProvider } from '../../lib/SessionProvider.tsx'
import { applyTheme } from '../../lib/theme.ts'
import { Card } from '../../ui/display.tsx'
import { NotFound } from '../../ui/NotFound.tsx'
import { Empty, Failed, Loading } from '../../ui/states.tsx'
import { Toasts } from '../../ui/Toasts.tsx'
import { doorApi, hospital } from './api.ts'
import { InvitePage } from './auth/InvitePage.tsx'
import { LoginPage } from './auth/LoginPage.tsx'
import { VerifyPage } from './auth/VerifyPage.tsx'
import { ForgotPage } from './auth/ForgotPage.tsx'
import { PersonaPage } from './auth/PersonaPage.tsx'
import { RequireSession } from './HospitalShell.tsx'
import { HospitalContext, type Hospital } from './session.ts'

const HomePage = lazy(() => import('./HomePage.tsx'))
const SubscriptionPage = lazy(() => import('./subscription/SubscriptionPage.tsx'))
const SupportAccessPage = lazy(() => import('./account/SupportAccessPage.tsx'))
const AuditPage = lazy(() => import('./audit/AuditPage.tsx'))
const SettingsPage = lazy(() => import('./settings/SettingsPage.tsx'))
const DepartmentsPage = lazy(() => import('./settings/DepartmentsPage.tsx'))
const AccountPage = lazy(() => import('./settings/AccountPage.tsx'))
const StaffPage = lazy(() => import('./staff/StaffPage.tsx'))
const RolesPage = lazy(() => import('./staff/RolesPage.tsx'))

export default function HospitalApp() {
  const [queries] = useState(() => new QueryClient({ defaultOptions: { queries: { retry: false } } }))
  // Its own client: signing out empties the other one, and the hospital must stay.
  const [door] = useState(() => new QueryClient({ defaultOptions: { queries: { retry: false } } }))
  return (
    <QueryClientProvider client={door}>
      <Door>
        <QueryClientProvider client={queries}>
          <BrowserRouter>
            <SessionProvider api={hospital} idleMinutes={30}>
              <Routes>
                <Route path="/login" element={<LoginPage />} />
                <Route path="/invite" element={<InvitePage />} />
                <Route path="/verify" element={<VerifyPage />} />
                <Route path="/forgot" element={<ForgotPage />} />
                <Route path="/persona" element={<PersonaPage />} />
                <Route element={<RequireSession />}>
                  <Route path="/" element={<HomePage />} />
                  <Route path="/subscription" element={<SubscriptionPage />} />
                  <Route path="/support-access" element={<SupportAccessPage />} />
                  <Route path="/audit" element={<AuditPage />} />
                  <Route path="/settings" element={<SettingsPage />} />
                  <Route path="/departments" element={<DepartmentsPage />} />
                  <Route path="/account" element={<AccountPage />} />
                  <Route path="/staff" element={<StaffPage />} />
                  <Route path="/roles" element={<RolesPage />} />
                  <Route path="*" element={<NotFound />} />
                </Route>
              </Routes>
            </SessionProvider>
          </BrowserRouter>
          <Toasts />
        </QueryClientProvider>
      </Door>
    </QueryClientProvider>
  )
}

/** Opens only for a hospital that exists and is switched on. */
function Door({ children }: { children: ReactNode }) {
  const { t } = useTranslation()
  // Asked again regularly, so a page left open notices the hospital being switched off or on.
  const { data, error, refetch } = useQuery({ queryKey: ['tenant'], queryFn: () => doorApi.get<Hospital>('/tenant'), refetchInterval: 10_000 })
  const code = error instanceof ApiError ? error.code : ''
  const title = code === 'hospital_not_found' ? t('hospital.notFound') : code === 'hospital_suspended' ? t('hospital.suspended') : ''

  // Every other page sets its own.
  useEffect(() => { if (title) document.title = `${title} · HMS` }, [title])

  const look = JSON.stringify(data?.theme ?? null)
  // Before the first paint, or the standard colors would flash.
  useLayoutEffect(() => applyTheme(JSON.parse(look)), [look])

  if (code === 'hospital_not_found') return <Centre><Empty icon={Compass} title={t('hospital.notFound')} text={t('hospital.notFoundText', { host: window.location.hostname })} /></Centre>
  if (code === 'hospital_suspended') return <Centre><Empty icon={Lock} tone="amber" title={t('hospital.suspended')} text={t('hospital.suspendedText')} /></Centre>
  if (data) return <HospitalContext value={data}>{children}</HospitalContext>
  if (error) return <Centre><Failed onRetry={() => void refetch()} /></Centre>
  return <Loading />
}

function Centre({ children }: { children: ReactNode }) {
  return <main className="grid min-h-screen place-items-center p-6"><Card className="w-full max-w-md">{children}</Card></main>
}
