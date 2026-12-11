import { Check, CircleCheck, CirclePlus, EllipsisVertical, Hammer, Layers, Pause, Pencil, Play, Plus, Rocket, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { inr } from '../../../lib/money.ts'
import { Button } from '../../../ui/Button.tsx'
import { Badge, CardHead, Table } from '../../../ui/display.tsx'
import { Segmented } from '../../../ui/form.tsx'
import { Menu, MenuItem } from '../../../ui/Menu.tsx'
import { Page } from '../../../ui/Page.tsx'
import { Empty, Failed, Loading, NoAccess } from '../../../ui/states.tsx'
import { CARD, TONES } from '../../../ui/styles.ts'
import { useCan } from '../session.ts'
import { PauseDialog, ResumeDialog } from './PauseDialog.tsx'
import { DiscardDialog, PublishDialog, SettingsDialog } from './PlanDialogs.tsx'
import { PlanForm } from './PlanForm.tsx'
import { LimitList } from './parts.tsx'
import { CATEGORY, ROOT, useModules, usePlans, type CatalogueModule, type Category, type Pause as PauseRow, type Plan } from './plans.ts'

type Open =
  | { what: 'add' }
  | { what: 'edit' | 'publish' | 'discard' | 'settings'; plan: Plan }
  | { what: 'pause'; module: CatalogueModule }
  | { what: 'resume'; module: CatalogueModule; pause: PauseRow }

export default function PlansPage() {
  const { t } = useTranslation()
  const look = useCan('module:view')
  const manage = useCan('plan:manage')
  return (
    <Page title={t('plans.title')} sub={t('plans.sub')} crumbs={[[t('shell.platform'), '/'], [t('plans.title')]]}>
      {look ? <Body manage={manage} /> : <div className={CARD}><NoAccess /></div>}
    </Page>
  )
}

function Body({ manage }: { manage: boolean }) {
  const { t } = useTranslation()
  const view = useCan('console:view') // a Developer sees modules, not prices
  const pause = useCan('module:pause')
  const plans = usePlans(view)
  const modules = useModules()
  const [category, setCategory] = useState<Category>('hospital')
  const [open, setOpen] = useState<Open | null>(null)
  const close = () => setOpen(null)

  if (modules.isError || plans.isError) return <div className={CARD}><Failed onRetry={() => { void modules.refetch(); if (view) void plans.refetch() }} /></div>
  if (!modules.data || (view && !plans.data)) return <Loading />
  const shown = plans.data?.plans.filter((p) => p.category === category) ?? []

  return (
    <div className="space-y-5">
      {plans.data && (
        <>
          <div className="flex flex-wrap items-center gap-3">
            <Segmented
              label={t('tenants.category')} value={category} onChange={setCategory}
              options={plans.data.categories.map(({ code, name }) => {
                const [Icon] = CATEGORY[code]
                return [code, <><Icon className="h-3.5 w-3.5" />{name}</>]
              })}
            />
            <p className="flex-1 text-sm text-slate-500">{t(`plans.categories.${category}`)}</p>
            {manage && <Button kind="primary" icon={Plus} size="h-10 px-4" onClick={() => setOpen({ what: 'add' })}>{t('plans.add')}</Button>}
          </div>
          {shown.length
            ? <div className="grid gap-4 md:grid-cols-3">{shown.map((p) => <PlanCard key={p.id} plan={p} modules={modules.data} manage={manage} open={setOpen} />)}</div>
            : <div className={CARD}><Empty icon={Layers} tone="teal" title={t('plans.none')} /></div>}
        </>
      )}
      <Catalogue modules={modules.data} category={category} pause={pause} open={setOpen} />
      {open?.what === 'add' && <PlanForm category={category} modules={modules.data} onClose={close} />}
      {open?.what === 'edit' && <PlanForm plan={open.plan} category={open.plan.category} modules={modules.data} onClose={close} />}
      {open?.what === 'publish' && <PublishDialog plan={open.plan} modules={modules.data} onClose={close} />}
      {open?.what === 'discard' && <DiscardDialog plan={open.plan} onClose={close} />}
      {open?.what === 'settings' && <SettingsDialog plan={open.plan} onClose={close} />}
      {open?.what === 'pause' && <PauseDialog module={open.module} all={modules.data} onClose={close} />}
      {open?.what === 'resume' && <ResumeDialog module={open.module} pause={open.pause} onClose={close} />}
    </div>
  )
}

function PlanCard({ plan, modules, manage, open }: { plan: Plan; modules: CatalogueModule[]; manage: boolean; open: (o: Open) => void }) {
  const { t } = useTranslation()
  const v = plan.current ?? plan.draft!
  const [Icon, tone] = CATEGORY[plan.category]
  const has = modules.filter((m) => !m.core && v.modules.includes(m.key))
  return (
    <article aria-label={plan.name} className={`${CARD} relative flex flex-col p-5 ${plan.popular ? 'ring-2 ring-teal-500/30' : ''} ${plan.retired ? 'opacity-70' : ''}`}>
      {plan.popular && <span className="absolute -top-2.5 right-4 rounded-full bg-amber-400 px-2 py-0.5 text-[10px] font-bold uppercase tracking-wider text-amber-950">{t('plans.mostPopular')}</span>}
      <div className="flex items-center gap-3">
        <span className={`grid h-10 w-10 shrink-0 place-items-center rounded-xl ${TONES[tone]}`}><Icon className="h-4 w-4" /></span>
        <div className="min-w-0 flex-1">
          <p className="font-semibold">{plan.name}</p>
          <p className="text-xs text-slate-500">v{v.version} · {t('plans.hospitals', { n: plan.hospitals })}</p>
        </div>
        {manage && (
          <Menu label={`${t('common.more')}: ${plan.name}`} trigger={<EllipsisVertical className="h-4 w-4" />} className="rounded-lg p-1.5 text-slate-400 transition hover:bg-slate-100 hover:text-slate-700 dark:hover:bg-slate-800 dark:hover:text-slate-200">
            {(closeMenu) => (
              <>
                <MenuItem icon={Pencil} onClick={() => { closeMenu(); open({ what: 'settings', plan }) }}>{t('plans.settings')}</MenuItem>
                {plan.draft && <MenuItem icon={Trash2} danger onClick={() => { closeMenu(); open({ what: 'discard', plan }) }}>{t('plans.discardTitle')}</MenuItem>}
              </>
            )}
          </Menu>
        )}
      </div>
      {(plan.draft || plan.retired) && (
        <div className="mt-3 flex flex-wrap gap-1.5">
          {plan.draft && <Badge tone="amber" icon={Pencil}>{t('plans.draftBadge', { version: plan.draft.version })}</Badge>}
          {plan.retired && <Badge>{t('plans.retired')}</Badge>}
        </div>
      )}
      <p className="mt-4">
        <span className="text-3xl font-bold tabular-nums">{v.priceMonth === null ? t('plans.custom') : inr(v.priceMonth)}</span>
        {v.priceMonth !== null && <span className="text-sm text-slate-500"> {t('plans.perMonth')}</span>}
      </p>
      <p className="text-[11px] text-slate-400">{v.priceYear === null ? t('plans.perContract') : t('plans.perYear', { price: inr(v.priceYear) })}</p>
      <LimitList limits={v.limits} className="mt-4" />
      <p className="mt-4 text-xs font-semibold uppercase tracking-wider text-slate-500">{t('plans.moduleCount', { n: has.length })}</p>
      <ul className="mt-2 flex-1 space-y-1">
        {has.map((m) => (
          <li key={m.key} className="flex items-center gap-2 text-[13px]"><Check className="h-3.5 w-3.5 shrink-0 text-emerald-600" /><span className="flex-1">{m.name}</span>{!m.built && <Badge tone="amber">{t('plans.planned')}</Badge>}</li>
        ))}
      </ul>
      {manage && (
        <div className="mt-5 space-y-2">
          {plan.draft && <Button kind="primary" icon={Rocket} size="h-9 px-3 w-full" onClick={() => open({ what: 'publish', plan })}>{t('plans.publishDraft', { version: plan.draft.version })}</Button>}
          <Button icon={Pencil} size="h-9 px-3 w-full" onClick={() => open({ what: 'edit', plan })}>{t(plan.draft ? 'plans.editDraft' : 'plans.edit')}</Button>
        </div>
      )}
    </article>
  )
}

function Mark({ module, category }: { module: CatalogueModule; category: Category }) {
  const { t } = useTranslation()
  const offer = module.offers[category]
  const label = t(`plans.offers.${offer}`)
  if (offer === 'no') return <span className="block text-slate-300"><span aria-hidden>—</span><span className="sr-only">{label}</span></span>
  const Icon = offer === 'included' ? CircleCheck : CirclePlus
  return <Icon className={`h-4 w-4 ${offer === 'included' ? 'text-emerald-600' : 'text-violet-500'}`} role="img" aria-label={label} />
}

function Catalogue({ modules, category, pause, open }: { modules: CatalogueModule[]; category: Category; pause: boolean; open: (o: Open) => void }) {
  const { t } = useTranslation()
  const mark = (c: Category) => ({ head: t(`tenants.categories.${c}`), cell: (m: CatalogueModule) => <Mark module={m} category={c} /> })
  return (
    <section className={CARD}>
      <CardHead title={t('plans.catalogue')} sub={t('plans.catalogueSub')} />
      <Table
        rows={modules} rowKey={(m) => m.key} minWidth="860px" rowClass={(m) => (m.offers[category] === 'no' ? 'opacity-50' : '')}
        columns={[
          { head: t('plans.module'), cell: (m) => <span className="font-medium">{m.name}</span> },
          { head: t('plans.group'), cell: (m) => <span className="text-xs text-slate-500">{m.group}</span> },
          mark('clinic'), mark('shop'), mark('hospital'),
          { head: t('plans.status'), cell: (m) => (
            <div className="flex flex-wrap gap-1">
              {m.built ? <Badge tone="emerald" icon={Check}>{t('plans.ready')}</Badge> : <Badge tone="amber" icon={Hammer}>{t('plans.planned')}</Badge>}
              {m.pauses.map((p) => <span key={p.hospital?.id ?? ''} title={`${p.reason} · ${p.by}`}><Badge tone="rose" icon={Pause}>{t('pause.badge', { where: p.hospital?.name ?? t('pause.everyone') })}</Badge></span>)}
            </div>
          ) },
          ...(pause ? [{ head: t('pause.head'), right: true, cell: (m: CatalogueModule) => m.key !== ROOT && (
            <div className="flex flex-wrap justify-end gap-1.5">
              {m.pauses.map((p) => <Button key={p.hospital?.id ?? ''} icon={Play} size="h-8 px-2.5" aria-label={`${t('pause.resume')}: ${m.name}, ${p.hospital?.name ?? t('pause.everyone')}`} onClick={() => open({ what: 'resume', module: m, pause: p })}>{p.hospital?.name ?? t('pause.resume')}</Button>)}
              <Button kind="dangerGhost" icon={Pause} size="h-8 px-2.5" aria-label={`${t('pause.ok')}: ${m.name}`} onClick={() => open({ what: 'pause', module: m })}>{t('pause.ok')}</Button>
            </div>
          ) }] : []),
        ]}
      />
    </section>
  )
}
