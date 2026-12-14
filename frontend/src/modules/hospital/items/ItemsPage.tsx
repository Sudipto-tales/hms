import { useQueryClient } from '@tanstack/react-query'
import { CircleCheck, CircleX, Download, EyeOff, Package, Pencil, Pill, Plus, Power, Search, ShieldAlert, Trash2, Upload } from 'lucide-react'
import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ApiError } from '../../../lib/api.ts'
import { useDebounced } from '../../../lib/useDebounced.ts'
import { Button, IconButton } from '../../../ui/Button.tsx'
import { Badge, Note, Tile } from '../../../ui/display.tsx'
import { Field, Select, Switch } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { Page } from '../../../ui/Page.tsx'
import { Empty, Failed, Loading, NoAccess } from '../../../ui/states.tsx'
import { CARD } from '../../../ui/styles.ts'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { importProblems } from '../settings/settings.ts'
import { can, useHospital, useMe } from '../session.ts'
import { hospital } from '../api.ts'
import { GST, KINDS, MAX_UNITS, SCH, SCHEDULES, bodyOf, checkForm, formOf, packsOf, useCategories, useItems, type Category, type Filter, type Form, type Item } from './items.ts'

const MAX_CSV = 2 << 20
const FILTERS: Filter[] = ['all', 'rx', 'otc', ...KINDS, 'inactive']
const refresh = (queries: ReturnType<typeof useQueryClient>) => {
  void queries.invalidateQueries({ queryKey: ['items'] })
  void queries.invalidateQueries({ queryKey: ['setup'] })
}

/** demo pages-shop tabItems: the item columns only; stock, batches and value come with step 20a. */
export default function ItemsPage() {
  const { t } = useTranslation()
  const me = useMe()
  const { name } = useHospital()
  const crumbs: [string, string?][] = [[name, '/'], [t('hshell.items')]]
  if (!can(me, 'stock:view')) return <Page title={t('hshell.items')} crumbs={crumbs}><div className={CARD}><NoAccess /></div></Page>
  return <Page title={t('hshell.items')} sub={t('items.sub')} crumbs={crumbs}><Loaded /></Page>
}

