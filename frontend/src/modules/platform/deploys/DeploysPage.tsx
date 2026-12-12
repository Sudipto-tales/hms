import { useQuery } from '@tanstack/react-query'
import { Activity, CircleCheck, Cpu, Database, Globe, Radio, Server, TriangleAlert, type LucideIcon } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'
import { fmtDateTime } from '../../../lib/date.ts'
import { Button } from '../../../ui/Button.tsx'
import { Badge, CardHead, Note, Table } from '../../../ui/display.tsx'
import { Page } from '../../../ui/Page.tsx'
import { Failed, Loading, NoAccess } from '../../../ui/states.tsx'
import { CARD, TONES } from '../../../ui/styles.ts'
import { platform } from '../api.ts'
import { useCan } from '../session.ts'

type Running = { version: string; commit: string; host: string; startedAt: string; by: string } | null
type Release = { version: string; commit: string; env: string; firstAt: string; lastAt: string; by: string; migration: string; starts: number; status: 'live' | 'previous' | 'old' }
type Deploys = { live: { api: Running; worker: Running }; releases: Release[]; env: string; schema: { version: number; dirty: boolean; expected: number; name: string } }

export default function DeploysPage() {
  const { t } = useTranslation()
  const see = useCan('deployment:view')
  const navigate = useNavigate()
  const { data, isError, refetch } = useQuery({ queryKey: ['deployments'], enabled: see, queryFn: () => platform.get<Deploys>('/deployments') })
  const crumbs: [string, string?][] = [[t('shell.platform'), '/'], [t('deploys.title')]]
  if (!see) return <Page title={t('deploys.title')} crumbs={crumbs}><NoAccess /></Page>
  return (
    <Page title={t('deploys.title')} sub={t('deploys.sub')} crumbs={crumbs} actions={<Button icon={Activity} onClick={() => void navigate('/system')}>{t('sys.title')}</Button>}>
      {!data ? <div className={CARD}>{isError ? <Failed onRetry={() => void refetch()} /> : <Loading />}</div> : <Loaded d={data} />}
    </Page>
  )
}

function Loaded({ d }: { d: Deploys }) {
  const { t } = useTranslation()
  const api = d.live.api
  const schemaOk = d.schema.version === d.schema.expected && !d.schema.dirty
  const split = !!api && !!d.live.worker && api.version !== d.live.worker.version
  const svc: [string, LucideIcon, string, string, boolean][] = [
    [t('deploys.api'), Server, api?.version ?? '—', api ? t('deploys.since', { at: fmtDateTime(api.startedAt) }) : t('deploys.notSeen'), !!api],
    [t('deploys.worker'), Cpu, d.live.worker?.version ?? '—', d.live.worker ? t('deploys.since', { at: fmtDateTime(d.live.worker.startedAt) }) : t('deploys.notSeen'), !!d.live.worker && !split],
    [t('deploys.schema'), Database, d.schema.name, schemaOk ? t('deploys.applied') : t('deploys.behind', { have: d.schema.version, want: d.schema.expected }), schemaOk],
  ]
  return (
    <div className="space-y-5">
      {split && <Note tone="amber" icon={TriangleAlert}>{t('deploys.split', { api: api.version, worker: d.live.worker?.version })}</Note>}
      <section className={`${CARD} p-5 lg:max-w-2xl`}>
        <div className="flex items-center gap-3">
          <span className={`grid h-10 w-10 place-items-center rounded-xl ${TONES.emerald}`}><Globe className="h-5 w-5" /></span>
          <div className="flex-1"><p className="font-semibold">{t(`deploys.env.${d.env === 'production' || d.env === 'staging' ? d.env : 'local'}`)}</p><p className="text-xs text-slate-500">{api ? `${fmtDateTime(api.startedAt)} · ${api.by}` : t('deploys.notSeen')}</p></div>
          {api && <Badge tone="emerald" icon={CircleCheck}>{api.version}</Badge>}
        </div>
        <ul className="mt-4 divide-y divide-slate-100 text-sm dark:divide-slate-800">
          {svc.map(([label, Icon, v, s, ok]) => (
            <li key={label} className="flex items-center gap-3 py-2">
              <Icon className="h-4 w-4 text-slate-400" /><span className="w-24 text-slate-500">{label}</span>
              <span className="flex-1 truncate font-mono text-[12.5px]">{v}</span><span className={`text-xs ${ok ? 'text-emerald-600' : 'text-amber-600'}`}>{s}</span>
            </li>
          ))}
        </ul>
      </section>
      <section className={CARD}>
        <CardHead title={t('deploys.releases')} sub={t('deploys.releasesText')} />
        <Table rows={d.releases} rowKey={(r) => `${r.version}-${r.commit}-${r.env}`} minWidth="760px"
          empty={<p className="p-10 text-center text-sm text-slate-500">{t('deploys.none')}</p>}
          columns={[
            { head: t('deploys.version'), cell: (r) => <><span className="font-mono font-semibold">{r.version}</span>{r.commit && <span className="block font-mono text-[11px] text-slate-400">{r.commit.slice(0, 7)}</span>}</> },
            { head: t('deploys.envHead'), cell: (r) => r.env },
            { head: t('deploys.deployed'), cell: (r) => fmtDateTime(r.firstAt) },
            { head: t('deploys.by'), cell: (r) => <span className="text-xs">{r.by}</span> },
            { head: t('deploys.migration'), cell: (r) => <span className="font-mono text-xs text-slate-500">{r.migration}</span> },
            { head: t('deploys.status'), cell: (r) => r.status === 'live' ? <Badge tone="emerald" icon={Radio}>{t('deploys.live')}</Badge> : r.status === 'previous' ? <Badge tone="slate">{t('deploys.previous')}</Badge> : <Badge tone="slate">{t('deploys.old')}</Badge> },
          ]} />
      </section>
    </div>
  )
}
