import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Building2, ChevronDown, CircleCheck, CircleHelp, ListChecks, Lock, OctagonAlert, PlayCircle, RotateCw, Siren, TriangleAlert } from 'lucide-react'
import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ApiError } from '../../../lib/api.ts'
import { fmtDateTime } from '../../../lib/date.ts'
import { Button, IconButton } from '../../../ui/Button.tsx'
import { Badge, Note, Tile } from '../../../ui/display.tsx'
import { Page } from '../../../ui/Page.tsx'
import { Failed, Loading, NoAccess } from '../../../ui/states.tsx'
import { Segmented } from '../../../ui/form.tsx'
import { CARD } from '../../../ui/styles.ts'
import { toast } from '../../../ui/toast.ts'
import { platform } from '../api.ts'
import { useCan } from '../session.ts'
import { AlertsTab } from './AlertsTab.tsx'
import { useAlerts } from './alerts.ts'
import { HospitalsTab } from './HospitalsTab.tsx'
import { ST, type Status } from './status.ts'

type Row = { key: string; name: string; threshold: string; severity: string; status: Status; value: string; detail: string; at: string; runbook: string }
type Group = { key: GroupKey; status: Status; counts: Partial<Record<Status, number>>; checks?: Row[] }
type GroupKey = 'core' | 'database' | 'safety' | 'backups' | 'server' | 'providers' | 'hospitals' | 'security'
export type Report = { status: Status; counts: Partial<Record<Status, number>>; lastRun: string; groups: Group[]; full: boolean }

const TEXT: Record<Status, string> = { ok: '', warn: 'text-amber-600', fail: 'text-rose-600', unknown: 'text-slate-500' }
const ICON: Record<Status, string> = { ok: 'text-emerald-500', warn: 'text-amber-500', fail: 'text-rose-500', unknown: 'text-slate-400' }

const key = ['syscheck']
type Tab = 'checks' | 'hospitals' | 'alerts'
const TABS: Tab[] = ['checks', 'hospitals', 'alerts']

export default function SystemPage() {
  const { t } = useTranslation()
  const see = useCan('health:view')
  const full = useCan('system:view')
  const queries = useQueryClient()
  const running = useRef(false)
  const [busy, setBusy] = useState('')
  const [tab, setTab] = useState<Tab>(() => TABS.find((x) => x === new URLSearchParams(window.location.search).get('tab')) ?? 'checks')
  const alerts = useAlerts('open', full)
  const { data, isError, refetch } = useQuery({ queryKey: key, enabled: see, queryFn: () => platform.get<Report>('/syscheck') })
  const crumbs: [string, string?][] = [[t('shell.platform'), '/'], [t('sys.title')]]
  if (!see) return <Page title={t('sys.title')} crumbs={crumbs}><NoAccess /></Page>

  // One run at a time from this page; the server also allows one full run a minute.
  async function run(check = '') {
    if (running.current) return
    running.current = true
    setBusy(check || 'all')
    try {
      const r = await platform.post<Report>('/syscheck/run', check ? { key: check } : {})
      queries.setQueryData(key, r)
      if (!check) toast(t('sys.ran'), r.status === 'ok' ? t('sys.allOk') : t(`sys.overall.${r.status}`, { n: bad(r), count: bad(r) }), r.status === 'ok' ? 'teal' : 'amber')
    } catch (e) {
      toast(e instanceof ApiError ? e.message : t('common.failed'), '', 'rose', TriangleAlert)
    } finally {
      running.current = false
      setBusy('')
    }
  }

  return (
    <Page title={t('sys.title')} sub={t('sys.sub')} crumbs={crumbs}
      actions={full && <Button kind="primary" icon={busy === 'all' ? RotateCw : PlayCircle} size="h-10 px-4" disabled={!!busy} onClick={() => void run()}>{busy === 'all' ? t('sys.running') : t('sys.runAll')}</Button>}>
      {!data ? <div className={CARD}>{isError ? <Failed onRetry={() => void refetch()} /> : <Loading />}</div> : (
        <div className="space-y-5">
          <Banner r={data} />
          <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
            <Tile icon={CircleCheck} tone="emerald" label={t('sys.healthy')} value={data.counts.ok ?? 0} />
            <Tile icon={TriangleAlert} tone="amber" label={t('sys.warnings')} value={data.counts.warn ?? 0} />
            <Tile icon={OctagonAlert} tone="rose" label={t('sys.failing')} value={data.counts.fail ?? 0} />
            <Tile icon={CircleHelp} tone="slate" label={t('sys.unknown')} value={data.counts.unknown ?? 0} />
          </div>
          {!data.full && <Note tone="sky" icon={Lock}>{t('sys.summaryOnly')}</Note>}
          {data.full && <div><Segmented label={t('sys.tabs.label')} value={tab} onChange={setTab} options={[['checks', <><ListChecks className="h-3.5 w-3.5" />{t('sys.tabs.checks')}</>], ['hospitals', <><Building2 className="h-3.5 w-3.5" />{t('sys.tabs.hospitals')}</>], ['alerts', <><Siren className="h-3.5 w-3.5" />{t('sys.tabs.alerts')}</>, alerts.data?.length]]} /></div>}
          {tab === 'hospitals' && data.full ? <HospitalsTab /> : tab === 'alerts' && data.full ? <AlertsTab /> : (
            <div className="grid gap-5 xl:grid-cols-2">
              {data.groups.map((g) => <GroupCard key={g.key} g={g} busy={busy} onRun={full ? (k) => void run(k) : undefined} />)}
            </div>
          )}
        </div>
      )}
    </Page>
  )
}

