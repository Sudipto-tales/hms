import { useQuery } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'
import { hospital } from '../api.ts'
import { decodeCard } from './card.ts'
import { HealthCard } from './HealthCard.tsx'

/** demo card.html: what a phone opens after scanning the QR. No sign-in; staff signed in here can open the record. */
export default function CardPage() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const [hash] = useState(() => window.location.hash)
  const [shared, setShared] = useState(false)
  const found = decodeCard(hash)
  const staff = useQuery({
    queryKey: ['card', found?.token], enabled: !!found?.token, retry: false,
    queryFn: () => hospital.get<{ id: string }>(`/patients/by-card?t=${encodeURIComponent(found!.token)}`),
  })
  const name = found?.card.n
  useEffect(() => { if (name) document.title = t('card.pageTitle', { name }) }, [name, t])
  const stage = 'flex min-h-dvh flex-col items-center justify-center px-4 py-6'
  if (!found) {
    return (
      <main className={stage}>
        <div className="max-w-[360px] rounded-[18px] border border-slate-200 bg-white px-6 py-7 text-center dark:border-slate-800 dark:bg-slate-900">
          <h1 className="mb-1.5 text-lg font-bold">{t('card.notFound')}</h1><p className="text-sm text-slate-500">{t('card.notFoundText')}</p>
        </div>
      </main>
    )
  }
  const share = async () => {
    try {
      if (navigator.share) return await navigator.share({ title: document.title, url: window.location.href })
      await navigator.clipboard.writeText(window.location.href)
      setShared(true)
    } catch { /* the person closed the share sheet */ }
  }
  return (
    <main className={stage} style={{ background: 'radial-gradient(120% 70% at 50% 0%, rgba(13,148,136,.18), transparent 60%)' }}>
      <div className="fade-in flex w-full max-w-[420px] flex-col items-center gap-[18px]">
        <div className="print-area flex w-full justify-center"><HealthCard d={found.card} link={window.location.href} width="min(100%, 400px)" /></div>
        <p className="flex items-center gap-1.5 text-[13px] text-slate-500">{t('card.tapHint')}</p>
        <div className="flex flex-wrap justify-center gap-2">
          {staff.data && <button type="button" className="h-10 rounded-xl border border-teal-700 bg-teal-700 px-4 text-sm font-semibold text-white" onClick={() => navigate(`/patients?open=${staff.data.id}`)}>{t('card.openRecord')}</button>}
          <button type="button" className="h-10 rounded-xl border border-teal-700 bg-teal-700 px-4 text-sm font-semibold text-white" onClick={() => void share()}>{t(shared ? 'card.copied' : 'card.share')}</button>
          <button type="button" className="h-10 rounded-xl border border-slate-200 bg-white px-4 text-sm font-semibold dark:border-slate-800 dark:bg-slate-900" onClick={() => window.print()}>{t('card.print')}</button>
        </div>
        <p className="max-w-[380px] text-center text-xs leading-normal text-slate-500">{t('card.note')}</p>
      </div>
    </main>
  )
}
