import { lazy, Suspense } from 'react'
import { subdomain } from './lib/host.ts'
import { ErrorBoundary } from './ui/ErrorBoundary.tsx'
import { Loading } from './ui/states.tsx'

const ConsoleApp = lazy(() => import('./modules/platform/ConsoleApp.tsx'))
const HospitalApp = lazy(() => import('./modules/hospital/HospitalApp.tsx'))
const LocalStatus = lazy(() => import('./LocalStatus.tsx'))

const sub = subdomain(window.location.hostname, import.meta.env.VITE_BASE_DOMAIN || undefined)

export function App() {
  return (
    <ErrorBoundary>
      <Suspense fallback={<Loading />}>{sub === 'admin' ? <ConsoleApp /> : sub ? <HospitalApp /> : <LocalStatus />}</Suspense>
    </ErrorBoundary>
  )
}