const bad = (r: Report) => (r.status === 'fail' ? r.counts.fail : r.counts.warn) ?? 0

function Banner({ r }: { r: Report }) {
  const { t } = useTranslation()
  const last = r.lastRun && new Date(r.lastRun).getFullYear() > 1 ? t('sys.lastRun', { at: fmtDateTime(r.lastRun) }) : t('sys.neverRun')
  if (r.status === 'ok' || r.status === 'unknown') return <Note tone={r.status === 'ok' ? 'emerald' : 'sky'} icon={r.status === 'ok' ? CircleCheck : CircleHelp}><b>{r.status === 'ok' ? t('sys.allOk') : t('sys.someUnknown')}</b> · {last}</Note>
  const rose = r.status === 'fail'
  return (
    <div role={rose ? 'alert' : 'status'} className={`flex flex-wrap items-center gap-3 rounded-xl border px-4 py-2.5 text-sm ${rose ? 'border-rose-200 bg-rose-50 text-rose-800 dark:border-rose-500/30 dark:bg-rose-500/10 dark:text-rose-200' : 'border-amber-200 bg-amber-50 text-amber-800 dark:border-amber-500/30 dark:bg-amber-500/10 dark:text-amber-200'}`}>
      <Siren className="h-4 w-4" /><span className="min-w-0 flex-1"><b>{t(`sys.overall.${r.status}`, { n: bad(r), count: bad(r) })}</b> <span className="opacity-70">· {last}</span></span>
    </div>
  )
}

function GroupCard({ g, busy, onRun }: { g: Group; busy: string; onRun?: (key: string) => void }) {
  const { t } = useTranslation()
  const [tone, Icon] = ST[g.status]
  return (
    <section className={CARD} aria-label={t(`sys.groups.${g.key}`)}>
      <div className="flex items-center gap-3 border-b border-slate-100 px-5 py-3.5 dark:border-slate-800">
        <h3 className="flex-1 font-semibold text-slate-900 dark:text-white">{t(`sys.groups.${g.key}`)}</h3>
        <Badge tone={tone} icon={Icon}>{t(`sys.status.${g.status}`)}</Badge>
      </div>
      {g.checks ? (
        <ul className="space-y-1.5 p-4">{g.checks.map((c) => <CheckRow key={c.key} c={c} busy={busy === c.key} onRun={onRun} />)}</ul>
      ) : (
        <p className="px-5 py-4 text-sm text-slate-500">{(['ok', 'warn', 'fail', 'unknown'] as const).filter((s) => g.counts[s]).map((s) => t(`sys.count.${s}`, { n: g.counts[s] })).join(' · ')}</p>
      )}
    </section>
  )
}

