import { QueryClient, QueryClientProvider, useQuery } from '@tanstack/react-query'
import { Compass, Hospital, Lock } from 'lucide-react'
import { useEffect, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { ApiError } from '../../lib/api.ts'
import { Card } from '../../ui/display.tsx'
import { Empty, Failed, Loading } from '../../ui/states.tsx'
import { hospital } from './api.ts'

type Info = { name: string; slug: string; status: string }

export default function HospitalApp() {
  const [queries] = useState(() => new QueryClient({ defaultOptions: { queries: { retry: false } } }))
  return <QueryClientProvider client={queries}><Door /></QueryClientProvider>
}

/** Stands where the sign-in page comes in step 04a. */
function Door() {
  const { t } = useTranslation()
  // Asked again regularly, so a page left open notices the hospital being switched off or on.
  const { data, error, refetch } = useQuery({ queryKey: ['tenant'], queryFn: () => hospital.get<Info>('/tenant'), refetchInterval: 10_000 })
  const code = error instanceof ApiError ? error.code : ''
  const title = code === 'hospital_not_found' ? t('hospital.notFound') : code === 'hospital_suspended' ? t('hospital.suspended') : data?.name

  useEffect(() => { document.title = title ? `${title} · HMS` : 'HMS' }, [title])

  if (code === 'hospital_not_found') return <Centre><Empty icon={Compass} title={t('hospital.notFound')} text={t('hospital.notFoundText', { host: window.location.hostname })} /></Centre>
  if (code === 'hospital_suspended') return <Centre><Empty icon={Lock} tone="amber" title={t('hospital.suspended')} text={t('hospital.suspendedText')} /></Centre>
  if (data) return <Centre><Empty icon={Hospital} tone="teal" title={data.name} text={t('hospital.soon')} /></Centre>
  if (error) return <Centre><Failed onRetry={() => void refetch()} /></Centre>
  return <Loading />
}

function Centre({ children }: { children: ReactNode }) {
  return <main className="grid min-h-screen place-items-center p-6"><Card className="w-full max-w-md">{children}</Card></main>
}
