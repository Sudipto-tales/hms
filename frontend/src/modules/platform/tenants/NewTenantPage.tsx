import { ArrowLeft, ArrowRight, Check, CircleCheck, CircleX, Rocket, RotateCcw, ShieldCheck } from 'lucide-react'
import { useEffect, useRef, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'
import { ApiError } from '../../../lib/api.ts'
import { inr } from '../../../lib/money.ts'
import { STATES } from '../../../lib/states.ts'
import { Button } from '../../../ui/Button.tsx'
import { Details, Note } from '../../../ui/display.tsx'
import { Field, Segmented, Select, TextArea } from '../../../ui/form.tsx'
import { Page } from '../../../ui/Page.tsx'
import { Failed, Loading, NoAccess } from '../../../ui/states.tsx'
import { CARD, TONES } from '../../../ui/styles.ts'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { platform } from '../api.ts'
import { CATEGORY, useModules, usePlans, type CatalogueModule, type Plan } from '../plans/plans.ts'
import { useCan } from '../session.ts'
import { Logo } from './parts.tsx'
import { ModuleEditor } from './TenantModules.tsx'
import { hostOf, useReloadTenants } from './tenants.ts'
import { readable, type PictureKind } from './theme.ts'
import { ThemeEditor } from './ThemeEditor.tsx'
import { blank, modulesOn, stepOf, STEPS, suggestSlug, type Answers } from './wizard.ts'

const KINDS = ['logo', 'background', 'favicon'] as const

export default function NewTenantPage() {
  const { t } = useTranslation()
  const manage = useCan('tenant:manage')
  const [round, setRound] = useState(0)
  return (
    <Page
      title={t('wizard.title')} sub={t('wizard.sub')} crumbs={[[t('tenants.title'), '/tenants'], [t('wizard.title')]]}
      actions={manage && <Button icon={RotateCcw} onClick={() => setRound(round + 1)}>{t('wizard.startOver')}</Button>}
    >
      {manage ? <Data key={round} /> : <div className={CARD}><NoAccess /></div>}
    </Page>
  )
}

function Data() {
  const plans = usePlans()
  const modules = useModules()
  if (plans.data && modules.data) return <Wizard plans={plans.data.plans.filter((p) => p.category === 'hospital' && p.current && !p.retired)} catalogue={modules.data} />
  const failed = plans.isError || modules.isError
  return <div className={CARD}>{failed ? <Failed onRetry={() => { void plans.refetch(); void modules.refetch() }} /> : <Loading />}</div>
}

function Wizard({ plans, catalogue }: { plans: Plan[]; catalogue: CatalogueModule[] }) {
  const { t } = useTranslation()
  const go = useNavigate()
  const reload = useReloadTenants()
  const submit = useSubmit()
  const [at, setAt] = useState(0)
  const [d, setD] = useState<Answers>(blank)
  const [pictures, setPictures] = useState<Partial<Record<PictureKind, { file: File; url: string }>>>({})
  const [problem, setProblem] = useState('')
  // Until it is typed in, the address follows the name, and so does the name on the sign-in page.
  const [own, setOwn] = useState<{ slug?: true; displayName?: true }>({})
  const made = useRef(false)
  const step = STEPS[at]
  const plan = plans.find((p) => p.id === d.planId)
  const price = d.cycle === 'yearly' ? plan?.current?.priceYear : plan?.current?.priceMonth
  const list = modulesOn(catalogue, plan?.current?.modules ?? [], d.modules)

  const set = (change: Partial<Answers>) => setD((old) => ({ ...old, ...change }))
  const text = (k: keyof Answers) => ({ value: String(d[k]), error: submit.fields[k], onChange: (e: { target: { value: string } }) => set({ [k]: e.target.value }) })
  const body = () => ({ ...d, slug: d.slug.trim().toLowerCase(), displayName: d.displayName.trim() || d.name.trim() })

  function picture(kind: PictureKind, file: File | null) {
    const old = pictures[kind]
    if (old) URL.revokeObjectURL(old.url)
    setPictures({ ...pictures, [kind]: file ? { file, url: URL.createObjectURL(file) } : undefined })
  }

  function next() {
    const on = () => setAt(at + 1)
    if (step === 'category') return on()
    if (step === 'plan' && !d.planId) return submit.fail({}, t('wizard.choosePlan'))
    if (step === 'theme' && !readable(d)) return submit.fail({}, t('theme.fails'))
    void submit.run(async () => {
      await platform.post('/tenants/check', { step, ...body() })
      on()
    }, (e) => {
      // These two have no field of their own to show it under.
      const other = e.fields.planId ?? e.fields.modules
      if (other) submit.fail({}, other)
      return !!other
    })
  }

  async function create() {
    const { tenant } = await platform.post<{ tenant: { id: string; name: string } }>('/tenants', body())
    made.current = true
    for (const kind of KINDS) {
      const p = pictures[kind]
      if (!p) continue
      try {
        await platform.put(`/tenants/${tenant.id}/theme/${kind}`, p.file)
      } catch {
        toast(t('wizard.pictureLost'), t('wizard.pictureLostText'), 'amber')
      }
    }
    reload()
    void go(`/tenants/${tenant.id}`)
  }

  function send() {
    if (step !== 'review') return next()
    if (made.current) return
    void submit.run(create, (e) => {
      const back = stepOf(e.fields)
      if (!back) return false
      setAt(STEPS.indexOf(back))
      submit.fail(e.fields, e.fields.planId ?? e.fields.modules ?? '')
      return true
    })
  }

  const screens: Record<(typeof STEPS)[number], () => ReactNode> = {
    category: () => (
      <>
        <p className="mb-4 text-sm text-slate-500">{t('wizard.categoryText')}</p>
        <div className="grid gap-4 md:grid-cols-3">
          {(['clinic', 'shop', 'hospital'] as const).map((c) => {
            const [Icon, tone] = CATEGORY[c]
            const on = c === 'hospital'
            return (
              <button key={c} type="button" disabled={!on} aria-pressed={on} className={`rounded-2xl border p-5 text-left transition ${on ? 'border-teal-500 ring-4 ring-teal-500/10' : 'border-slate-200 opacity-60 dark:border-slate-700'}`}>
                <span className={`grid h-11 w-11 place-items-center rounded-xl ${TONES[tone]}`}><Icon className="h-5 w-5" /></span>
                <p className="mt-3 font-semibold text-slate-900 dark:text-white">{t(`tenants.categories.${c}`)}</p><p className="mt-1 text-xs text-slate-500">{t(`plans.categories.${c}`)}</p>
                <p className="mt-3 text-[11px] text-slate-400">{on ? plans.map((p) => p.name).join(' · ') : t('wizard.later')}</p>
              </button>
            )
          })}
        </div>
      </>
    ),
    basics: () => (
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label={t('tenants.name')} required maxLength={100} placeholder="Sun Hospital" {...text('name')} onChange={(e) => set({ name: e.target.value, ...(own.slug ? {} : { slug: suggestSlug(e.target.value) }), ...(own.displayName ? {} : { displayName: e.target.value }) })} />
        <div>
          <Field label={t('tenants.slug')} required mono maxLength={30} autoCapitalize="none" autoComplete="off" spellCheck={false} placeholder="sun" hint={t('tenants.slugHint', { host: hostOf(d.slug.trim().toLowerCase() || 'sun') })} {...text('slug')} onChange={(e) => { setOwn({ ...own, slug: true }); set({ slug: e.target.value }) }} />
          <SlugHint slug={body().slug} />
        </div>
        <Field label={t('tenants.city')} required maxLength={100} placeholder="Kolkata" {...text('city')} />
        <Select label={t('tenants.state')} required options={[['', t('wizard.choose')], ...STATES.map((s): [string, string] => [s, s])]} {...text('state')} />
        <Field label={t('tenants.gstin')} mono maxLength={15} placeholder="19ABCDE1234F1Z5" hint={t('wizard.gstinHint')} {...text('gstin')} />
        <TextArea label={t('tenants.address')} rows={2} maxLength={300} full {...text('address')} />
      </div>
    ),
    plan: () => (
      <>
        <div className="mb-4 flex flex-wrap items-center gap-3">
          <p className="flex-1 text-sm text-slate-500">{t('wizard.planText')}</p>
          <Segmented label={t('wizard.cycle')} value={d.cycle} onChange={(cycle) => set({ cycle })} options={[['monthly', t('wizard.monthly')], ['yearly', t('wizard.yearly')]]} />
        </div>
        <div className="grid gap-4 md:grid-cols-3">
          {plans.map((p) => {
            const v = p.current!
            const paise = d.cycle === 'yearly' ? v.priceYear : v.priceMonth
            const n = (x: number | null) => x?.toLocaleString('en-IN') ?? t('plans.unlimited')
            return (
              <button key={p.id} type="button" aria-pressed={d.planId === p.id} onClick={() => set({ planId: p.id, ...(d.planId === p.id ? {} : { modules: {} }) })} className={`relative flex flex-col rounded-2xl border p-5 text-left transition ${d.planId === p.id ? 'border-teal-500 ring-4 ring-teal-500/10' : 'border-slate-200 hover:border-slate-300 dark:border-slate-700'}`}>
                {p.popular && <span className="absolute -top-2.5 right-4 rounded-full bg-amber-400 px-2 py-0.5 text-[10px] font-bold uppercase text-amber-950">{t('plans.mostPopular')}</span>}
                <p className="font-semibold text-slate-900 dark:text-white">{p.name}</p>
                <p className="mt-2"><span className="text-2xl font-bold tabular-nums">{paise === null ? t('plans.custom') : inr(paise)}</span>{paise !== null && <span className="text-sm text-slate-500"> / {t(`wizard.per.${d.cycle}`)}</span>}</p>
                <p className="mt-1 text-xs text-slate-500">{t('plans.branches', { n: n(v.limits.branches) })} · {t('plans.users', { n: n(v.limits.users) })} · {v.limits.storageGb === null ? t('plans.unlimited') : `${n(v.limits.storageGb)} GB`}</p>
                <p className="mt-3 text-xs text-slate-500">{t('plans.moduleCount', { n: v.modules.length })}</p>
              </button>
            )
          })}
        </div>
        {!plans.length && <Note tone="amber" icon={CircleX}>{t('plans.none')}</Note>}
        <div className="mt-5 grid gap-4 sm:grid-cols-2">
          <Select label={t('wizard.trial')} options={[0, 7, 14, 30].map((n) => [String(n), n ? t('wizard.days', { n }) : t('wizard.noTrial')])} value={String(d.trialDays)} onChange={(e) => set({ trialDays: Number(e.target.value) })} error={submit.fields.trialDays} />
        </div>
      </>
    ),
    modules: () => <ModuleEditor modules={list} manage category={t('tenants.categories.hospital')} onChange={(m) => { const { [m.key]: _, ...rest } = d.modules; set({ modules: m.override ? rest : { ...rest, [m.key]: !m.on } }) }} />,
    theme: () => (
      <ThemeEditor look={d} pictures={{ logo: pictures.logo?.url ?? '', background: pictures.background?.url ?? '', favicon: pictures.favicon?.url ?? '' }} errors={{ ...submit.fields, image: problem }} onProblem={setProblem} onPicture={picture} onLook={(change) => { if (change.displayName !== undefined) setOwn({ ...own, displayName: true }); set(change) }} />
    ),
    admin: () => (
      <>
        <p className="mb-4 text-sm text-slate-500">{t('wizard.adminText')}</p>
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label={t('wizard.adminName')} required maxLength={100} autoComplete="off" placeholder="Dr. Anita Sen" {...text('adminName')} />
          <Field label={t('wizard.adminPhone')} required mono maxLength={20} type="tel" autoComplete="off" placeholder="98300 12345" {...text('adminPhone')} />
          <Field label={t('wizard.adminEmail')} required full maxLength={254} type="email" autoComplete="off" placeholder="owner@hospital.com" hint={t('admins.emailHint')} {...text('adminEmail')} />
        </div>
        <div className="mt-4"><Note icon={ShieldCheck}>{t('wizard.adminNote')}</Note></div>
      </>
    ),
    review: () => {
      const on = list.filter((m) => m.on).length
      const trial = d.trialDays ? t('wizard.days', { n: d.trialDays }) : t('wizard.noTrial')
      return (
        <div className="grid gap-5 lg:grid-cols-2">
          <div className="space-y-4">
            <div className="flex items-center gap-3">
              <Logo size="h-12 w-12" tenant={{ name: d.name, theme: { displayName: d.displayName, primary: d.primary, accent: d.accent, logoUrl: pictures.logo?.url ?? '', faviconUrl: '', backgroundUrl: '' } }} />
              <div className="min-w-0"><p className="truncate text-lg font-semibold">{d.name}</p><p className="truncate text-sm text-slate-500">{hostOf(body().slug)} · {d.city}</p></div>
            </div>
            <Details items={[
              [t('tenants.category'), t('tenants.categories.hospital')], [t('wizard.steps.plan'), `${plan?.name} · ${t(`wizard.${d.cycle}Short`)}`],
              [t('wizard.price'), price == null ? t('plans.custom') : t('wizard.withGst', { price: inr(Math.round(price * 1.18)) })], [t('wizard.trial'), trial],
              [t('wizard.steps.admin'), d.adminName], [t('wizard.inviteTo'), d.adminEmail], [t('wizard.steps.modules'), t('wizard.enabled', { n: on })], [t('wizard.extras'), String(Object.values(d.modules).filter(Boolean).length)],
            ]} />
          </div>
          <div>
            <p className="mb-2 text-xs font-semibold uppercase tracking-wider text-slate-500">{t('wizard.will')}</p>
            <ul className="space-y-2 text-sm">
              {[t('wizard.willReserve', { host: hostOf(body().slug) }), t('wizard.willSeed'), t('wizard.willModules', { n: on }), ...(d.trialDays ? [t('wizard.willTrial', { n: d.trialDays })] : []), t('wizard.willInvite')].map((x) => <li key={x} className="flex gap-2"><Check className="mt-0.5 h-4 w-4 shrink-0 text-emerald-600" />{x}</li>)}
            </ul>
          </div>
        </div>
      )
    },
  }

  return (
    <section className={CARD}>
      <ol className="thin-scroll flex gap-1 overflow-x-auto border-b border-slate-100 px-4 py-3 dark:border-slate-800">
        {STEPS.map((s, k) => (
          <li key={s} aria-current={k === at ? 'step' : undefined} className={`flex shrink-0 items-center gap-2 rounded-xl px-2.5 py-1.5 text-xs font-semibold ${k === at ? 'bg-teal-50 text-teal-700 dark:bg-teal-500/10 dark:text-teal-300' : k < at ? 'text-emerald-600' : 'text-slate-400'}`}>
            <span className={`grid h-6 w-6 place-items-center rounded-full ${k < at ? 'bg-emerald-100 dark:bg-emerald-500/15' : k === at ? 'bg-teal-600 text-white' : 'bg-slate-100 dark:bg-slate-800'}`}>{k < at ? <Check className="h-3.5 w-3.5" /> : k + 1}</span>{t(`wizard.steps.${s}`)}
          </li>
        ))}
      </ol>
      <form ref={submit.form} noValidate onSubmit={(e) => { e.preventDefault(); send() }}>
        <div className="p-5">
          {screens[step]()}
          {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
        </div>
        <div className="flex items-center gap-2 rounded-b-2xl border-t border-slate-100 bg-slate-50/60 px-5 py-4 dark:border-slate-800 dark:bg-slate-800/30">
          {at > 0 && <Button icon={ArrowLeft} disabled={submit.busy} onClick={() => { submit.fail({}); setAt(at - 1) }}>{t('common.back')}</Button>}
          <span className="flex-1 text-xs text-slate-500">{t('wizard.progress', { n: at + 1, all: STEPS.length })}</span>
          <Button type="submit" kind="primary" size="h-10 px-5" disabled={submit.busy} icon={step === 'review' ? Rocket : ArrowRight}>{t(step === 'review' ? 'wizard.create' : 'login.continue')}</Button>
        </div>
      </form>
    </section>
  )
}

/** Says while typing whether the address is free. */
function SlugHint({ slug }: { slug: string }) {
  const { t } = useTranslation()
  const [known, setKnown] = useState<{ slug: string; problem: string }>()
  useEffect(() => {
    if (slug.length < 3) return
    let gone = false
    const timer = setTimeout(() => {
      platform.post('/tenants/check', { step: 'slug', slug }).then(() => '', (e) => (e instanceof ApiError ? e.fields.slug : undefined)).then((problem) => { if (!gone && problem !== undefined) setKnown({ slug, problem }) })
    }, 400)
    return () => { gone = true; clearTimeout(timer) }
  }, [slug])
  if (known?.slug !== slug || slug.length < 3) return null
  return (
    <span role="status" className={`mt-1 flex items-center gap-1 text-[11px] ${known.problem ? 'text-rose-600 dark:text-rose-400' : 'text-emerald-600 dark:text-emerald-400'}`}>
      {known.problem ? <CircleX className="h-3 w-3" /> : <CircleCheck className="h-3 w-3" />}{known.problem || t('wizard.free')}
    </span>
  )
}
