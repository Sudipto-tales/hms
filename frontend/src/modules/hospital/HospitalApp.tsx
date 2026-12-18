import { QueryClient, QueryClientProvider, useQuery } from '@tanstack/react-query'
import { Compass, Lock } from 'lucide-react'
import { lazy, Suspense, useEffect, useLayoutEffect, useState, type ReactNode } from 'react'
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
const DoctorsPage = lazy(() => import('./doctors/DoctorsPage.tsx'))
const SchedulesPage = lazy(() => import('./doctors/SchedulesPage.tsx'))
const BedsPage = lazy(() => import('./beds/BedsPage.tsx'))
const PatientsPage = lazy(() => import('./patients/PatientsPage.tsx'))
const RegisterPage = lazy(() => import('./patients/RegisterPage.tsx'))
const CardPage = lazy(() => import('./patients/CardPage.tsx'))
const WardsPage = lazy(() => import('./beds/WardsPage.tsx'))
const CalendarPage = lazy(() => import('./appointments/CalendarPage.tsx'))
const QueuePage = lazy(() => import('./appointments/QueuePage.tsx'))
const ConsultPage = lazy(() => import('./consult/ConsultPage.tsx'))
const PrescriptionsPage = lazy(() => import('./prescriptions/PrescriptionsPage.tsx'))
const AnalyticsPage = lazy(() => import('./reports/AnalyticsPage.tsx'))
const BillingPage = lazy(() => import('./billing/BillingPage.tsx'))
const BuilderPage = lazy(() => import('./billing/BuilderPage.tsx'))
const LinksPage = lazy(() => import('./billing/OnlinePages.tsx').then((m) => ({ default: m.LinksPage })))
const SheetPage = lazy(() => import('./billing/OnlinePages.tsx').then((m) => ({ default: m.SheetPage })))
const GatewaysPage = lazy(() => import('./billing/OnlinePages.tsx').then((m) => ({ default: m.GatewaysPage })))
const ItemsPage = lazy(() => import('./items/ItemsPage.tsx'))
const StockPage = lazy(() => import('./stock/StockPage.tsx'))
const PurchasePage = lazy(() => import('./stock/PurchasePage.tsx'))
const SuppliersPage = lazy(() => import('./stock/SuppliersPage.tsx'))
const PlacesPage = lazy(() => import('./stock/PlacesPage.tsx'))
const PosPage = lazy(() => import('./pharmacy/PosPage.tsx'))
const RxQueuePage = lazy(() => import('./pharmacy/QueuePage.tsx'))
const PharmSalesPage = lazy(() => import('./pharmacy/SalesPage.tsx'))
const PharmaciesPage = lazy(() => import('./pharmacy/PharmaciesPage.tsx'))
const AttendancePage = lazy(() => import('./hr/AttendancePage.tsx'))
const LeavePage = lazy(() => import('./hr/LeavePage.tsx'))
const ShiftsPage = lazy(() => import('./hr/ShiftsPage.tsx'))
const MyAttendancePage = lazy(() => import('./hr/MyAttendancePage.tsx'))
const MyLeavePage = lazy(() => import('./hr/MyLeavePage.tsx'))
const PayrollPage = lazy(() => import('./payroll/PayrollPage.tsx'))
const SalariesPage = lazy(() => import('./payroll/SalariesPage.tsx'))
const RatesPage = lazy(() => import('./payroll/RatesPage.tsx'))
const MyPayslipsPage = lazy(() => import('./payroll/MyPayslipsPage.tsx'))
const DepartmentPage = lazy(() => import('./department/DepartmentPage.tsx'))
const EmergencyPage = lazy(() => import('./emergency/EmergencyPage.tsx'))
const LabPage = lazy(() => import('./lab/LabPage.tsx'))
const LabTestsPage = lazy(() => import('./lab/TestsPage.tsx'))
const LabReportPage = lazy(() => import('./lab/ReportPage.tsx'))
const RadiologyPage = lazy(() => import('./radiology/RadiologyPage.tsx'))
const ImagingPage = lazy(() => import('./radiology/ImagingPage.tsx'))
const PortalRequestsPage = lazy(() => import('./patients/PortalRequestsPage.tsx'))
const PortalApp = lazy(() => import('../portal/PortalApp.tsx'))
const DisplayPage = lazy(() => import('./appointments/DisplayPage.tsx'))

