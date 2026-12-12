import { useQueryClient } from '@tanstack/react-query'
import { Plus, Receipt, TriangleAlert, X } from 'lucide-react'
import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Button, IconButton } from '../../../ui/Button.tsx'
import { Note, Table } from '../../../ui/display.tsx'
import { Field, Select, Switch } from '../../../ui/form.tsx'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { hospital } from '../api.ts'
import { Loader, Saving } from './SettingsPage.tsx'
import { bpToPercent, useTax, type Tax } from './settings.ts'

type Line = { id: number; ruleId: string | null; service: string; code: string; exempt: boolean; rate: string }

export function BillingTab() {
  const q = useTax()
  return <Loader q={q}>{(d) => <BillingForm data={d} />}</Loader>
}

const cell = 'field !h-9'

function BillingForm({ data }: { data: Tax }) {
  const { t } = useTranslation()
  const queries = useQueryClient()
  const submit = useSubmit()
  const [lines, setLines] = useState<Line[]>(() => data.rules.map((r, i) => ({ id: i, ruleId: r.id, service: r.service, code: r.code, exempt: r.exempt, rate: r.exempt ? '' : bpToPercent(r.rateBp) })))
  const [prefix, setPrefix] = useState(data.invoicePrefix)
  const [rounding, setRounding] = useState<string>(data.rounding)
  const [fy, setFy] = useState(String(data.fyStart))
  const change = (id: number, part: Partial<Line>) => setLines(lines.map((l) => l.id === id ? { ...l, ...part } : l))
  const f = submit.fields
  const err = (i: number, k: string) => f[`rules.${i}.${k}`]

  const send = (e: FormEvent) => {
    e.preventDefault()
    void submit.run(async () => {
      const r = await hospital.put<Tax>('/settings/tax', {
        rules: lines.map((l) => ({ id: l.ruleId, service: l.service, code: l.code, exempt: l.exempt, rate: l.exempt ? '' : l.rate })),
        invoicePrefix: prefix, rounding, fyStart: Number(fy),
      })
      queries.setQueryData(['settings', 'tax'], r)
      void queries.invalidateQueries({ queryKey: ['setup'] })
      setPrefix(r.invoicePrefix)
      // New rules now have ids: the next save must keep them.
      setLines(r.rules.map((x, i) => ({ id: i, ruleId: x.id, service: x.service, code: x.code, exempt: x.exempt, rate: x.exempt ? '' : bpToPercent(x.rateBp) })))
      toast(t('hset.taxSaved'), t('hset.taxSavedText'), 'teal', Receipt)
    })
  }

  return (
    <form ref={submit.form} onSubmit={send} noValidate>
      {!data.reviewed && <div className="mb-4"><Note tone="amber" icon={TriangleAlert}>{t('hset.taxDefaults')}</Note></div>}
      <Table<Line> rowKey={(l) => String(l.id)} rows={lines} minWidth="640px" empty={t('hset.noRules')} columns={[
        { head: t('hset.service'), cell: (l) => { const i = lines.indexOf(l); return <><input aria-label={t('hset.service')} className={`${cell} ${err(i, 'service') ? 'invalid' : ''}`} value={l.service} maxLength={80} onChange={(e) => change(l.id, { service: e.target.value })} />{err(i, 'service') && <p className="mt-1 text-xs text-rose-600">{err(i, 'service')}</p>}</> } },
        { head: t('hset.code'), cell: (l) => { const i = lines.indexOf(l); return <><input aria-label={t('hset.code')} className={`${cell} w-28 font-mono ${err(i, 'code') ? 'invalid' : ''}`} value={l.code} inputMode="numeric" maxLength={8} onChange={(e) => change(l.id, { code: e.target.value })} />{err(i, 'code') && <p className="mt-1 text-xs text-rose-600">{err(i, 'code')}</p>}</> } },
        { head: t('hset.exempt'), cell: (l) => <Switch on={l.exempt} label={`${t('hset.exempt')}: ${l.service}`} onChange={(on) => change(l.id, { exempt: on })} /> },
        { head: t('hset.rate'), cell: (l) => {
          const i = lines.indexOf(l)
          if (l.exempt) return <span className="font-semibold">{t('hset.exemptRate')}</span>
          return <><div className="flex items-center gap-1"><input aria-label={`${t('hset.rate')}: ${l.service}`} className={`${cell} w-20 ${err(i, 'rate') ? 'invalid' : ''}`} value={l.rate} inputMode="decimal" onChange={(e) => change(l.id, { rate: e.target.value })} /><span className="text-slate-400">%</span></div>{err(i, 'rate') && <p className="mt-1 text-xs text-rose-600">{err(i, 'rate')}</p>}</>
        } },
        { head: '', right: true, cell: (l) => <IconButton icon={X} label={t('hset.removeRule', { name: l.service })} onClick={() => setLines(lines.filter((x) => x.id !== l.id))} /> },
      ]} />
      {f.rules && <p className="mt-2 text-xs text-rose-600">{f.rules}</p>}
      <div className="mt-3">
        <Button icon={Plus} size="h-8 px-3" disabled={lines.length >= 50} onClick={() => setLines([...lines, { id: Math.max(0, ...lines.map((l) => l.id)) + 1, ruleId: null, service: '', code: '', exempt: false, rate: '' }])}>{t('hset.addRule')}</Button>
      </div>
      <div className="mt-4 grid gap-4 sm:grid-cols-3">
        <Field label={t('hset.prefix')} mono value={prefix} maxLength={10} onChange={(e) => setPrefix(e.target.value.toUpperCase())} error={f.invoicePrefix} />
        <Select label={t('hset.rounding')} value={rounding} onChange={(e) => setRounding(e.target.value)} error={f.rounding} options={[['rupee', t('hset.roundRupee')], ['none', t('hset.roundNone')]]} />
        <Select label={t('hset.fy')} value={fy} onChange={(e) => setFy(e.target.value)} error={f.fyStart} options={[['4', t('hset.april')], ['1', t('hset.january')]]} />
      </div>
      <div className="mt-4 grid gap-4"><Saving submit={submit} label={t('hset.saveTax')} /></div>
    </form>
  )
}
