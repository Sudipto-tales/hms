import { useQuery } from '@tanstack/react-query'
import { PartyPopper } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { Badge, Table } from '../../../ui/display.tsx'
import { Segmented } from '../../../ui/form.tsx'
import { Failed, Loading } from '../../../ui/states.tsx'
import { CARD } from '../../../ui/styles.ts'
import { platform } from '../api.ts'
import { ST, type Status } from './status.ts'

type Hospital = { id: string; name: string; slug: string; status: Status; problems: { key: string; status: Status; text: string }[] }

export function HospitalsTab() {
  const { t } = useTranslation()
  const [show, setShow] = useState<'problems' | 'all'>('problems')
  const { data, isError, refetch } = useQuery({ queryKey: ['syscheck', 'tenants'], queryFn: async () => (await platform.get<{ hospitals: Hospital[] }>('/syscheck/tenants')).hospitals })
  if (!data) return <div className={CARD}>{isError ? <Failed onRetry={() => void refetch()} /> : <Loading />}</div>
  const bad = data.filter((h) => h.problems.length)
  const rows = show === 'problems' ? bad : data
  return (
    <div className="space-y-3">
      <Segmented label={t('sys.hospitals.filter')} value={show} onChange={setShow} options={[['problems', t('sys.hospitals.problems'), bad.length], ['all', t('sys.hospitals.all'), data.length]]} />
      <section className={CARD}>
        <Table rows={rows} rowKey={(h) => h.id} minWidth="640px"
          empty={<div className="p-10 text-center text-sm text-slate-500"><PartyPopper className="mx-auto mb-2 h-6 w-6 text-emerald-500" />{t('sys.hospitals.none')}</div>}
          columns={[
            { head: t('sys.hospitals.hospital'), cell: (h) => <Link to={`/tenants/${h.id}`} className="font-medium text-slate-900 hover:text-teal-700 dark:text-white dark:hover:text-teal-400">{h.name}<span className="block font-mono text-[11px] font-normal text-slate-400">{h.slug}</span></Link> },
            { head: t('sys.hospitals.status'), cell: (h) => { const [tone, Icon] = ST[h.status]; return <Badge tone={tone} icon={Icon}>{t(`sys.status.${h.status}`)}</Badge> } },
            { head: t('sys.hospitals.found'), cell: (h) => h.problems.length ? <ul className="space-y-1">{h.problems.map((p) => <li key={p.key} className="flex items-center gap-1.5 text-[13px]"><span className={`h-2 w-2 shrink-0 rounded-full ${p.status === 'fail' ? 'bg-rose-500' : 'bg-amber-500'}`} />{p.text}</li>)}</ul> : <span className="text-xs text-slate-400">{t('sys.hospitals.fine')}</span> },
          ]} />
      </section>
    </div>
  )
}