function Loaded() {
  const { t } = useTranslation()
  const queries = useQueryClient()
  const [needle, setNeedle] = useState('')
  const [filter, setFilter] = useState<Filter>('all')
  const q = useItems(useDebounced(needle), filter)
  const cats = useCategories()
  const [editing, setEditing] = useState<Item | 'new' | null>(null)
  const [problems, setProblems] = useState<{ message: string; rows: ReturnType<typeof importProblems> } | null>(null)
  const [busy, setBusy] = useState('')
  const picker = useRef<HTMLInputElement>(null)
  if (!q.data || !cats.data) return <div className={CARD}>{q.isError || cats.isError ? <Failed onRetry={() => { void q.refetch(); void cats.refetch() }} /> : <Loading />}</div>
  const { items, counts, canEdit, more } = q.data
  const catName = (id: string | null) => cats.data.categories.find((c) => c.id === id)?.name

  const upload = async (file: File) => {
    if (busy) return
    setProblems(null)
    if (file.size > MAX_CSV) return toast(t('items.tooBig'), '', 'rose', CircleX)
    setBusy('upload')
    try {
      const r = await hospital.post<{ rows: number; added: number; updated: number }>('/items.csv', new Blob([file], { type: 'text/csv' }))
      toast(t('items.imported'), t('items.importedText', { added: r.added, updated: r.updated }), 'teal', Upload)
    } catch (e) {
      if (e instanceof ApiError && e.code === 'csv_invalid') setProblems({ message: e.message, rows: importProblems(e.fields) })
      else toast(e instanceof ApiError ? e.message : t('common.serverError'), '', 'rose', CircleX)
    } finally {
      setBusy('')
      refresh(queries)
    }
  }
  const download = async () => {
    if (busy) return
    setBusy('download')
    try {
      const blob = await hospital.file('/items.csv')
      const a = document.createElement('a')
      a.href = URL.createObjectURL(blob)
      a.download = 'item-list.csv'
      a.click()
      URL.revokeObjectURL(a.href)
    } catch (e) {
      toast(e instanceof ApiError ? e.message : t('common.serverError'), '', 'rose', CircleX)
    } finally {
      setBusy('')
    }
  }
  const toggle = async (x: Item) => {
    if (busy) return
    setBusy(x.id)
    try {
      await hospital.put(`/items/${x.id}/active`, { active: !x.active })
      toast(t(x.active ? 'items.stopped' : 'items.restarted'), x.name, x.active ? 'slate' : 'teal', x.active ? EyeOff : CircleCheck)
    } catch (e) {
      toast(e instanceof ApiError ? e.message : t('common.serverError'), '', 'rose', CircleX)
    } finally {
      setBusy('')
      refresh(queries)
    }
  }

  const th = 'px-3 py-3 font-semibold'
  return (
    <div className="fade-in space-y-5">
      <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
        <Tile icon={Package} tone="teal" label={t('items.tiles.active')} value={counts.active} />
        <Tile icon={Pill} tone="sky" label={t('items.tiles.medicines')} value={counts.medicines} />
        <Tile icon={ShieldAlert} tone="amber" label={t('items.tiles.rx')} value={counts.rx} />
        <Tile icon={EyeOff} tone="slate" label={t('items.tiles.inactive')} value={counts.inactive} />
      </div>
      {problems && (
        <div className="rounded-xl border border-rose-200 bg-rose-50 p-4 text-sm dark:border-rose-500/30 dark:bg-rose-500/10" role="alert">
          <p className="mb-2 font-semibold text-rose-700 dark:text-rose-300">{problems.message}</p>
          <ul className="space-y-1 text-rose-700 dark:text-rose-300">
            {problems.rows.map((p) => <li key={`${p.row}.${p.column}`}>{t('items.problem', { row: p.row, column: p.column })} {p.problem}</li>)}
          </ul>
        </div>
      )}
      <div className={CARD}>
        <div className="flex flex-wrap items-center gap-2 border-b border-slate-100 px-4 py-3 dark:border-slate-800">
          <div className="relative min-w-[200px] flex-1 sm:max-w-xs">
            <Search className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-slate-400" />
            <input type="search" value={needle} onChange={(e) => setNeedle(e.target.value)} placeholder={t('items.search')} className="adm-select w-full !pl-9" aria-label={t('items.searchLabel')} maxLength={100} />
          </div>
          <select className="adm-select" value={filter} onChange={(e) => setFilter(e.target.value as Filter)} aria-label={t('items.filter')}>
            {FILTERS.map((f) => <option key={f} value={f}>{t(`items.filters.${f}`)}</option>)}
          </select>
          <span className="flex-1" />
          {canEdit && <>
            <input ref={picker} type="file" accept=".csv,text/csv" className="hidden" aria-label={t('items.import')} onChange={(e) => { const f = e.target.files?.[0]; e.target.value = ''; if (f) void upload(f) }} />
            <Button icon={Upload} disabled={!!busy} onClick={() => picker.current?.click()}>{t('items.import')}</Button>
            <Button icon={Download} disabled={!!busy} onClick={() => void download()}>{t('items.export')}</Button>
            <Button kind="primary" icon={Plus} onClick={() => setEditing('new')}>{t('items.add')}</Button>
          </>}
        </div>
        <div className="relative overflow-x-auto thin-scroll">
          <table className="w-full min-w-[900px] text-left text-sm">
            <thead className="text-[11px] uppercase tracking-wider text-slate-500 dark:text-slate-400">
              <tr className="border-b border-slate-100 dark:border-slate-800">
                <th className="px-5 py-3 font-semibold">{t('items.col.item')}</th>
                <th className={th}>{t('items.col.kind')}</th>
                <th className={th}>{t('items.col.schedule')}</th>
                <th className={th}>{t('items.col.tax')}</th>
                <th className={th}>{t('items.col.packs')}</th>
                <th className={th}>{t('items.col.status')}</th>
                <th className="px-5 py-3"><span className="sr-only">{t('items.col.actions')}</span></th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-100 dark:divide-slate-800">
              {items.map((x) => (
                <tr key={x.id} className={`transition hover:bg-slate-50 dark:hover:bg-slate-800/40 ${x.active ? '' : 'opacity-60'}`}>
                  <td className="px-5 py-3">
                    <p className="font-medium text-slate-900 dark:text-white">{x.name}{x.strength && <span className="ml-1 text-slate-500">{x.strength}</span>}</p>
                    <p className="text-xs text-slate-500 dark:text-slate-400">{[x.generic, x.manufacturer, x.code].filter(Boolean).join(' · ')}</p>
                  </td>
                  <td className="px-3 py-3 text-slate-700 dark:text-slate-200">{t(`items.kind.${x.kind}`)}{catName(x.categoryId) && <span className="block text-xs text-slate-500">{catName(x.categoryId)}</span>}</td>
                  <td className="px-3 py-3">{x.schedule === 'none' ? <span className="text-xs text-slate-400">—</span> : x.schedule === 'otc' ? <span className="text-xs text-slate-400">OTC</span> : <Badge tone={SCH[x.schedule]}>{t(`items.sch.${x.schedule}`)}</Badge>}</td>
                  <td className="px-3 py-3"><span className="font-mono text-xs">{x.hsn || '—'}</span><span className="block text-xs text-slate-500">{x.gstBp / 100}%</span></td>
                  <td className="px-3 py-3 text-xs text-slate-600 dark:text-slate-300">{packsOf(x) || x.baseUnit}</td>
                  <td className="px-3 py-3">{x.active ? <Badge tone="emerald" icon={CircleCheck}>{t('items.active')}</Badge> : <Badge tone="slate" icon={EyeOff}>{t('items.inactive')}</Badge>}</td>
                  <td className="px-5 py-3">{canEdit && <div className="flex justify-end gap-1">
                    <IconButton icon={Pencil} label={t('items.edit', { name: x.name })} onClick={() => setEditing(x)} />
                    <IconButton icon={Power} label={t(x.active ? 'items.stop' : 'items.restart', { name: x.name })} disabled={!!busy} onClick={() => void toggle(x)} />
                  </div>}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        {items.length === 0 && (counts.active + counts.inactive === 0
          ? <Empty icon={Package} tone="teal" title={t('items.none')} text={t(canEdit ? 'items.noneText' : 'items.noneView')} />
          : <div className="px-5 py-12 text-center text-sm text-slate-500">{t('items.noMatch')}</div>)}
        <div className="border-t border-slate-100 px-5 py-3 text-xs text-slate-500 dark:border-slate-800 dark:text-slate-400">{more ? t('items.more', { n: items.length }) : t('items.showing', { n: items.length })}</div>
      </div>
      {canEdit && <p className="text-xs text-slate-500">{t('items.csvHelp')}</p>}
      {editing && <ItemDialog item={editing === 'new' ? null : editing} categories={cats.data.categories} onClose={() => setEditing(null)} />}
    </div>
  )
}

/** demo pages-shop st-edit, with the fields Doc i20a adds (kind, base unit, packs, batch-tracked, chargeable). */
export function ItemDialog({ item: x, categories, onClose }: { item: Item | null; categories: Category[]; onClose: () => void }) {
  const { t } = useTranslation()
  const queries = useQueryClient()
  const submit = useSubmit()
  const [key] = useState(() => crypto.randomUUID())
  const [f, setF] = useState<Form>(() => formOf(x))
  const [newCat, setNewCat] = useState<string | null>(null)
  const set = <K extends keyof Form>(k: K, v: Form[K]) => setF((old) => ({ ...old, [k]: v }))
  const text = (k: 'code' | 'name' | 'generic' | 'manufacturer' | 'form' | 'strength' | 'hsn' | 'barcode' | 'baseUnit') => ({
    value: f[k], error: submit.fields[k], onChange: (e: { target: { value: string } }) => set(k, k === 'code' ? e.target.value.toUpperCase() : e.target.value),
  })
  const setUnit = (i: number, part: Partial<Form['units'][number]>) => set('units', f.units.map((u, j) => (j === i ? { ...u, ...part } : u)))

  const send = () => {
    const bad = checkForm(f)
    if (newCat !== null && !newCat.trim()) bad.newCategory = 'common.required'
    if (Object.keys(bad).length) return submit.fail(Object.fromEntries(Object.entries(bad).map(([k, v]) => [k, t(v as 'common.required')])))
    void submit.run(async () => {
      const body = bodyOf(f)
      if (newCat !== null) {
        const c = await hospital.post<Category>('/items/categories', { name: newCat.trim() })
        body.categoryId = c.id
        set('categoryId', c.id)
        setNewCat(null)
        void queries.invalidateQueries({ queryKey: ['items', 'categories'] })
      }
      if (x) await hospital.put(`/items/${x.id}`, { ...body, version: x.version })
      else await hospital.post('/items', { ...body, key })
      refresh(queries)
      toast(t(x ? 'items.saved' : 'items.added'), body.name, 'teal', Package)
      onClose()
    }, (e) => {
      if (e.code === 'code_taken') { submit.fail({ code: e.message }); return true }
      if (e.code === 'barcode_taken') { submit.fail({ barcode: e.message }); return true }
      if (e.code === 'category_exists') { submit.fail({ newCategory: e.message }); return true }
    })
  }
  const e = submit.fields
  const medicine = f.kind === 'medicine'
  return (
    <Modal title={x ? t('items.edit', { name: x.name }) : t('items.add')} icon={Package} size="max-w-2xl" ok={x ? t('common.save') : t('items.add')} submit={submit} onSubmit={send} onClose={onClose}>
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label={t('items.f.name')} required maxLength={120} placeholder="Dolo 650" {...text('name')} />
        <Field label={t('items.f.code')} required mono maxLength={20} placeholder="DOLO650" hint={t('items.f.codeHint')} {...text('code')} />
        <Select label={t('items.f.kind')} value={f.kind} onChange={(ev) => set('kind', ev.target.value as Form['kind'])} error={e.kind}
          options={KINDS.map((k): [string, string] => [k, t(`items.kind.${k}`)])} />
        {medicine
          ? <Select label={t('items.f.schedule')} required value={f.schedule} onChange={(ev) => set('schedule', ev.target.value as Form['schedule'])} error={e.schedule}
              options={SCHEDULES.map((s): [string, string] => [s, t(`items.schLong.${s}`)])} />
          : <div />}
        <Field label={t('items.f.generic')} maxLength={120} placeholder="Paracetamol" {...text('generic')} />
        <Field label={t('items.f.manufacturer')} maxLength={80} placeholder="Micro Labs" {...text('manufacturer')} />
        <Field label={t('items.f.form')} maxLength={40} placeholder={t('items.f.formPh')} {...text('form')} />
        <Field label={t('items.f.strength')} maxLength={40} placeholder="650 mg" {...text('strength')} />
        <Field label={t('items.f.hsn')} mono inputMode="numeric" maxLength={8} placeholder="30049099" hint={t('items.f.hsnHint')} {...text('hsn')} />
        <Select label={t('items.f.gst')} value={f.gst} onChange={(ev) => set('gst', ev.target.value)} error={e.gstBp} options={GST.map((g): [string, string] => [String(g), `${g / 100}%`])} />
        <Field label={t('items.f.barcode')} mono maxLength={40} {...text('barcode')} />
        {newCat === null
          ? <Select label={t('items.f.category')} value={f.categoryId} error={e.categoryId}
              onChange={(ev) => (ev.target.value === '+' ? setNewCat('') : set('categoryId', ev.target.value))}
              options={[['', t('items.f.noCategory')], ...categories.map((c): [string, string] => [c.id, c.name]), ['+', t('items.f.newCategory')]]} />
          : <div className="flex items-end gap-1">
              <div className="flex-1"><Field label={t('items.f.newCategoryName')} required maxLength={60} autoFocus value={newCat} onChange={(ev) => setNewCat(ev.target.value)} error={e.newCategory} /></div>
              <IconButton icon={CircleX} label={t('common.cancel')} onClick={() => setNewCat(null)} />
            </div>}
      </div>

      <h4 className="mb-2 mt-6 text-sm font-semibold text-slate-900 dark:text-white">{t('items.f.packs')}</h4>
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label={t('items.f.baseUnit')} maxLength={20} placeholder="tablet" hint={t('items.f.baseUnitHint')} {...text('baseUnit')} />
      </div>
      <div className="mt-3 space-y-2">
        {f.units.map((u, i) => (
          <div key={i} className="flex flex-wrap items-center gap-2 text-sm">
            <span>1</span>
            <input className="field !h-9 w-32" aria-label={t('items.f.packName', { n: i + 1 })} maxLength={20} placeholder={i ? 'box' : 'strip'} value={u.name} onChange={(ev) => setUnit(i, { name: ev.target.value })} />
            <span>=</span>
            <input className="field !h-9 w-24" aria-label={t('items.f.packSize', { n: i + 1 })} inputMode="numeric" value={u.perBase} onChange={(ev) => setUnit(i, { perBase: ev.target.value })} />
            <span className="text-slate-500">{f.baseUnit || 'unit'}</span>
            <IconButton icon={Trash2} label={t('items.f.dropPack', { n: i + 1 })} onClick={() => set('units', f.units.filter((_, j) => j !== i))} />
          </div>
        ))}
        {e.units && <p className="text-xs font-medium text-rose-600 dark:text-rose-400">{e.units}</p>}
        {f.units.length < MAX_UNITS && <Button icon={Plus} size="h-8 px-3" onClick={() => set('units', [...f.units, { name: '', perBase: '' }])}>{t('items.f.addPack')}</Button>}
      </div>

      <div className="mt-6 space-y-3">
        <div className="flex items-center gap-4">
          <div className="flex-1"><p className="text-sm font-medium">{t('items.f.batch')}</p><p className="text-xs text-slate-500">{t('items.f.batchSub')}</p></div>
          <Switch on={f.batchTracked} onChange={(v) => set('batchTracked', v)} label={t('items.f.batch')} />
        </div>
        <div className="flex items-center gap-4">
          <div className="flex-1"><p className="text-sm font-medium">{t('items.f.chargeable')}</p><p className="text-xs text-slate-500">{t('items.f.chargeableSub')}</p></div>
          <Switch on={f.chargeable} onChange={(v) => set('chargeable', v)} label={t('items.f.chargeable')} />
        </div>
      </div>
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}
