import { Activity, CircleAlert, Database, GitBranch, HardDrive, KeyRound, TriangleAlert, Users, type LucideIcon } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { fmtDate, fmtDateTime } from '../../../lib/date.ts'
import { Bar, CardHead, Note, Tile } from '../../../ui/display.tsx'
import { Empty, Failed, Loading } from '../../../ui/states.tsx'
import { CARD } from '../../../ui/styles.ts'
import { bytes, toneOf, useUsage, type Meter, type Storage } from './meters.ts'

export function MeterRow({ icon: Icon, label, used, max, pct }: { icon: LucideIcon; label: string; used: string; max: string; pct: number }) {
  return (
    <div>
      <div className="mb-1.5 flex items-center gap-2 text-sm"><Icon className="h-4 w-4 text-slate-400" /><span className="flex-1 text-slate-600 dark:text-slate-300">{label}</span><span className="font-semibold tabular-nums">{used}</span><span className="text-xs text-slate-400">/ {max}</span></div>
      <Bar pct={pct} tone={toneOf(pct)} label={label} />
    </div>
  )
}

export function StorageMeter({ storage }: { storage: Storage }) {
  const { t } = useTranslation()
  const pct = storage.limitBytes === null ? 8 : storage.percent
  return <MeterRow icon={HardDrive} label={t('usage.storage')} used={bytes(storage.usedBytes)} max={storage.limitBytes === null ? t('plans.unlimited') : bytes(storage.limitBytes)} pct={pct} />
}

export function UsageTab({ id }: { id: string }) {
  const { t } = useTranslation()
  const { data, isError, refetch } = useUsage(id)
  if (!data) return <div className={CARD}>{isError ? <Failed onRetry={() => void refetch()} /> : <Loading />}</div>
  const meter = (icon: LucideIcon, label: string, m: Meter) => (
    <MeterRow icon={icon} label={label} used={m.used.toLocaleString('en-IN')} max={m.limit === null ? t('plans.unlimited') : m.limit.toLocaleString('en-IN')} pct={m.limit === null ? 8 : m.limit === 0 ? 100 : (m.used / m.limit) * 100} />
  )
  const s = data.storage
  return (
    <div className="grid gap-5 xl:grid-cols-3">
      <div className="space-y-5 xl:col-span-2">
        <div className="grid grid-cols-2 gap-3 lg:grid-cols-3">
          <Tile icon={HardDrive} tone={s.full ? 'rose' : s.warn ? 'amber' : 'teal'} label={t('usage.filesLeft')} value={s.limitBytes === null ? t('plans.unlimited') : bytes(Math.max(0, s.limitBytes - s.usedBytes))} />
          <Tile icon={Users} tone="sky" label={t('usage.active30')} value={data.active30.toLocaleString('en-IN')} />
          <Tile icon={Database} tone="violet" label={t('usage.database')} value={data.database ? `≈ ${bytes(data.database.bytes)}` : '—'} />
        </div>
        <section className={CARD}>
          <CardHead title={t('usage.features')} sub={t('usage.featuresText')} />
          {data.features.length === 0 ? <Empty icon={Activity} title={t('usage.noFeatures')} /> : (
            <div className="overflow-x-auto">
              <table className="w-full text-sm">
                <thead><tr className="border-b border-slate-200 text-left text-xs uppercase tracking-wide text-slate-500 dark:border-slate-800"><th className="px-5 py-3 font-medium">{t('usage.module')}</th><th className="px-5 py-3 text-right font-medium">{t('usage.today')}</th><th className="px-5 py-3 text-right font-medium">{t('usage.days30')}</th><th className="px-5 py-3 font-medium">{t('usage.lastUsed')}</th></tr></thead>
                <tbody className="divide-y divide-slate-100 dark:divide-slate-800">
                  {data.features.map((f) => (
                    <tr key={f.module}><td className="px-5 py-3 font-medium">{f.name}</td><td className="px-5 py-3 text-right tabular-nums">{f.today.toLocaleString('en-IN')}</td><td className="px-5 py-3 text-right tabular-nums">{f.days30.toLocaleString('en-IN')}</td><td className="px-5 py-3 text-slate-500">{fmtDateTime(f.lastAt)}</td></tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </section>
      </div>
      <div className="space-y-5">
        <section className={`${CARD} p-5`}>
          <h3 className="mb-4 font-semibold">{t('usage.limits')}</h3>
          <div className="space-y-4">
            <StorageMeter storage={s} />
            {meter(KeyRound, t('tenant.logins'), data.logins)}
            {meter(GitBranch, t('tenant.branches'), data.branches)}
          </div>
          {s.full ? <div className="mt-4"><Note tone="rose" icon={CircleAlert}>{t('usage.full')}</Note></div> : s.warn && <div className="mt-4"><Note tone="amber" icon={TriangleAlert}>{t('usage.warn', { pct: s.percent })}</Note></div>}
        </section>
        <section className={`${CARD} p-5`}>
          <h3 className="mb-3 font-semibold">{t('tenant.byRole')}</h3>
          {data.roles.length === 0 ? <p className="text-sm text-slate-500">{t('usage.noPeople')}</p> : (
            <ul className="space-y-2 text-sm">
              {data.roles.map((r) => <li key={r.name} className="flex justify-between gap-3"><span className="text-slate-600 dark:text-slate-300">{r.name}</span><span className="tabular-nums"><b>{r.people}</b> <span className="text-xs text-slate-400">· {t('usage.activeN', { n: r.active })}</span></span></li>)}
            </ul>
          )}
        </section>
        <p className="text-xs text-slate-500">{t('usage.countsOnly')}{data.database && ` ${t('usage.dbOn', { date: fmtDate(data.database.on) })}`}</p>
      </div>
    </div>
  )
}
