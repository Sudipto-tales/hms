import { ArrowUp, Blocks, Check, CircleX, Hammer, Layers, Minus, Pause, Plus, Repeat } from 'lucide-react'
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '../../../ui/Button.tsx'
import { Badge, Note } from '../../../ui/display.tsx'
import { Field, Select, Switch } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { QuoteBox, type Quote } from '../../../ui/QuoteBox.tsx'
import { Empty, Failed, Loading } from '../../../ui/states.tsx'
import { CARD, type Tone } from '../../../ui/styles.ts'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { ApiError } from '../../../lib/api.ts'
import { fmtDate } from '../../../lib/date.ts'
import { platform } from '../api.ts'
import { useReloadBilling } from '../billing/billing.ts'
import { LimitList } from '../plans/parts.tsx'
import { byGroup, usePlans, usePriceText, useReloadPlans, useTenantModules, type HospitalRef, type TenantModule, type TenantPlan } from '../plans/plans.ts'
import { useCan } from '../session.ts'

/** One hospital's plan and modules: a tab of its page. */
export function TenantModules({ id }: { id: string }) {
  const { t } = useTranslation()
  const manage = useCan('tenant:manage')
  const { data, isError, refetch } = useTenantModules(id)
  const [moving, setMoving] = useState(false)
  const [changing, setChanging] = useState<TenantModule | null>(null)

  if (!data) return <div className={CARD}>{isError ? <Failed onRetry={() => void refetch()} /> : <Loading />}</div>
  return (
    <div className="space-y-5">
      {data.plan
        ? <PlanBox plan={data.plan} manage={manage} onMove={() => setMoving(true)} />
        : <div className={CARD}><Empty icon={Layers} tone="amber" title={t('tenantModules.noPlan')} text={t('tenantModules.noPlanText')} action={manage && <Button kind="primary" icon={Layers} onClick={() => setMoving(true)}>{t('tenantModules.choose')}</Button>} /></div>}
      {data.plan && <section className={`${CARD} p-5`}><ModuleEditor modules={data.modules} manage={manage} onChange={setChanging} category={t(`tenants.categories.${data.tenant.category}`)} /></section>}
      {moving && <MoveDialog tenant={data.tenant} plan={data.plan} onClose={() => setMoving(false)} />}
      {changing && <ModuleDialog tenant={data.tenant} module={changing} onClose={() => setChanging(null)} />}
    </div>
  )
}

function PlanBox({ plan, manage, onMove }: { plan: TenantPlan; manage: boolean; onMove: () => void }) {
  const { t } = useTranslation()
  const price = usePriceText()
  return (
    <section className={`${CARD} p-5`}>
      <div className="flex flex-wrap items-start gap-4">
        <div className="min-w-0 flex-1">
          <p className="font-semibold text-slate-900 dark:text-white">{plan.name} <span className="font-normal text-slate-400">v{plan.version}</span></p>
          <p className="text-sm text-slate-500">{price(plan)}</p>
        </div>
        <LimitList limits={plan.limits} />
        {manage && <Button icon={Repeat} onClick={onMove}>{t('tenantModules.change')}</Button>}
      </div>
      {plan.latest > plan.version && <div className="mt-4"><Note icon={ArrowUp}>{t('tenantModules.newer', { latest: plan.latest, version: plan.version })}</Note></div>}
    </section>
  )
}

type Tag = { tone: Tone; text: 'always' | 'removed' | 'inPlan' | 'extra' | 'addon' | 'higher' }

function tagOf(m: TenantModule): Tag {
  if (m.core) return { tone: 'slate', text: 'always' }
  if (m.inPlan) return m.override?.enabled === false ? { tone: 'rose', text: 'removed' } : { tone: 'teal', text: 'inPlan' }
  if (m.override?.enabled) return { tone: 'violet', text: 'extra' }
  return { tone: 'slate', text: m.offer === 'addon' ? 'addon' : 'higher' }
}

