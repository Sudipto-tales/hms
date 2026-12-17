import { lazy } from 'react'
import { BrowserRouter, Route, Routes } from 'react-router'
import { SessionProvider } from '../../lib/SessionProvider.tsx'
import { NotFound } from '../../ui/NotFound.tsx'
import { portal } from './portal.ts'
import { RequirePatient } from './PortalShell.tsx'
import { SignIn } from './SignIn.tsx'

const HomePage = lazy(() => import('./HomePage.tsx'))
const VisitsPage = lazy(() => import('./VisitsPage.tsx'))
const RxPage = lazy(() => import('./RxPage.tsx'))
const CardPage = lazy(() => import('./CardPage.tsx'))
const ReportsPage = lazy(() => import('./ReportsPage.tsx'))
const BillsPage = lazy(() => import('./BillsPage.tsx'))

/** The patient's own app, under /portal: its session is not a staff session. */
export default function PortalApp() {
  return (
    <BrowserRouter basename="/portal">
      <SessionProvider api={portal} idleMinutes={30}>
        <Routes>
          <Route path="/login" element={<SignIn />} />
          <Route element={<RequirePatient />}>
            <Route path="/" element={<HomePage />} />
            <Route path="/appointments" element={<VisitsPage />} />
            <Route path="/prescriptions" element={<RxPage />} />
            <Route path="/card" element={<CardPage />} />
            <Route path="/reports" element={<ReportsPage />} />
            <Route path="/bills" element={<BillsPage />} />
            <Route path="*" element={<NotFound />} />
          </Route>
        </Routes>
      </SessionProvider>
    </BrowserRouter>
  )
}
