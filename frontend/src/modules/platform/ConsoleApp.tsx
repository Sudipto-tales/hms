import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { lazy, useState } from 'react'
import { BrowserRouter, Route, Routes } from 'react-router'
import { Toasts } from '../../ui/Toasts.tsx'
import { InvitePage } from './auth/InvitePage.tsx'
import { LoginPage } from './auth/LoginPage.tsx'
import { RequireSession } from './ConsoleShell.tsx'
import { NotFound } from './NotFound.tsx'
import { SessionProvider } from './SessionProvider.tsx'

const DashboardPage = lazy(() => import('./DashboardPage.tsx'))
const PlansPage = lazy(() => import('./plans/PlansPage.tsx'))
const TenantModulesPage = lazy(() => import('./tenants/TenantModulesPage.tsx'))
const TenantsPage = lazy(() => import('./tenants/TenantsPage.tsx'))
// Left out of the live build.
const KitPage = import.meta.env.DEV ? lazy(() => import('./KitPage.tsx')) : null

export default function ConsoleApp() {
  const [queries] = useState(() => new QueryClient({ defaultOptions: { queries: { retry: false } } }))
  return (
    <QueryClientProvider client={queries}>
      <BrowserRouter>
        <SessionProvider>
          <Routes>
            <Route path="/login" element={<LoginPage />} />
            <Route path="/invite" element={<InvitePage />} />
            <Route element={<RequireSession />}>
              <Route path="/" element={<DashboardPage />} />
              <Route path="/tenants" element={<TenantsPage />} />
              <Route path="/tenants/:id/modules" element={<TenantModulesPage />} />
              <Route path="/plans" element={<PlansPage />} />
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
