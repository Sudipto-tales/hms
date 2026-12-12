import { Siren, BadgeIndianRupee, Building2, CalendarClock, CalendarX, ChevronRight, Hourglass, IndianRupee, KeyRound, Layers, ListChecks, PartyPopper, Plus, ScrollText, Stethoscope, Store, UserCheck, Hospital, type LucideIcon } from 'lucide-react'
import type { ReactNode } from 'react'
import { Trans, useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'
import { fmtDate, fmtDateTime } from '../../lib/date.ts'
import { inr } from '../../lib/money.ts'
import { Button } from '../../ui/Button.tsx'
import { Bar, CardHead, Tile } from '../../ui/display.tsx'
import { Page } from '../../ui/Page.tsx'
import { Failed, Loading } from '../../ui/states.tsx'
import { CARD, TONES, type Tone } from '../../ui/styles.ts'
import { useBoard, type Board, type Item } from './board.ts'
import { useCan, useMe } from './session.ts'

const KIND: Record<Item['kind'], [LucideIcon, Tone]> = {
  check: [Siren, 'rose'],
  setup: [ListChecks, 'sky'], approval: [UserCheck, 'violet'], payment: [BadgeIndianRupee, 'amber'], reset: [KeyRound, 'violet'],
  grace: [Hourglass, 'amber'], expired: [CalendarX, 'rose'], renewing: [CalendarClock, 'sky'],
}
const CATEGORY: Record<string, [LucideIcon, Tone]> = { hospital: [Hospital, 'teal'], clinic: [Stethoscope, 'sky'], shop: [Store, 'violet'] }

export default function DashboardPage() {
  const { t } = useTranslation()
  const { user } = useMe()
  const navigate = useNavigate()
  const addTenant = useCan('tenant:manage')
  const { data, isError, refetch } = useBoard()
  const go = (to: string) => () => void navigate(to)
  return (
    <Page title={t('shell.dashboard')} sub={t('dashboard.hello', { name: user.name.split(' ')[0] })} crumbs={[[t('shell.platform'), '/'], [t('shell.dashboard')]]}
      actions={<><Button icon={Layers} onClick={go('/plans')}>{t('plans.title')}</Button>{addTenant && <Button kind="primary" icon={Plus} size="h-10 px-4" onClick={go('/tenants/new')}>{t('tenants.add')}</Button>}</>}>
      {!data ? <div className={CARD}>{isError ? <Failed onRetry={() => void refetch()} /> : <Loading />}</div> : <Loaded b={data} go={go} />}
    </Page>
  )
}

function Loaded({ b, go }: { b: Board; go: (to: string) => () => void }) {
  const { t } = useTranslation()
  const s = b.tiles
  return (
    <div className="space-y-5">
      <div className="grid grid-cols-2 gap-3 lg:grid-cols-5">
        <Tile icon={Building2} tone="teal" label={t('dashboard.live')} value={s.live} sub={t('dashboard.ofTotal', { n: s.total })} onClick={go('/tenants')} />
        <Tile icon={IndianRupee} tone="emerald" label={t('dashboard.mrr')} value={inr(s.mrrPaise)} sub={t('dashboard.exGst')} onClick={go('/subscriptions')} />
        {s.payments !== null && <Tile icon={BadgeIndianRupee} tone="amber" label={t('dashboard.payments')} value={s.payments} onClick={go('/payments')} />}
        {s.requests !== null && <Tile icon={KeyRound} tone="violet" label={t('dashboard.requests')} value={s.requests} onClick={go('/requests')} />}
        <Tile icon={CalendarClock} tone="sky" label={t('dashboard.renewing')} value={s.renewing7} onClick={go('/subscriptions')} />
      </div>
      <div className="grid gap-5 xl:grid-cols-3">
        <section className={`${CARD} xl:col-span-2`}>
          <CardHead title={t('dashboard.attention')} sub={t('dashboard.attentionText')} />
          <ul className="divide-y divide-slate-100 dark:divide-slate-800">
            {b.attention.length ? b.attention.slice(0, 9).map((a, i) => {
              const [Icon, tone] = a.kind === 'check' && a.status !== 'fail' ? [Siren, 'amber' as Tone] : KIND[a.kind]
              return (
                <li key={`${a.kind}-${a.tenantId ?? ''}-${i}`}>
                  <button type="button" onClick={go(target(a))} className="flex w-full items-center gap-3 px-5 py-3 text-left text-sm hover:bg-slate-50 dark:hover:bg-slate-800/40">
                    <span className={`grid h-8 w-8 shrink-0 place-items-center rounded-lg ${TONES[tone]}`}><Icon className="h-4 w-4" /></span>
                    <span className="min-w-0 flex-1 text-slate-600 dark:text-slate-300"><Line a={a} /></span>
                    <ChevronRight className="h-4 w-4 text-slate-300" />
                  </button>
                </li>
              )
            }) : <li className="px-5 py-10 text-center text-sm text-slate-500"><PartyPopper className="mx-auto mb-2 h-6 w-6 text-emerald-500" />{t('dashboard.allClear')}</li>}
          </ul>
        </section>
        <section className={`${CARD} p-5`}>
          <h3 className="font-semibold text-slate-900 dark:text-white">{t('dashboard.byCategory')}</h3>
          <p className="mb-5 text-xs text-slate-500">{t('dashboard.byCategoryText')}</p>
          <div className="space-y-5">
            {b.categories.map((c) => {
              const [Icon, tone] = CATEGORY[c.key] ?? [Building2, 'slate']
              return (
                <div key={c.key}>
                  <div className="mb-1.5 flex items-center gap-2 text-sm">
                    <span className={`grid h-7 w-7 place-items-center rounded-lg ${TONES[tone]}`}><Icon className="h-3.5 w-3.5" /></span>
                    <span className="flex-1 font-medium">{t(`tenants.categories.${c.key}`)}</span>
                    <span className="tabular-nums text-slate-500">{c.live}/{c.total}</span>
                    <span className="w-20 text-right font-semibold tabular-nums">{inr(c.mrrPaise)}</span>
                  </div>
                  <Bar pct={s.mrrPaise ? (c.mrrPaise / s.mrrPaise) * 100 : 0} tone={tone} label={t(`tenants.categories.${c.key}`)} />
                </div>
              )
            })}
          </div>
          <div className="mt-6 grid grid-cols-3 gap-2 text-center">
            {(['active', 'grace', 'expired'] as const).map((k) => (
              <button key={k} type="button" onClick={go(`/subscriptions?status=${k}`)} className="rounded-xl bg-slate-50 p-2.5 hover:bg-slate-100 dark:bg-slate-800/60 dark:hover:bg-slate-800">
                <p className="text-lg font-bold tabular-nums">{b.subs[k]}</p><p className="text-[11px] text-slate-500">{t(`dashboard.subs.${k}`)}</p>
              </button>
            ))}
          </div>
        </section>
      </div>
      <section className={CARD}>
        <CardHead title={t('dashboard.activity')} sub={t('dashboard.activityText')} right={<Button icon={ScrollText} onClick={go('/audit')}>{t('audit.title')}</Button>} />
        <ul className="divide-y divide-slate-100 dark:divide-slate-800">
          {b.activity.map((a) => (
            <li key={`${a.at}-${a.seq}`} className="flex items-start gap-3 px-5 py-3 text-sm">
              <span className={`grid h-8 w-8 shrink-0 place-items-center rounded-lg ${TONES.slate}`}><ScrollText className="h-4 w-4" /></span>
              <p className="min-w-0 flex-1 text-slate-600 dark:text-slate-300"><b>{a.by || t('audit.system')}</b> · <span className="font-mono text-[12px]">{a.action}</span></p>
              <span className="whitespace-nowrap text-xs text-slate-400">{fmtDateTime(a.at)}</span>
            </li>
          ))}
        </ul>
      </section>
    </div>
  )
}

function target(a: Item) {
  switch (a.kind) {
    case 'payment': case 'approval': return '/payments'
    case 'reset': return '/requests'
    case 'check': return '/system'
    case 'setup': return `/tenants/${a.tenantId}`
    default: return `/tenants/${a.tenantId}/billing`
  }
}

function Line({ a }: { a: Item }) {
  const { t } = useTranslation()
  const b = <b />
  const say = (key: Parameters<typeof t>[0], values: Record<string, unknown>): ReactNode => <Trans i18nKey={key as never} values={values} components={{ b }} />
  switch (a.kind) {
    case 'check': return say('dashboard.items.check', { name: a.name, state: t(`dashboard.checkState.${a.status === 'fail' ? 'fail' : 'warn'}`), value: a.value })
    case 'setup': return say('dashboard.items.setup', { name: a.name, state: t(`tenants.states.${a.status as 'setup'}`) })
    case 'approval': return say('dashboard.items.approval', { count: a.count })
    case 'payment': return say('dashboard.items.payment', { name: a.name, amount: inr(a.amountPaise ?? 0), method: a.method, utr: a.utr })
    case 'reset': return say('dashboard.items.reset', { person: a.person, name: a.name })
    case 'grace': return say('dashboard.items.grace', { name: a.name, n: Math.abs(a.daysLeft) })
    case 'expired': return say('dashboard.items.expired', { name: a.name })
    case 'renewing': return say('dashboard.items.renewing', { name: a.name, date: a.renewsAt ? fmtDate(a.renewsAt) : '', n: a.daysLeft })
  }
}
