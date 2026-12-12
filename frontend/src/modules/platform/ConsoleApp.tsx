import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { lazy, useState } from 'react'
import { BrowserRouter, Route, Routes } from 'react-router'
import { SessionProvider } from '../../lib/SessionProvider.tsx'
import { NotFound } from '../../ui/NotFound.tsx'
import { Toasts } from '../../ui/Toasts.tsx'
import { platform } from './api.ts'
import { InvitePage } from './auth/InvitePage.tsx'
import { LoginPage } from './auth/LoginPage.tsx'
import { RequireSession } from './ConsoleShell.tsx'

const DashboardPage = lazy(() => import('./DashboardPage.tsx'))
const AccessPage = lazy(() => import('./access/AccessPage.tsx'))
const TeamPage = lazy(() => import('./team/TeamPage.tsx'))
const AuditPage = lazy(() => import('./audit/AuditPage.tsx'))
const SystemPage = lazy(() => import('./system/SystemPage.tsx'))
const DeploysPage = lazy(() => import('./deploys/DeploysPage.tsx'))
const PlansPage = lazy(() => import('./plans/PlansPage.tsx'))
const AccountsPage = lazy(() => import('./billing/AccountsPage.tsx'))
const PaymentsPage = lazy(() => import('./billing/PaymentsPage.tsx'))
const SettingsPage = lazy(() => import('./billing/SettingsPage.tsx'))
const SubscriptionsPage = lazy(() => import('./billing/SubscriptionsPage.tsx'))
const NewTenantPage = lazy(() => import('./tenants/NewTenantPage.tsx'))
const TenantPage = lazy(() => import('./tenants/TenantPage.tsx'))
const TenantsPage = lazy(() => import('./tenants/TenantsPage.tsx'))
// Left out of the live build.
const KitPage = import.meta.env.DEV ? lazy(() => import('./KitPage.tsx')) : null

export default function ConsoleApp() {
  const [queries] = useState(() => new QueryClient({ defaultOptions: { queries: { retry: false } } }))
  return (
    <QueryClientProvider client={queries}>
      <BrowserRouter>
        <SessionProvider api={platform} idleMinutes={15}>
          <Routes>
            <Route path="/login" element={<LoginPage />} />
            <Route path="/invite" element={<InvitePage />} />
            <Route element={<RequireSession />}>
              <Route path="/" element={<DashboardPage />} />
              <Route path="/tenants" element={<TenantsPage />} />
              <Route path="/tenants/new" element={<NewTenantPage />} />
              <Route path="/tenants/:id/:tab?" element={<TenantPage />} />
              <Route path="/plans" element={<PlansPage />} />
              <Route path="/subscriptions" element={<SubscriptionsPage />} />
              <Route path="/payments" element={<PaymentsPage />} />
              <Route path="/accounts" element={<AccountsPage />} />
              <Route path="/settings" element={<SettingsPage />} />
              <Route path="/requests" element={<AccessPage />} />
              <Route path="/team" element={<TeamPage />} />
              <Route path="/audit" element={<AuditPage />} />
              <Route path="/system" element={<SystemPage />} />
              <Route path="/deployments" element={<DeploysPage />} />
              {KitPage && <Route path="/kit" element={<KitPage />} />}
              <Route path="*" element={<NotFound />} />
            </Route>
          </Routes>
        </SessionProvider>
      </BrowserRouter>
      <Toasts />
    </QueryClientProvider>
  )
}
