import { CircleX, Layers } from 'lucide-react'
import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Note } from '../../../ui/display.tsx'
import { Field } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { platform } from '../api.ts'
import { byGroup, useReloadPlans, type Category, type Module, type Plan } from './plans.ts'

const LIMITS = ['branches', 'users', 'storageGb'] as const
const rupees = (paise: number | null | undefined) => (paise == null ? '' : String(paise / 100))
/** Whole numbers only: NaN for anything else, null for nothing. */
const whole = (s: string) => (s.trim() === '' ? null : /^\d{1,9}$/.test(s.trim()) ? Number(s) : NaN)

/** Adds a plan, or edits one: either way it is a draft until published. */
export function PlanForm({ plan, category, modules, onClose }: { plan?: Plan; category: Category; modules: Module[]; onClose: () => void }) {
  const { t } = useTranslation()
  const id = useId()
  const submit = useSubmit()
  const reload = useReloadPlans()
  const start = plan?.draft ?? plan?.current
  const [name, setName] = useState('')
  const [custom, setCustom] = useState(!!start && start.priceMonth === null)
  const [prices, setPrices] = useState({ priceMonth: rupees(start?.priceMonth), priceYear: rupees(start?.priceYear) })
  const [limits, setLimits] = useState(() => Object.fromEntries(LIMITS.map((l) => [l, start?.limits[l] == null ? '' : String(start.limits[l])])) as Record<(typeof LIMITS)[number], string>)
  const offered = modules.filter((m) => !m.core && m.offers[category] !== 'no')
  const [chosen, setChosen] = useState(() => new Set(start?.modules ?? []))

  const toggle = (key: string) => setChosen((was) => {
    const next = new Set(was)
    if (!next.delete(key)) next.add(key)
    return next
  })

  const send = () => {
    const bad: Record<string, string> = {}
    const body: Record<string, unknown> = { modules: offered.filter((m) => chosen.has(m.key)).map((m) => m.key) }
    if (!plan) {
      body.category = category
      body.name = name.trim()
      if (!name.trim()) bad.name = t('common.required')
    }
    for (const p of ['priceMonth', 'priceYear'] as const) {
      const n = custom ? null : whole(prices[p])
      if (!custom && !n) bad[p] = n === null ? t('common.required') : t('plans.wholeRupees')
      body[p] = n === null ? null : n * 100
    }
    for (const l of LIMITS) {
      const n = whole(limits[l])
      if (n !== null && !n) bad[l] = t('plans.wholeLimit')
      body[l] = n
    }
    if (!(body.modules as string[]).length) bad.modules = t('plans.chooseModules')
    if (Object.keys(bad).length) return submit.fail(bad)
    void submit.run(async () => {
      await (plan ? platform.put(`/plans/${plan.id}/draft`, body) : platform.post('/plans', body))
      toast(t('plans.draftSaved'), t('plans.draftSavedText'))
      reload()
      onClose()
    })
  }

  return (
    <Modal title={plan ? t('plans.editTitle', { name: plan.name }) : t('plans.addTitle')} sub={t('plans.formSub')} icon={Layers} size="max-w-3xl" ok={t('plans.saveDraft')} submit={submit} onSubmit={send} onClose={onClose}>
      <div className="space-y-5">
        {!plan && <Field label={t('plans.name')} required maxLength={60} value={name} onChange={(e) => setName(e.target.value)} error={submit.fields.name} />}
        <div>
          <label className="mb-3 flex items-center gap-2 text-[13px] font-medium">
            <input type="checkbox" checked={custom} onChange={(e) => setCustom(e.target.checked)} className="h-4 w-4 rounded text-teal-600" />{t('plans.customPrice')}
          </label>
          {!custom && (
            <div className="grid gap-4 sm:grid-cols-2">
              {(['priceMonth', 'priceYear'] as const).map((p) => (
                <Field key={p} label={t(`plans.${p}`)} hint={t('plans.beforeGst')} required inputMode="numeric" maxLength={9} value={prices[p]} onChange={(e) => setPrices({ ...prices, [p]: e.target.value })} error={submit.fields[p]} />
              ))}
            </div>
          )}
        </div>
        <div className="grid gap-4 sm:grid-cols-3">
          {LIMITS.map((l) => (
            <Field key={l} label={t(`plans.limit.${l}`)} hint={t('plans.blankUnlimited')} inputMode="numeric" maxLength={6} value={limits[l]} onChange={(e) => setLimits({ ...limits, [l]: e.target.value })} error={submit.fields[l]} />
          ))}
        </div>
        <fieldset aria-describedby={submit.fields.modules ? `${id}-err` : undefined}>
          <legend className="mb-1.5 text-[13px] font-medium text-slate-700 dark:text-slate-300">{t('plans.modules')}</legend>
          <p className="mb-2 text-xs text-slate-500">{t('plans.coreAlways')}</p>
          {submit.fields.modules && <p id={`${id}-err`} role="alert" className="mb-2 text-xs font-medium text-rose-600 dark:text-rose-400">{submit.fields.modules}</p>}
          <div className="grid gap-4 sm:grid-cols-2">
            {byGroup(offered).map(([group, mods]) => (
              <div key={group} className="rounded-2xl border border-slate-200 dark:border-slate-700">
                <p className="border-b border-slate-100 px-4 py-2.5 text-xs font-semibold uppercase tracking-wider text-slate-500 dark:border-slate-800">{group}</p>
                <div className="space-y-1 p-3">
                  {mods.map((m) => (
                    <label key={m.key} className="flex cursor-pointer items-center gap-2 rounded-lg px-1 py-1 text-[13px]">
                      <input type="checkbox" checked={chosen.has(m.key)} onChange={() => toggle(m.key)} className="h-4 w-4 rounded text-teal-600" />{m.name}
                    </label>
                  ))}
                </div>
              </div>
            ))}
          </div>
        </fieldset>
        {submit.error && <Note tone="rose" icon={CircleX}>{submit.error}</Note>}
      </div>
    </Modal>
  )
}
