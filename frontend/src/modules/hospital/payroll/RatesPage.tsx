import { CircleX, Info, Plus, Settings2, Trash2, TriangleAlert } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { rupeesOf, today } from '../../../lib/money.ts'
import { Button, IconButton } from '../../../ui/Button.tsx'
import { CardHead, Note } from '../../../ui/display.tsx'
import { Field, Switch } from '../../../ui/form.tsx'
import { Page } from '../../../ui/Page.tsx'
import { Failed, Loading, NoAccess } from '../../../ui/states.tsx'
import { CARD } from '../../../ui/styles.ts'
import { hospital } from '../api.ts'
import { useSave } from '../hr/hr.ts'
import { can, useHospital, useMe } from '../session.ts'
import { limits, rateOf, showRate, tableError, useRates, wholeRupees, type Rates, type TableRow } from './payroll.ts'

const PCT = ['pfEmployee', 'pfEmployer', 'esiEmployee', 'esiEmployer', 'cess'] as const
const MONEY = ['pfCap', 'esiCap', 'stdDeduction', 'rebateUpTo'] as const
type Text = (typeof PCT)[number] | (typeof MONEY)[number]
type Tables = 'pt' | 'tds' | 'surcharge'
type Form = Record<Text, string> & Record<Tables, TableRow[]> & { pfOn: boolean; esiOn: boolean; ptOn: boolean; tdsOn: boolean; reviewedBy: string; reviewedOn: string }

export default function RatesPage() {
  const { t } = useTranslation()
  const me = useMe()
  const { name } = useHospital()
  const q = useRates()
  const crumbs: [string, string?][] = [[name, '/'], [t('hshell.payroll'), '/payroll'], [t('payroll.rates')]]
  if (!can(me, 'payroll:read')) return <Page title={t('payroll.rates')} crumbs={crumbs}><div className={CARD}><NoAccess /></div></Page>
  return (
    <Page title={t('payroll.rates')} sub={t('payroll.ratesSub')} crumbs={crumbs}>
      {q.data ? <RatesForm data={q.data} /> : <div className={CARD}>{q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />}</div>}
    </Page>
  )
}

const row = (upTo: number, value: string): TableRow => ({ upTo: upTo ? rupeesOf(upTo) : '', value })

function formOf(r: Rates, reviewedBy: string, reviewedOn: string): Form {
  const text = {} as Record<Text, string>
  for (const k of PCT) text[k] = showRate(r[k])
  for (const k of MONEY) text[k] = rupeesOf(r[k])
  return { ...text, pfOn: r.pfOn, esiOn: r.esiOn, ptOn: r.ptOn, tdsOn: r.tdsOn, reviewedBy, reviewedOn,
    pt: r.pt.map((x) => row(x.upTo, rupeesOf(x.amount))), tds: r.tds.map((x) => row(x.upTo, showRate(x.rate))), surcharge: r.surcharge.map((x) => row(x.upTo, showRate(x.rate))) }
}

