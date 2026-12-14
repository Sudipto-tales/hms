import { useQueryClient } from '@tanstack/react-query'
import { CircleCheck, CircleX, Download, EyeOff, FlaskRound, Pencil, Plus, Search, Trash2, Upload } from 'lucide-react'
import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ApiError } from '../../../lib/api.ts'
import { inr } from '../../../lib/money.ts'
import { Button, IconButton } from '../../../ui/Button.tsx'
import { Badge, Note } from '../../../ui/display.tsx'
import { Field, Select, Switch } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { Page } from '../../../ui/Page.tsx'
import { Empty, Failed, Loading, NoAccess } from '../../../ui/states.tsx'
import { CARD } from '../../../ui/styles.ts'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { importProblems } from '../settings/settings.ts'
import { hospital } from '../api.ts'
import { can, useHospital, useMe } from '../session.ts'
import { MAX_PARAMS, MAX_RANGES, SAMPLES, blankParam, blankRange, bodyOf, checkTest, formOf, rangeText, useCatalogue, type Form, type Param, type Range, type Service, type Test } from './lab.ts'

const MAX_CSV = 1 << 20

/** No demo screen for the lab's test list: built from the kit like the item list (demo pages-shop tabItems). */
export default function TestsPage() {
  const { t } = useTranslation()
  const me = useMe()
  const { name } = useHospital()
  const crumbs: [string, string?][] = [[name, '/'], [t('hshell.lab'), '/lab'], [t('hshell.labTests')]]
  if (!can(me, 'lab:setup')) return <Page title={t('hshell.labTests')} crumbs={crumbs}><div className={CARD}><NoAccess /></div></Page>
  return <Page title={t('hshell.labTests')} sub={t('labt.sub')} crumbs={crumbs}><Loaded /></Page>
}