/** Patients and staff never share a session, so the portal is an app of its own at /portal. */
const isPortal = () => /^\/portal(\/|$)/.test(window.location.pathname)

export default function HospitalApp() {
  const [portal] = useState(isPortal)
  const [queries] = useState(() => new QueryClient({ defaultOptions: { queries: { retry: false } } }))
  // Its own client: signing out empties the other one, and the hospital must stay.
  const [door] = useState(() => new QueryClient({ defaultOptions: { queries: { retry: false } } }))
  return (
    <QueryClientProvider client={door}>
      <Door>
        <QueryClientProvider client={queries}>
          {portal ? <Suspense fallback={<Loading />}><PortalApp /></Suspense> : <BrowserRouter>
            <SessionProvider api={hospital} idleMinutes={30}>
              <Routes>
                <Route path="/login" element={<LoginPage />} />
                <Route path="/invite" element={<InvitePage />} />
                <Route path="/verify" element={<VerifyPage />} />
                <Route path="/forgot" element={<ForgotPage />} />
                <Route path="/persona" element={<PersonaPage />} />
                <Route path="/card" element={<CardPage />} />
                <Route path="/report" element={<LabReportPage />} />
                <Route path="/imaging" element={<ImagingPage />} />
                <Route path="/display/:token" element={<DisplayPage />} />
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
                  <Route path="/doctors" element={<DoctorsPage />} />
                  <Route path="/doctors/schedules" element={<SchedulesPage />} />
                  <Route path="/patients" element={<PatientsPage />} />
                  <Route path="/appointments" element={<CalendarPage />} />
                  <Route path="/appointments/queue" element={<QueuePage />} />
                  <Route path="/patient-portal" element={<PortalRequestsPage />} />
                  <Route path="/patients/new" element={<RegisterPage />} />
                  <Route path="/patients/:id/edit" element={<RegisterPage />} />
                  <Route path="/consult" element={<ConsultPage />} />
                  <Route path="/prescriptions" element={<PrescriptionsPage />} />
                  <Route path="/analytics" element={<AnalyticsPage />} />
                  <Route path="/billing" element={<BillingPage />} />
                  <Route path="/billing/patient/:id" element={<BuilderPage />} />
                  <Route path="/payments/links" element={<LinksPage />} />
                  <Route path="/payments/sheet" element={<SheetPage />} />
                  <Route path="/payments/gateways" element={<GatewaysPage />} />
                  <Route path="/items" element={<ItemsPage />} />
                  <Route path="/stock" element={<StockPage />} />
                  <Route path="/stock/places" element={<PlacesPage />} />
                  <Route path="/pharmacy" element={<PosPage />} />
                  <Route path="/pharmacy/queue" element={<RxQueuePage />} />
                  <Route path="/pharmacy/sales" element={<PharmSalesPage />} />
                  <Route path="/pharmacies" element={<PharmaciesPage />} />
                  <Route path="/attendance" element={<AttendancePage />} />
                  <Route path="/leave" element={<LeavePage />} />
                  <Route path="/shifts" element={<ShiftsPage />} />
                  <Route path="/me/attendance" element={<MyAttendancePage />} />
                  <Route path="/me/leave" element={<MyLeavePage />} />
                  <Route path="/payroll" element={<PayrollPage />} />
                  <Route path="/payroll/settings" element={<RatesPage />} />
                  <Route path="/salaries" element={<SalariesPage />} />
                  <Route path="/me/payslips" element={<MyPayslipsPage />} />
                  <Route path="/department" element={<DepartmentPage />} />
                  <Route path="/emergency" element={<EmergencyPage />} />
                  <Route path="/purchase" element={<PurchasePage />} />
                  <Route path="/suppliers" element={<SuppliersPage />} />
                  <Route path="/lab" element={<LabPage />} />
                  <Route path="/lab/tests" element={<LabTestsPage />} />
                  <Route path="/radiology" element={<RadiologyPage />} />
                  <Route path="/beds" element={<BedsPage />} />
                  <Route path="/beds/setup" element={<WardsPage />} />
                  <Route path="*" element={<NotFound />} />
                </Route>
              </Routes>
            </SessionProvider>
          </BrowserRouter>}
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