export function ModuleEditor({ modules, manage, category, onChange }: { modules: TenantModule[]; manage: boolean; category: string; onChange: (m: TenantModule) => void }) {
  const { t } = useTranslation()
  return (
    <>
      <div className="mb-4 flex flex-wrap items-center gap-2 text-xs text-slate-500">
        <Badge tone="teal" icon={Check}>{t('tenantModules.tags.inPlan')}</Badge>
        <Badge tone="violet" icon={Plus}>{t('tenantModules.legendExtra')}</Badge>
        <Badge icon={Minus}>{t('tenantModules.notOffered', { category })}</Badge>
        <Badge tone="amber" icon={Hammer}>{t('tenantModules.legendPlanned')}</Badge>
      </div>
      <div className="grid gap-4 lg:grid-cols-2">
        {byGroup(modules.filter((m) => m.offer !== 'no')).map(([group, mods]) => (
          <div key={group} className="rounded-2xl border border-slate-200 dark:border-slate-700">
            <p className="border-b border-slate-100 px-4 py-2.5 text-xs font-semibold uppercase tracking-wider text-slate-500 dark:border-slate-800">{group}</p>
            <div className="divide-y divide-slate-100 dark:divide-slate-800">
              {mods.map((m) => {
                const tag = tagOf(m)
                return (
                  <div key={m.key} className="flex items-center gap-3 px-4 py-2.5">
                    <div className="min-w-0 flex-1">
                      <p className="text-[13px] font-medium text-slate-900 dark:text-white">{m.name}</p>
                      <div className="mt-0.5 flex flex-wrap gap-1">
                        <Badge tone={tag.tone}>{t(`tenantModules.tags.${tag.text}`)}</Badge>
                        {m.override?.billed && <Badge tone="violet">{t('tenantModules.billed')}</Badge>}
                        {m.paused && <Badge tone="rose" icon={Pause}>{t('tenantModules.paused')}</Badge>}
                        {!m.built && <Badge tone="amber" icon={Hammer}>{t('plans.planned')}</Badge>}
                      </div>
                      {m.override?.reason && <p className="mt-1 text-[11px] text-slate-500">{m.override.reason} · {m.override.by}</p>}
                    </div>
                    <Switch on={m.on} disabled={m.core || !manage} label={m.name} onChange={() => onChange(m)} />
                  </div>
                )
              })}
            </div>
          </div>
        ))}
      </div>
    </>
  )
}

function ModuleDialog({ tenant, module, onClose }: { tenant: HospitalRef; module: TenantModule; onClose: () => void }) {
  const { t } = useTranslation()
  const submit = useSubmit()
  const reload = useReloadPlans()
  const enabled = !module.on
  const extra = enabled && !module.inPlan
  const [reason, setReason] = useState('')
  const [billed, setBilled] = useState(true)

  const send = () => {
    if (!reason.trim()) return submit.fail({ reason: t('common.required') })
    void submit.run(async () => {
      await platform.put(`/tenants/${tenant.id}/modules/${module.key}`, { enabled, billed: extra && billed, reason: reason.trim() })
      toast(t(enabled ? 'tenantModules.onDone' : 'tenantModules.offDone', { name: module.name }), extra && billed ? t('tenantModules.billedDone') : t('tenantModules.menus'), 'teal', Blocks)
      reload()
      onClose()
    }, (e) => { if (e.code === 'already_done') reload() })
  }
  const problem = submit.fields.enabled ?? submit.fields.billed ?? submit.error

  return (
    <Modal title={t(enabled ? 'tenantModules.turnOn' : 'tenantModules.turnOff', { name: module.name })} sub={<b>{tenant.name}</b>} icon={Blocks} tone={enabled ? 'teal' : 'rose'} size="max-w-md" danger={!enabled} ok={t(enabled ? 'tenantModules.on' : 'tenantModules.off')} submit={submit} onSubmit={send} onClose={onClose}>
      <div className="space-y-4">
        {!enabled && <p className="text-[13px] text-slate-500">{t('tenantModules.offText')}</p>}
        <Field label={t('tenantModules.reason')} required maxLength={200} value={reason} onChange={(e) => setReason(e.target.value)} error={submit.fields.reason} />
        {extra && (
          <label className="flex items-center gap-2 text-[13px]">
            <input type="checkbox" checked={billed} onChange={(e) => setBilled(e.target.checked)} className="h-4 w-4 rounded text-teal-600" />{t('tenantModules.bill')}
          </label>
        )}
        {problem && <Note tone="rose" icon={CircleX}>{problem}</Note>}
      </div>
    </Modal>
  )
}

