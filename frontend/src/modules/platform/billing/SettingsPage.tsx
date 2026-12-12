import { CircleX, Info, Receipt, Save, UserCheck } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { fmtDate } from '../../../lib/date.ts'
import { Button } from '../../../ui/Button.tsx'
import { CardHead, Note } from '../../../ui/display.tsx'
import { Field, Select, Switch, TextArea } from '../../../ui/form.tsx'
import { Page } from '../../../ui/Page.tsx'
import { Failed, Loading, NoAccess } from '../../../ui/states.tsx'
import { CARD } from '../../../ui/styles.ts'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { useQueryClient } from '@tanstack/react-query'
import { platform } from '../api.ts'
import { useCan } from '../session.ts'
import { useSettings, type Settings } from './billing.ts'
import type { Checker } from './payments.ts'
import { inr } from '../../../lib/money.ts'

const blank: Settings = { legalName: '', gstin: '', state: '', address: '', email: '', invoicePrefix: 'HMS' }

/** No demo screen: Doc 08 §3 lists Settings as planned. Built from the kit. */
export default function SettingsPage() {
  const { t } = useTranslation()
  const view = useCan('console:view')
  const { data, isError, refetch } = useSettings()
  return (
    <Page title={t('invoicing.title')} sub={t('invoicing.sub')} crumbs={[[t('shell.platform'), '/'], [t('invoicing.title')]]}>
      <div className={`${CARD} max-w-3xl`}>
        {!view ? <NoAccess /> : !data ? (isError ? <Failed onRetry={() => void refetch()} /> : <Loading />) : <Form saved={data.settings} states={data.states} />}
      </div>
      {view && data && <div className={`${CARD} mt-5 max-w-3xl`}><MakerChecker checker={data.makerChecker} limit={data.approvalAbovePaise} /></div>}
    </Page>
  )
}

/** Like the server's, so a mistake shows before saving. */
const fyNow = () => {
  const d = new Date()
  const y = d.getMonth() < 3 ? d.getFullYear() - 1 : d.getFullYear()
  return `${String(y % 100).padStart(2, '0')}-${String((y + 1) % 100).padStart(2, '0')}`
}

function Form({ saved, states }: { saved: Settings | null; states: string[] }) {
  const { t } = useTranslation()
  const edit = useCan('settings:manage')
  const queries = useQueryClient()
  const submit = useSubmit()
  const [v, setV] = useState<Settings>(saved ?? blank)
  const set = (k: keyof Settings) => (e: { target: { value: string } }) => setV({ ...v, [k]: e.target.value })
  const prefix = v.invoicePrefix.trim().toUpperCase() || 'HMS'

  const save = () => void submit.run(async () => {
    const { settings } = await platform.put<{ settings: Settings }>('/settings/invoicing', {
      legalName: v.legalName, gstin: v.gstin, state: v.state, address: v.address, email: v.email, invoicePrefix: v.invoicePrefix,
    })
    void queries.invalidateQueries({ queryKey: ['settings', 'invoicing'] })
    setV(settings)
    toast(t('invoicing.saved'), t('invoicing.savedText'), 'teal', Save)
  })

  return (
    <form ref={submit.form} noValidate onSubmit={(e) => { e.preventDefault(); save() }}>
      <CardHead title={t('invoicing.seller')} sub={saved?.updatedAt ? t('invoicing.lastSaved', { name: saved.byName, date: fmtDate(saved.updatedAt) }) : t('invoicing.notSet')} />
      <fieldset disabled={!edit || submit.busy} className="grid gap-4 p-5 sm:grid-cols-2">
        {!saved && <div className="sm:col-span-2"><Note tone="amber" icon={Info}>{t('invoicing.needed')}</Note></div>}
        <Field label={t('invoicing.legalName')} required full maxLength={150} autoComplete="organization" value={v.legalName} onChange={set('legalName')} error={submit.fields.legalName} />
        <Field label={t('invoicing.gstin')} required mono maxLength={15} autoCapitalize="characters" spellCheck={false} value={v.gstin} onChange={set('gstin')} error={submit.fields.gstin} hint={t('invoicing.gstinHint')} />
        <Select label={t('invoicing.state')} required value={v.state} onChange={set('state')} error={submit.fields.state} options={[['', t('invoicing.chooseState')], ...states.map((s): [string, string] => [s, s])]} />
        <TextArea label={t('invoicing.address')} required full rows={3} maxLength={300} value={v.address} onChange={set('address')} error={submit.fields.address} />
        <Field label={t('invoicing.email')} type="email" maxLength={254} value={v.email} onChange={set('email')} error={submit.fields.email} hint={t('invoicing.emailHint')} />
        <Field label={t('invoicing.prefix')} required mono maxLength={8} autoCapitalize="characters" spellCheck={false} value={v.invoicePrefix} onChange={set('invoicePrefix')} error={submit.fields.invoicePrefix}
          hint={<>{t('invoicing.prefixHint')} <span className="font-mono">{prefix}/{fyNow()}/00001</span></>} />
      </fieldset>
      <div className="space-y-3 border-t border-slate-100 px-5 py-4 dark:border-slate-800">
        {submit.error && <Note tone="rose" icon={CircleX}>{submit.error}</Note>}
        <div className="flex flex-wrap items-center gap-3">
          <p className="flex flex-1 items-center gap-1.5 text-xs text-slate-500 dark:text-slate-400"><Receipt className="h-3.5 w-3.5" />{t('invoicing.rule')}</p>
          {edit ? <Button kind="primary" type="submit" icon={Save} disabled={submit.busy}>{t('invoicing.save')}</Button> : <span className="text-xs text-slate-500">{t('invoicing.ownerOnly')}</span>}
        </div>
      </div>
    </form>
  )
}

/** G14: on unless an Owner switches it off; it works only with two people who can approve. */
function MakerChecker({ checker, limit }: { checker: Checker; limit: number }) {
  const { t } = useTranslation()
  const edit = useCan('settings:manage')
  const queries = useQueryClient()
  const submit = useSubmit()
  const flip = (on: boolean) => void submit.run(async () => {
    await platform.put('/settings/payments', { makerChecker: on })
    void queries.invalidateQueries({ queryKey: ['settings', 'invoicing'] })
    void queries.invalidateQueries({ queryKey: ['payments'] })
    toast(t('pay.makerCheckerSaved'), t('pay.makerCheckerOwners'), 'amber', UserCheck)
  })
  return (
    <>
      <CardHead title={t('pay.makerChecker')} sub={t('pay.makerCheckerText', { limit: inr(limit) })} />
      <div className="space-y-3 p-5">
        <div className="flex items-center justify-between rounded-xl border border-slate-200 p-3 dark:border-slate-700">
          <span className="text-sm font-medium">{t('pay.makerCheckerOn')}<span className="block text-xs font-normal text-slate-500">{t(checker.works ? 'pay.makerCheckerWorks' : 'pay.makerCheckerIdle', { n: checker.eligible })}</span></span>
          <Switch on={checker.wanted} disabled={!edit || submit.busy} label={t('pay.makerCheckerOn')} onChange={flip} />
        </div>
        {submit.error && <Note tone="rose" icon={CircleX}>{submit.error}</Note>}
      </div>
    </>
  )
}
