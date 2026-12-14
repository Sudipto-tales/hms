import { useQuery } from '@tanstack/react-query'
import { Printer } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ApiError } from '../../../lib/api.ts'
import { printSheet } from '../../../lib/print.ts'
import { Button } from '../../../ui/Button.tsx'
import { Loading } from '../../../ui/states.tsx'
import { doorApi } from '../api.ts'
import { tokenOf } from '../lab/lab.ts'
import { SheetView } from './dialogs.tsx'
import type { Sheet } from './rad.ts'

/** No demo screen: what the patient's imaging report link opens, without sign-in. Text only. */
export default function ImagingPage() {
  const { t } = useTranslation()
  const [token] = useState(() => tokenOf(window.location.hash))
  const sheet = useRef<HTMLDivElement>(null)
  const q = useQuery({ queryKey: ['public-imaging', token], enabled: !!token, retry: false, queryFn: () => doorApi.post<Sheet>('/radiology/report', { token }) })
  useEffect(() => { document.title = t('rad.reportTitle') }, [t])
  const stage = 'flex min-h-dvh flex-col items-center px-4 py-6'
  if (!token || q.isError) {
    return (
      <main className={`${stage} justify-center`}>
        <div className="max-w-[380px] rounded-[18px] border border-slate-200 bg-white px-6 py-7 text-center dark:border-slate-800 dark:bg-slate-900" role="alert">
          <h1 className="mb-1.5 text-lg font-bold">{t('lab.linkBad')}</h1>
          <p className="text-sm text-slate-500">{q.error instanceof ApiError && q.error.code === 'not_found' ? q.error.message : t('lab.linkBadText')}</p>
        </div>
      </main>
    )
  }
  if (!q.data) return <main className={`${stage} justify-center`}><Loading /></main>
  return (
    <main className={stage}>
      <div className="mb-3 flex w-full max-w-[800px] justify-end print:hidden"><Button icon={Printer} onClick={() => printSheet(sheet.current, 'A4')}>{t('lab.print')}</Button></div>
      <div ref={sheet} className="w-full max-w-[800px] overflow-x-auto rounded-xl shadow-card ring-1 ring-slate-200 dark:ring-slate-700"><SheetView s={q.data} /></div>
    </main>
  )
}
