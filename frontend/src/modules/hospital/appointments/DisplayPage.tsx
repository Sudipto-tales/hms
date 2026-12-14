import { useQuery } from '@tanstack/react-query'
import { MonitorX } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useParams } from 'react-router'
import { doorApi } from '../api.ts'
import { pad, useLive, type Display } from './appointments.ts'

const clock = new Intl.DateTimeFormat('en-GB', { timeZone: 'Asia/Kolkata', hour: '2-digit', minute: '2-digit', hourCycle: 'h23' })

/** demo pages-care q-tv, full screen for the lobby TV. No sign-in: the link carries the branch. Tokens only, never names. */
export default function DisplayPage() {
  const { t } = useTranslation()
  const { token = '' } = useParams()
  const q = useQuery({ queryKey: ['display', token], queryFn: () => doorApi.get<Display>(`/display/${encodeURIComponent(token)}`), retry: false })
  useLive(`/display/${encodeURIComponent(token)}/stream`, ['display', token], q.isSuccess)
  const [now, setNow] = useState(() => new Date())
  useEffect(() => { const h = setInterval(() => setNow(new Date()), 15_000); return () => clearInterval(h) }, [])
  useEffect(() => { document.title = `${t('appts.display')} · HMS` }, [t])

  if (q.isError) {
    return (
      <main className="grid min-h-dvh place-items-center bg-slate-950 p-6 text-center text-white">
        <div><MonitorX className="mx-auto mb-4 h-12 w-12 text-slate-500" /><h1 className="text-xl font-bold">{t('appts.displayBad')}</h1><p className="mt-1 text-slate-400">{t('appts.displayBadText')}</p></div>
      </main>
    )
  }
  const d = q.data
  const byDoctor = new Map<string, number[]>()
  for (const w of d?.waiting ?? []) byDoctor.set(w.doctor, [...(byDoctor.get(w.doctor) ?? []), w.token])
  const groups = [...byDoctor]
  return (
    <main className="min-h-dvh bg-slate-950 p-6 text-white sm:p-10">
      <div className="mb-5 flex items-center justify-between">
        <p className="text-lg font-bold sm:text-2xl">{d ? `${d.hospital} · ${d.branch} · ${t('appts.opd')}` : '…'}</p>
        <p className="font-mono text-slate-400 sm:text-xl">{clock.format(now)}</p>
      </div>
      {d && (
        <div className="grid gap-3 sm:grid-cols-2">
          {(d.serving.length ? d.serving : [null]).map((a, i) => (
            <div key={a ? `${a.doctor}-${a.token}` : i} className="rounded-xl bg-violet-600 p-4 sm:p-6">
              <p className="text-xs uppercase tracking-wider text-violet-200">{t('appts.nowServing')}</p>
              <p className="text-4xl font-black sm:text-6xl">{a ? pad(a.token) : '—'}</p>
              <p className="text-sm text-violet-100 sm:text-base">{a ? `${a.doctor} · ${a.specialty}${a.room ? ` · ${a.room}` : ''}` : ''}</p>
            </div>
          ))}
          <div className="rounded-xl bg-slate-800 p-4 sm:col-span-2 sm:p-6">
            <p className="mb-2 text-xs uppercase tracking-wider text-slate-400">{t('appts.next')}</p>
            {/* Tokens count per doctor, so with several doctors each line names its doctor. */}
            {groups.length <= 1
              ? <p className="text-2xl font-bold tracking-wide sm:text-4xl">{d.waiting.map((w) => pad(w.token)).join('  ·  ') || '—'}</p>
              : groups.map(([doc, tokens]) => <p key={doc} className="text-2xl font-bold tracking-wide sm:text-4xl"><span className="mr-3 text-base font-semibold text-slate-400 sm:text-xl">{doc}</span>{tokens.map(pad).join('  ·  ')}</p>)}
          </div>
        </div>
      )}
    </main>
  )
}