type Cycle = 'monthly' | 'yearly'
type ChangeResult = Quote & { applied: boolean; change?: { to: string } }

function MoveDialog({ tenant, plan, onClose }: { tenant: HospitalRef; plan: TenantPlan | null; onClose: () => void }) {
  const { t } = useTranslation()
  const submit = useSubmit()
  const reload = useReloadPlans()
  const reloadBilling = useReloadBilling()
  const price = usePriceText()
  const { data, isError, refetch } = usePlans()
  const [chosen, setChosen] = useState('')
  const current: Cycle = plan?.cycle ?? 'yearly'
  const [cycle, setCycle] = useState<Cycle>(current)
  const choices = data?.plans.filter((p) => p.category === tenant.category && p.current && !p.retired)
  const quote = useQuery({
    queryKey: ['planQuote', tenant.id, chosen, cycle],
    queryFn: () => platform.get<Quote>(`/tenants/${tenant.id}/plan-change?planId=${chosen}&cycle=${cycle}`),
    enabled: !!chosen, retry: false,
  })

  const send = () => {
    if (!chosen) return submit.fail({ planId: t('tenantModules.choosePlan') })
    void submit.run(async () => {
      const res = await platform.post<ChangeResult | undefined>(`/tenants/${tenant.id}/plan`, { planId: chosen, cycle })
      const name = choices?.find((p) => p.id === chosen)?.name
      if (!res) toast(t('planChange.applied'), name, 'teal', Repeat)
      else if (res.kind === 'upgrade') toast(t('planChange.issued'), t('planChange.issuedText', { plan: name }), 'teal', Repeat)
      else toast(t('planChange.scheduled'), t('planChange.scheduledText', { plan: name, date: fmtDate(res.appliesAt!) }), 'teal', Repeat)
      reload()
      reloadBilling()
      onClose()
    }, (e) => { if (e.code === 'already_done') reload() })
  }
  const problem = submit.fields.planId || submit.fields.cycle || submit.error
  const quoteProblem = quote.error instanceof ApiError ? quote.error.message : quote.error ? t('common.serverError') : ''

  return (
    <Modal title={t(plan ? 'tenantModules.change' : 'tenantModules.choose')} sub={plan ? t('tenantModules.currently', { tenant: tenant.name, plan: `${plan.name} v${plan.version}` }) : tenant.name} icon={Repeat} size="max-w-md" ok={t('tenantModules.apply')} submit={submit} onSubmit={send} onClose={onClose}>
      {!choices ? (isError ? <Failed onRetry={() => void refetch()} /> : <Loading />) : (
        <fieldset className="space-y-2">
          <legend className="sr-only">{t('tenantModules.choose')}</legend>
          {choices.map((p) => {
            const same = p.id === plan?.id && p.current!.version === plan.version && cycle === current
            return (
              <label key={p.id} className={`flex items-center gap-3 rounded-xl border border-slate-200 p-3 has-[:checked]:border-teal-500 has-[:checked]:bg-teal-50/60 dark:border-slate-700 dark:has-[:checked]:bg-teal-500/10 ${same ? 'opacity-50' : 'cursor-pointer'}`}>
                <input type="radio" name="plan" value={p.id} disabled={same} checked={chosen === p.id} onChange={() => setChosen(p.id)} className="h-4 w-4 text-teal-600" />
                <span className="flex-1 text-sm font-medium">{p.name} <span className="font-normal text-slate-400">v{p.current!.version}</span></span>
                <span className="text-sm tabular-nums text-slate-500">{price(p.current!)}</span>
              </label>
            )
          })}
        </fieldset>
      )}
      <div className="mt-4"><Select label={t('planChange.cycleLabel')} value={cycle} onChange={(e) => setCycle(e.target.value as Cycle)} error={submit.fields.cycle}
        options={[['monthly', t('wizard.monthly')], ['yearly', t('wizard.yearly')]]} /></div>
      {quote.data && <div className="mt-4"><QuoteBox quote={quote.data} /></div>}
      {!quote.data && <p className="mt-3 text-xs text-slate-500">{t('planChange.consoleNote')}</p>}
      {(problem || quoteProblem) && <div className="mt-4"><Note tone="rose" icon={CircleX}>{problem || quoteProblem}</Note></div>}
    </Modal>
  )
}
