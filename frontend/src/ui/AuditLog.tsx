import { useInfiniteQuery } from '@tanstack/react-query'
import { CircleX, Download, LoaderCircle, Lock, ScrollText } from 'lucide-react'
import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ApiError, type createApi } from '../lib/api.ts'
import { fmtDateTime } from '../lib/date.ts'
import { Button } from './Button.tsx'
import { Note, Table } from './display.tsx'
import { Empty, Failed, Loading } from './states.tsx'
import { CARD, TONES, initials, type Tone } from './styles.ts'
import { toast } from './toast.ts'

export type AuditRow = { seq: number; at: string; userId: string | null; by: string; action: string; targetType: string; targetId: string; ip: string; details: Record<string, string> }
type AuditPage = { rows: AuditRow[]; next: string; people: { id: string; name: string }[] }
type Api = ReturnType<typeof createApi>

const tone = (a: string): Tone => /failed|rejected|declined|locked|disabled|evicted/.test(a) ? 'rose' : /persona|support|mfa|role|reset|password|exported/.test(a) ? 'amber' : /logout|idle|expired/.test(a) ? 'slate' : 'teal'

// Same as the server's: from and to are dates; "to" includes its day.
function query(f: Filters, before?: string) {
  const q = new URLSearchParams()
  if (f.user) q.set('user', f.user)
  if (f.kind) q.set('action', f.kind)
  if (f.from) q.set('from', f.from)
  if (f.to) q.set('to', f.to)
  if (before) q.set('before', before)
  const s = q.toString()
  return s ? `?${s}` : ''
}

type Filters = { user: string; kind: string; from: string; to: string }

/** One audit log: the platform's or a hospital's. kinds are action prefixes with their labels. */
export function AuditLog({ api, scope, kinds, file, canExport }: { api: Api; scope: string; kinds: [string, string][]; file: string; canExport: boolean }) {
  const { t } = useTranslation()
  const [f, setF] = useState<Filters>({ user: '', kind: '', from: '', to: '' })
  const [exporting, setExporting] = useState(false)
  const running = useRef(false)
  const list = useInfiniteQuery({
    queryKey: ['audit', scope, f],
    queryFn: ({ pageParam }) => api.get<AuditPage>(`/audit${query(f, pageParam || undefined)}`),
    initialPageParam: '',
    getNextPageParam: (last) => last.next || undefined,
    retry: (n, e) => !(e instanceof ApiError && e.status === 422) && n < 2,
  })
  const set = (k: keyof Filters) => (e: { target: { value: string } }) => setF((old) => ({ ...old, [k]: e.target.value }))
  const rows = list.data?.pages.flatMap((p) => p.rows) ?? []
  const people = list.data?.pages[0]?.people ?? []
  const bad = list.error instanceof ApiError && list.error.status === 422 ? list.error : null

  async function download() {
    if (running.current) return
    running.current = true
    setExporting(true)
    try {
      const blob = await api.file(`/audit.csv${query(f)}`)
      const a = document.createElement('a')
      a.href = URL.createObjectURL(blob)
      a.download = file
      a.click()
      URL.revokeObjectURL(a.href)
      toast(t('audit.exported'), t('audit.exportedText'), 'teal', Download)
    } catch (e) {
      if (!(e instanceof ApiError && e.code === 'cancelled')) toast(t('audit.exportFailed'), e instanceof ApiError ? e.message : t('common.serverError'), 'rose', CircleX)
    } finally {
      running.current = false
      setExporting(false)
    }
  }

  return (
    <div className="space-y-5">
      <Note tone="sky" icon={Lock}>{t('audit.appendOnly')}</Note>
      <div className={CARD}>
        <div className="flex flex-wrap items-center gap-2 border-b border-slate-100 px-4 py-3 dark:border-slate-800">
          <select className="adm-select" value={f.user} onChange={set('user')} aria-label={t('audit.person')}>
            <option value="">{t('audit.everyone')}</option>
            {people.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
          </select>
          <select className="adm-select" value={f.kind} onChange={set('kind')} aria-label={t('audit.kind')}>
            <option value="">{t('audit.allEvents')}</option>
            {kinds.map(([k, label]) => <option key={k} value={k}>{label}</option>)}
          </select>
          <input type="date" className="adm-select" value={f.from} max={f.to || undefined} onChange={set('from')} aria-label={t('audit.from')} />
          <input type="date" className="adm-select" value={f.to} min={f.from || undefined} onChange={set('to')} aria-label={t('audit.to')} />
          <span className="flex-1" />
          {canExport && <Button icon={exporting ? LoaderCircle : Download} disabled={exporting} onClick={() => void download()}>{t('audit.export')}</Button>}
        </div>
        {bad ? <div className="p-5"><Note tone="rose" icon={CircleX}>{Object.values(bad.fields)[0] ?? bad.message}</Note></div>
          : list.isError && !list.data ? <Failed onRetry={() => void list.refetch()} />
          : !list.data ? <Loading />
          : (
            <>
              <Table minWidth="900px" rowKey={(r) => `${r.at}-${r.seq}`} rows={rows} rowClass={() => 'hover:bg-slate-50 dark:hover:bg-slate-800/40'} empty={<Empty icon={ScrollText} title={t('audit.none')} />} columns={[
                { head: t('audit.when'), cell: (r) => <><span className="whitespace-nowrap text-xs">{fmtDateTime(r.at)}</span><span className="block font-mono text-[11px] text-slate-400">#{r.seq}</span></> },
                { head: t('audit.user'), cell: (r) => (
                  <div className="flex items-center gap-3"><span className={`grid h-8 w-8 shrink-0 place-items-center rounded-full text-[11px] font-bold ${TONES[r.by ? 'slate' : 'sky']}`}>{initials(r.by || t('audit.system'))}</span><div className="min-w-0"><p className="truncate font-medium text-slate-900 dark:text-white">{r.by || t('audit.system')}</p></div></div>
                ) },
                { head: t('audit.action'), cell: (r) => <span className={`inline-flex items-center gap-1.5 rounded-md px-1.5 py-0.5 font-mono text-[11px] ${TONES[tone(r.action)]}`}>{r.action}</span> },
                { head: t('audit.details'), className: 'max-w-[340px]', cell: (r) => (
                  <span className="text-xs text-slate-600 dark:text-slate-300">{[r.targetType && `${r.targetType} ${r.targetId.slice(0, 8)}`, ...Object.entries(r.details ?? {}).map(([k, v]) => `${k}: ${v}`)].filter(Boolean).join(' · ')}</span>
                ) },
                { head: t('audit.ip'), cell: (r) => <span className="block font-mono text-[11px] text-slate-400">{r.ip || '—'}</span> },
              ]} />
              <div className="flex flex-wrap items-center gap-3 border-t border-slate-100 px-5 py-3 text-xs text-slate-500 dark:border-slate-800">
                <span className="flex-1">{t('audit.count', { n: rows.length })}</span>
                {list.hasNextPage && <Button size="h-8 px-3" icon={list.isFetchingNextPage ? LoaderCircle : undefined} disabled={list.isFetchingNextPage} onClick={() => void list.fetchNextPage()}>{t('audit.more')}</Button>}
              </div>
            </>
          )}
      </div>
    </div>
  )
}