function Loaded() {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const q = useCatalogue()
  const [needle, setNeedle] = useState('')
  const [editing, setEditing] = useState<Test | 'new' | null>(null)
  const [problems, setProblems] = useState<{ message: string; rows: ReturnType<typeof importProblems> } | null>(null)
  const [busy, setBusy] = useState('')
  const picker = useRef<HTMLInputElement>(null)
  if (!q.data) return <div className={CARD}>{q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />}</div>
  const { tests, services } = q.data
  const n = needle.trim().toLowerCase()
  const list = tests.filter((x) => !n || `${x.code} ${x.name} ${x.section}`.toLowerCase().includes(n))
  const service = (id: string) => services.find((s) => s.id === id)

  const upload = async (file: File) => {
    if (busy) return
    setProblems(null)
    if (file.size > MAX_CSV) return toast(t('labt.tooBig'), '', 'rose', CircleX)
    setBusy('upload')
    try {
      const r = await hospital.post<{ tests: number; added: number; updated: number }>('/lab/catalogue/import', new Blob([file], { type: 'text/csv' }))
      toast(t('labt.imported'), t('labt.importedText', { added: r.added, updated: r.updated }), 'teal', Upload)
    } catch (e) {
      if (e instanceof ApiError && e.code === 'csv_invalid') setProblems({ message: e.message, rows: importProblems(e.fields) })
      else toast(e instanceof ApiError ? e.message : t('common.serverError'), '', 'rose', CircleX)
    } finally {
      setBusy('')
      void qc.invalidateQueries({ queryKey: ['lab'] })
    }
  }
  const download = async () => {
    if (busy) return
    setBusy('download')
    try {
      const blob = await hospital.file('/lab/catalogue/export')
      const a = document.createElement('a')
      a.href = URL.createObjectURL(blob)
      a.download = 'lab-tests.csv'
      a.click()
      URL.revokeObjectURL(a.href)
    } catch (e) {
      toast(e instanceof ApiError ? e.message : t('common.serverError'), '', 'rose', CircleX)
    } finally {
      setBusy('')
    }
  }

  return (
    <div className="fade-in space-y-5">
      {problems && (
        <div className="rounded-xl border border-rose-200 bg-rose-50 p-4 text-sm dark:border-rose-500/30 dark:bg-rose-500/10" role="alert">
          <p className="mb-2 font-semibold text-rose-700 dark:text-rose-300">{problems.message}</p>
          <ul className="space-y-1 text-rose-700 dark:text-rose-300">
            {problems.rows.map((p) => <li key={`${p.row}.${p.column}`}>{t('items.problem', { row: p.row, column: p.column })} {p.problem}</li>)}
          </ul>
        </div>
      )}
      {services.length === 0 && <Note tone="amber" icon={FlaskRound}>{t('labt.noServices')}</Note>}
      <div className={CARD}>
        <div className="flex flex-wrap items-center gap-2 border-b border-slate-100 px-4 py-3 dark:border-slate-800">
          <div className="relative min-w-[200px] flex-1 sm:max-w-xs">
            <Search className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-slate-400" />
            <input type="search" value={needle} onChange={(e) => setNeedle(e.target.value)} placeholder={t('labt.search')} className="adm-select w-full !pl-9" aria-label={t('labt.search')} maxLength={60} />
          </div>
          <span className="flex-1" />
          <input ref={picker} type="file" accept=".csv,text/csv" className="hidden" aria-label={t('items.import')} onChange={(e) => { const f = e.target.files?.[0]; e.target.value = ''; if (f) void upload(f) }} />
          <Button icon={Upload} disabled={!!busy} onClick={() => picker.current?.click()}>{t('items.import')}</Button>
          <Button icon={Download} disabled={!!busy} onClick={() => void download()}>{t(tests.length ? 'items.export' : 'labt.template')}</Button>
          <Button kind="primary" icon={Plus} disabled={!services.length} onClick={() => setEditing('new')}>{t('labt.add')}</Button>
        </div>
        <div className="relative overflow-x-auto thin-scroll">
          <table className="w-full min-w-[820px] text-left text-sm">
            <thead className="text-[11px] uppercase tracking-wider text-slate-500 dark:text-slate-400">
              <tr className="border-b border-slate-100 dark:border-slate-800">
                {[t('labt.col.test'), t('labt.col.sample'), t('labt.col.lines'), t('labt.col.price'), t('labt.col.status')].map((h, i) => <th key={h} className={`${i ? 'px-3' : 'px-5'} py-3 font-semibold`}>{h}</th>)}
                <th className="px-5 py-3"><span className="sr-only">{t('items.col.actions')}</span></th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-100 dark:divide-slate-800">
              {list.map((x) => {
                const s = service(x.tariffId)
                return (
                  <tr key={x.id} className={`transition hover:bg-slate-50 dark:hover:bg-slate-800/40 ${x.active ? '' : 'opacity-60'}`}>
                    <td className="px-5 py-3"><p className="font-medium text-slate-900 dark:text-white">{x.name}</p><p className="text-xs text-slate-500 dark:text-slate-400">{x.code} · {x.section} · {t('labt.tat', { n: x.tatHours })}</p></td>
                    <td className="px-3 py-3">{t(`lab.sample.${x.sample}` as 'lab.sample.blood')}</td>
                    <td className="max-w-xs px-3 py-3 text-xs text-slate-600 dark:text-slate-300">{x.parameters.slice(0, 3).map((p) => <span key={p.name} className="block truncate"><b>{p.name}</b> {rangeText(p)} {p.unit}</span>)}
                      {x.parameters.length > 3 && <span className="text-slate-400">{t('labt.moreLines', { n: x.parameters.length - 3 })}</span>}</td>
                    <td className="px-3 py-3 tabular-nums">{s ? <>{inr(s.pricePaise)}<span className="block text-xs text-slate-500">{s.code}{!s.active && ` · ${t('labt.serviceOff')}`}</span></> : '—'}</td>
                    <td className="px-3 py-3">{x.active ? <Badge tone="emerald" icon={CircleCheck}>{t('items.active')}</Badge> : <Badge tone="slate" icon={EyeOff}>{t('items.inactive')}</Badge>}</td>
                    <td className="px-5 py-3"><div className="flex justify-end"><IconButton icon={Pencil} label={t('items.edit', { name: x.name })} onClick={() => setEditing(x)} /></div></td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        </div>
        {list.length === 0 && (tests.length === 0
          ? <Empty icon={FlaskRound} tone="violet" title={t('labt.none')} text={t('labt.noneText')} />
          : <div className="px-5 py-12 text-center text-sm text-slate-500">{t('items.noMatch')}</div>)}
      </div>
      <p className="text-xs text-slate-500">{t('labt.csvHelp')}</p>
      {editing && <TestDialog test={editing === 'new' ? null : editing} services={services} onClose={() => setEditing(null)} />}
    </div>
  )
}

function RangeRow({ r, k, errors, onChange, onDrop }: { r: Range; k: string; errors: Record<string, string>; onChange: (r: Partial<Range>) => void; onDrop?: () => void }) {
  const { t } = useTranslation()
  const box = (name: keyof Range, label: string, ph = '') => (
    <input className={`field !h-9 ${errors[k + name] ? 'invalid' : ''}`} aria-label={label} aria-invalid={!!errors[k + name]} title={errors[k + name] || label} placeholder={ph || label}
      maxLength={12} inputMode={name.startsWith('age') ? 'text' : 'decimal'} value={r[name]} onChange={(e) => onChange({ [name]: e.target.value })} />
  )
  const err = ['sex', 'ageFrom', 'ageTo', 'low', 'high', 'critLow', 'critHigh'].map((n) => errors[k + n]).find(Boolean)
  return (
    <div>
      <div className="grid grid-cols-4 gap-1.5 sm:grid-cols-[90px_repeat(6,minmax(0,1fr))_32px]">
        <select className="field !h-9" aria-label={t('labt.f.sex')} value={r.sex} onChange={(e) => onChange({ sex: e.target.value as Range['sex'] })}>
          <option value="">{t('labt.f.anySex')}</option><option value="F">{t('labt.f.female')}</option><option value="M">{t('labt.f.male')}</option>
        </select>
        {box('ageFrom', t('labt.f.ageFrom'), t('labt.f.ageFromPh'))}
        {box('ageTo', t('labt.f.ageTo'), t('labt.f.ageToPh'))}
        {box('low', t('labt.f.low'))}
        {box('high', t('labt.f.high'))}
        {box('critLow', t('labt.f.critLow'))}
        {box('critHigh', t('labt.f.critHigh'))}
        {onDrop ? <IconButton icon={Trash2} label={t('labt.f.dropRange')} onClick={onDrop} /> : <span />}
      </div>
      {err && <p className="mt-1 text-xs font-medium text-rose-600 dark:text-rose-400">{err}</p>}
    </div>
  )
}

function ParamCard({ p, i, errors, onChange, onDrop }: { p: Param; i: number; errors: Record<string, string>; onChange: (p: Partial<Param>) => void; onDrop?: () => void }) {
  const { t } = useTranslation()
  const k = `parameters.${i}.`
  const setRange = (j: number, part: Partial<Range>) => onChange({ ranges: p.ranges.map((r, n) => (n === j ? { ...r, ...part } : r)) })
  return (
    <div className="rounded-xl border border-slate-200 p-3 dark:border-slate-700">
      <div className="grid grid-cols-12 items-start gap-2">
        <div className="col-span-12 sm:col-span-5"><Field label={t('labt.f.line', { n: i + 1 })} required maxLength={80} placeholder="Haemoglobin" value={p.name} onChange={(e) => onChange({ name: e.target.value })} error={errors[k + 'name']} /></div>
        <div className="col-span-5 sm:col-span-3"><Field label={t('labt.f.unit')} maxLength={20} placeholder="g/dL" value={p.unit} onChange={(e) => onChange({ unit: e.target.value })} error={errors[k + 'unit']} /></div>
        <div className="col-span-5 sm:col-span-3"><Select label={t('labt.f.kind')} value={p.kind} onChange={(e) => onChange({ kind: e.target.value as Param['kind'], ranges: p.ranges.length ? p.ranges : [blankRange()] })}
          options={[['number', t('labt.f.number')], ['text', t('labt.f.text')]]} /></div>
        <div className="col-span-2 flex justify-end pt-6 sm:col-span-1">{onDrop && <IconButton icon={Trash2} label={t('labt.f.dropLine', { n: i + 1 })} onClick={onDrop} />}</div>
      </div>
      {p.kind === 'text'
        ? <div className="mt-2"><Field label={t('labt.f.normal')} maxLength={40} placeholder="Negative" value={p.normal} onChange={(e) => onChange({ normal: e.target.value })} error={errors[k + 'normal']} /></div>
        : <div className="mt-3 space-y-1.5">
            <p className="text-xs text-slate-500">{t('labt.f.rangesHelp')}</p>
            {p.ranges.map((r, j) => <RangeRow key={j} r={r} k={`${k}ranges.${j}.`} errors={errors} onChange={(part) => setRange(j, part)}
              onDrop={p.ranges.length > 1 ? () => onChange({ ranges: p.ranges.filter((_, n) => n !== j) }) : undefined} />)}
            {errors[k + 'ranges'] && <p className="text-xs font-medium text-rose-600 dark:text-rose-400">{errors[k + 'ranges']}</p>}
            {p.ranges.length < MAX_RANGES && <Button icon={Plus} size="h-8 px-3" onClick={() => onChange({ ranges: [...p.ranges, blankRange()] })}>{t('labt.f.addRange')}</Button>}
          </div>}
    </div>
  )
}

function TestDialog({ test: x, services, onClose }: { test: Test | null; services: Service[]; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const submit = useSubmit()
  const [f, setF] = useState<Form>(() => formOf(x))
  const set = <K extends keyof Form>(k: K, v: Form[K]) => setF((old) => ({ ...old, [k]: v }))
  const setParam = (i: number, part: Partial<Param>) => set('parameters', f.parameters.map((p, j) => (j === i ? { ...p, ...part } : p)))
  const e = submit.fields

  const send = () => {
    const bad = checkTest(f)
    if (Object.keys(bad).length) return submit.fail(Object.fromEntries(Object.entries(bad).map(([k, v]) => [k, t(v as 'common.required')])))
    void submit.run(async () => {
      const body = bodyOf(f)
      if (x) await hospital.put(`/lab/catalogue/${x.id}`, body)
      else await hospital.post('/lab/catalogue', body)
      void qc.invalidateQueries({ queryKey: ['lab'] })
      toast(t(x ? 'labt.saved' : 'labt.added'), body.name, 'teal', FlaskRound)
      onClose()
    }, (err) => {
      if (err.code === 'code_taken') { submit.fail({ code: err.message }); return true }
    })
  }
  return (
    <Modal title={x ? t('items.edit', { name: x.name }) : t('labt.add')} icon={FlaskRound} tone="violet" size="max-w-3xl" ok={x ? t('common.save') : t('labt.add')} submit={submit} onSubmit={send} onClose={onClose}>
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label={t('labt.f.name')} required maxLength={120} placeholder="Complete Blood Count" value={f.name} onChange={(ev) => set('name', ev.target.value)} error={e.name} />
        <Field label={t('labt.f.code')} required mono maxLength={20} placeholder="CBC" value={f.code} onChange={(ev) => set('code', ev.target.value.toUpperCase())} error={e.code} />
        <Field label={t('labt.f.section')} required maxLength={40} placeholder="Haematology" value={f.section} onChange={(ev) => set('section', ev.target.value)} error={e.section} />
        <Select label={t('labt.f.sample')} required value={f.sample} onChange={(ev) => set('sample', ev.target.value)} error={e.sample}
          options={SAMPLES.map((s): [string, string] => [s, t(`lab.sample.${s}` as 'lab.sample.blood')])} />
        <Select label={t('labt.f.service')} required value={f.tariffId} onChange={(ev) => set('tariffId', ev.target.value)} error={e.tariffId} hint={t('labt.f.serviceHint')}
          options={[['', t('labt.f.chooseService')], ...services.map((s): [string, string] => [s.id, `${s.name} (${s.code}) · ${inr(s.pricePaise)}${s.active ? '' : ` · ${t('labt.serviceOff')}`}`])]} />
        <Field label={t('labt.f.hours')} required inputMode="numeric" maxLength={3} value={f.tatHours} onChange={(ev) => set('tatHours', ev.target.value)} error={e.tatHours} hint={t('labt.f.hoursHint')} />
      </div>
      <div className="mt-4 flex items-center gap-4">
        <div className="flex-1"><p className="text-sm font-medium">{t('labt.f.active')}</p><p className="text-xs text-slate-500">{t('labt.f.activeSub')}</p></div>
        <Switch on={f.active} onChange={(v) => set('active', v)} label={t('labt.f.active')} />
      </div>
      <h4 className="mb-2 mt-6 text-sm font-semibold text-slate-900 dark:text-white">{t('labt.f.lines')}</h4>
      <div className="space-y-3">
        {f.parameters.map((p, i) => <ParamCard key={i} p={p} i={i} errors={e} onChange={(part) => setParam(i, part)}
          onDrop={f.parameters.length > 1 ? () => set('parameters', f.parameters.filter((_, j) => j !== i)) : undefined} />)}
        {e.parameters && <p className="text-xs font-medium text-rose-600 dark:text-rose-400">{e.parameters}</p>}
        {f.parameters.length < MAX_PARAMS && <Button icon={Plus} size="h-8 px-3" onClick={() => set('parameters', [...f.parameters, blankParam()])}>{t('labt.f.addLine')}</Button>}
      </div>
      {x && <p className="mt-4 text-xs text-slate-500">{t('labt.f.pastStays')}</p>}
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}