function RatesForm({ data }: { data: { rates: Rates; reviewedBy: string; reviewedOn: string; canEdit: boolean } }) {
  const { t } = useTranslation()
  const me = useMe()
  const edit = data.canEdit && can(me, 'payroll:process')
  const { submit, save } = useSave(() => {})
  const [f, setF] = useState(() => formOf(data.rates, data.reviewedBy, data.reviewedOn))
  const [saved, setSaved] = useState(f)
  const changed = JSON.stringify(f) !== JSON.stringify(saved)
  const err = submit.fields
  const send = () => {
    const bad: Record<string, string> = {}
    for (const k of PCT) { const n = rateOf(f[k]); if (!(n >= 0 && n <= 10000)) bad[k] = t('payroll.err.percent') }
    for (const k of MONEY) if (Number.isNaN(wholeRupees(f[k]))) bad[k] = t('payroll.err.rupees')
    for (const [k, value, most] of [['pt', wholeRupees, 250000], ['tds', rateOf, 10000], ['surcharge', rateOf, 10000]] as const) {
      const e = tableError(f[k], value, most)
      if (e) bad[k] = t(`payroll.err.${e}`)
    }
    if (f.reviewedBy.trim() && !f.reviewedOn) bad.reviewedOn = t('payroll.err.when')
    if (!f.reviewedBy.trim() && f.reviewedOn) bad.reviewedBy = t('payroll.err.who')
    if (Object.keys(bad).length) return submit.fail(bad)
    const bands = (k: 'tds' | 'surcharge') => limits(f[k]).map((upTo, i) => ({ upTo, rate: rateOf(f[k][i].value) }))
    const rates: Rates = { pfOn: f.pfOn, esiOn: f.esiOn, ptOn: f.ptOn, tdsOn: f.tdsOn,
      pfEmployee: rateOf(f.pfEmployee), pfEmployer: rateOf(f.pfEmployer), esiEmployee: rateOf(f.esiEmployee), esiEmployer: rateOf(f.esiEmployer), cess: rateOf(f.cess),
      pfCap: wholeRupees(f.pfCap), esiCap: wholeRupees(f.esiCap), stdDeduction: wholeRupees(f.stdDeduction), rebateUpTo: wholeRupees(f.rebateUpTo),
      pt: limits(f.pt).map((upTo, i) => ({ upTo, amount: wholeRupees(f.pt[i].value) })), tds: bands('tds'), surcharge: bands('surcharge') }
    save(async () => { await hospital.put('/payroll/settings', { rates, reviewedBy: f.reviewedBy.trim(), reviewedOn: f.reviewedOn }); setSaved(f); return [t('payroll.ratesSaved'), t('payroll.ratesSavedText')] }, Settings2)
  }
  const text = (k: Text) => <Field key={k} label={t(`payroll.f.${k}`)} inputMode="decimal" value={f[k]} disabled={!edit} onChange={(e) => setF({ ...f, [k]: e.target.value })} error={err[k]} />
  const part = (on: 'pfOn' | 'esiOn' | 'ptOn' | 'tdsOn', children: React.ReactNode) => (
    <section className={CARD}>
      <CardHead title={t(`payroll.part.${on}`)} sub={t(`payroll.partSub.${on}`)} right={<Switch on={f[on]} disabled={!edit} onChange={(v) => setF({ ...f, [on]: v })} label={t(`payroll.part.${on}`)} />} />
      <div className="space-y-4 p-5">{children}</div>
    </section>
  )
  const table = (k: Tables) => <Limits name={t(`payroll.table.${k}`)} value={t(k === 'pt' ? 'payroll.amountRs' : 'payroll.percent')} rows={f[k]} error={err[k]} edit={edit} onChange={(rows) => setF({ ...f, [k]: rows })} />
  return (
    <form ref={submit.form} noValidate className="fade-in space-y-5" onSubmit={(e) => { e.preventDefault(); send() }}>
      {!data.reviewedBy && <Note tone="amber" icon={TriangleAlert}>{t('payroll.notReviewed')}</Note>}
      {!edit && <Note icon={Info}>{t('payroll.ratesReadOnly')}</Note>}
      <div className="grid items-start gap-5 xl:grid-cols-2">
        {part('pfOn', <div className="grid gap-4 sm:grid-cols-3">{text('pfEmployee')}{text('pfEmployer')}{text('pfCap')}</div>)}
        {part('esiOn', <div className="grid gap-4 sm:grid-cols-3">{text('esiEmployee')}{text('esiEmployer')}{text('esiCap')}</div>)}
        {part('ptOn', table('pt'))}
        {part('tdsOn', <>{table('tds')}<div className="grid gap-4 sm:grid-cols-3">{text('stdDeduction')}{text('rebateUpTo')}{text('cess')}</div>{table('surcharge')}</>)}
      </div>
      <section className={CARD}>
        <CardHead title={t('payroll.review')} sub={t('payroll.reviewSub')} />
        <div className="grid gap-4 p-5 sm:grid-cols-2">
          <Field label={t('payroll.reviewedBy')} maxLength={100} disabled={!edit} value={f.reviewedBy} onChange={(e) => setF({ ...f, reviewedBy: e.target.value })} error={err.reviewedBy} />
          <Field label={t('payroll.reviewedOn')} type="date" max={today()} disabled={!edit} value={f.reviewedOn} onChange={(e) => setF({ ...f, reviewedOn: e.target.value })} error={err.reviewedOn} />
        </div>
      </section>
      {submit.error && <Note tone="rose" icon={CircleX}>{submit.error}</Note>}
      {edit && <div className="flex justify-end"><Button kind="primary" type="submit" disabled={submit.busy || !changed}>{t('common.save')}</Button></div>}
    </form>
  )
}

/** Limits that rise; the last row is for everything above. */
function Limits({ name, value, rows, error, edit, onChange }: { name: string; value: string; rows: TableRow[]; error?: string; edit: boolean; onChange: (rows: TableRow[]) => void }) {
  const { t } = useTranslation()
  const set = (i: number, k: keyof TableRow, v: string) => onChange(rows.map((r, j) => (j === i ? { ...r, [k]: v } : r)))
  return (
    <fieldset>
      <legend className="mb-2 text-[13px] font-medium text-slate-700 dark:text-slate-300">{name}</legend>
      <div className="space-y-2">{rows.map((r, i) => {
        const last = i === rows.length - 1
        return (
          // Rows have no identity of their own, and every field is controlled.
          // oxlint-disable-next-line react/no-array-index-key
          <div key={i} className="grid grid-cols-[1fr_1fr_2.5rem] items-center gap-2">
            {last ? <span className="px-3 text-sm text-slate-500">{t('payroll.above')}</span>
              : <input className={`field ${error ? 'invalid' : ''}`} inputMode="numeric" disabled={!edit} aria-label={t('payroll.rowUpTo', { name, n: i + 1 })} placeholder={t('payroll.upTo')} value={r.upTo} onChange={(e) => set(i, 'upTo', e.target.value)} />}
            <input className={`field ${error ? 'invalid' : ''}`} inputMode="decimal" disabled={!edit} aria-label={t('payroll.rowValue', { name, n: i + 1, value })} placeholder={value} value={r.value} onChange={(e) => set(i, 'value', e.target.value)} />
            {edit && !last && <IconButton icon={Trash2} label={t('payroll.dropRow', { name, n: i + 1 })} onClick={() => onChange(rows.filter((_, j) => j !== i))} />}
          </div>
        )
      })}</div>
      {error && <p role="alert" className="mt-1 text-xs font-medium text-rose-600 dark:text-rose-400">{error}</p>}
      {edit && rows.length < 12 && <div className="mt-2"><Button size="h-8 px-3" icon={Plus} aria-label={t('payroll.addRowTo', { name })} onClick={() => onChange([...rows.slice(0, -1), { upTo: '', value: '' }, ...rows.slice(-1)])}>{t('payroll.addRow')}</Button></div>}
    </fieldset>
  )
}