function CheckRow({ c, busy, onRun }: { c: Row; busy: boolean; onRun?: (key: string) => void }) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(c.status === 'fail')
  const [, Icon] = ST[c.status]
  const ran = new Date(c.at).getFullYear() > 1
  return (
    <li className="rounded-lg bg-slate-50 text-[13px] dark:bg-slate-800/60">
      <div className="flex items-center gap-2 px-2.5 py-2">
        <Icon className={`h-4 w-4 shrink-0 ${ICON[c.status]}`} aria-label={t(`sys.status.${c.status}`)} />
        <button type="button" className="min-w-0 flex-1 text-left" aria-expanded={open} onClick={() => setOpen(!open)}>
          {c.name}<span className="block text-[11px] text-slate-500">{t('sys.threshold', { v: c.threshold })}{ran && ` · ${fmtDateTime(c.at)}`}</span>
        </button>
        <b className={`max-w-[40%] truncate text-right tabular-nums ${TEXT[c.status]}`} title={c.value}>{c.value}</b>
        {onRun && <IconButton icon={RotateCw} label={t('sys.run', { name: c.name })} disabled={busy} onClick={() => onRun(c.key)} />}
        <ChevronDown className={`h-4 w-4 shrink-0 text-slate-400 transition ${open ? 'rotate-180' : ''}`} aria-hidden />
      </div>
      {open && (
        <div className="space-y-2 border-t border-slate-200/70 px-2.5 py-2.5 dark:border-slate-700/60">
          {c.detail && <p className="text-[12px] text-slate-600 dark:text-slate-300">{c.detail}</p>}
          <History check={c.key} />
          {c.status !== 'ok' && <div><p className="mb-1 text-xs font-semibold uppercase tracking-wider text-slate-500">{t('sys.runbook')}</p><p className="text-[13px] text-slate-600 dark:text-slate-300">{c.runbook}</p></div>}
        </div>
      )}
    </li>
  )
}

type Point = { at: string; status: Status; value: string }
const BARS: Record<Status, string> = { ok: 'bg-emerald-400', warn: 'bg-amber-400', fail: 'bg-rose-500', unknown: 'bg-slate-300 dark:bg-slate-600' }

// The last 24 h, one bar a result (at most the latest 96).
function History({ check }: { check: string }) {
  const { t } = useTranslation()
  const { data, isError } = useQuery({ queryKey: ['syscheck', 'history', check], queryFn: async () => (await platform.get<{ points: Point[] }>(`/syscheck/${check}/history`)).points })
  if (isError) return <p className="text-[11px] text-slate-400">{t('sys.noHistory')}</p>
  if (!data) return <div className="h-6 animate-pulse rounded bg-slate-200/60 dark:bg-slate-700/60" />
  const points = data.slice(-96)
  return (
    <div>
      <p className="mb-1 text-[11px] text-slate-500">{t('sys.last24h')}</p>
      <div className="flex h-6 items-end gap-px" role="img" aria-label={t('sys.historyLabel', { n: points.length, bad: points.filter((p) => p.status !== 'ok').length })}>
        {points.map((p) => <span key={p.at} title={`${fmtDateTime(p.at)} · ${p.value}`} className={`w-1 flex-1 rounded-sm ${BARS[p.status]} ${p.status === 'ok' ? 'h-3' : 'h-6'}`} />)}
      </div>
    </div>
  )
}
