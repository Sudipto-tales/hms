import { useQueryClient } from '@tanstack/react-query'
import { CircleX, Download, IndianRupee, Pencil, Plus, TriangleAlert, Upload } from 'lucide-react'
import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { ApiError } from '../../../lib/api.ts'
import { inr, rupeesOf, toPaise } from '../../../lib/money.ts'
import { Button, IconButton } from '../../../ui/Button.tsx'
import { Badge, Note, Table } from '../../../ui/display.tsx'
import { Field, Select, Switch } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { Empty } from '../../../ui/states.tsx'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { hospital } from '../api.ts'
import { Loader } from './SettingsPage.tsx'
import { importProblems, useBranches, useDepartments, useTariffs, useTax, type Branch, type Department, type Tariff, type TaxRule } from './settings.ts'

const MAX_CSV = 1 << 20

/** No demo screen: built from the kit. The price list the bill builder (step 17) reads. */
export function PricesTab() {
  const { t } = useTranslation()
  const branches = useBranches()
  const tax = useTax()
  const deps = useDepartments()
  return (
    <Loader q={{ data: branches.data && tax.data && deps.data ? true : undefined, isError: branches.isError || tax.isError || deps.isError, refetch: () => { void branches.refetch(); void tax.refetch(); void deps.refetch() } }}>{() => {
      const open = branches.data!.branches.filter((b) => b.active)
      if (!tax.data!.reviewed) return <Note tone="amber" icon={TriangleAlert}>{t('price.taxFirst')} <Link className="font-semibold underline" to="/settings?tab=billing">{t('hset.tabs.billing')}</Link></Note>
      if (!open.length) return <Empty icon={IndianRupee} tone="teal" title={t('hset.noBranches')} />
      return <Prices branches={open} rules={tax.data!.rules} departments={deps.data!.departments} />
    }}</Loader>
  )
}

function Prices({ branches, rules, departments }: { branches: Branch[]; rules: TaxRule[]; departments: Department[] }) {
  const { t } = useTranslation()
  const queries = useQueryClient()
  const [branch, setBranch] = useState(branches[0].id)
  const q = useTariffs(branch)
  const [editing, setEditing] = useState<Tariff | 'new' | null>(null)
  const [problems, setProblems] = useState<{ message: string; rows: ReturnType<typeof importProblems> } | null>(null)
  const [busy, setBusy] = useState(false)
  const picker = useRef<HTMLInputElement>(null)
  const here = branches.find((b) => b.id === branch)!
  const several = branches.length > 1
  const depName = (id: string | null) => departments.find((d) => d.id === id)?.name ?? '—'
  const taxName = (id: string) => rules.find((r) => r.id === id)?.service ?? '—'

  const upload = async (file: File) => {
    if (busy) return
    setProblems(null)
    if (file.size > MAX_CSV) return toast(t('price.tooBig'), '', 'rose', CircleX)
    setBusy(true)
    try {
      const r = await hospital.post<{ rows: number; added: number; updated: number }>('/settings/tariffs.csv', new Blob([file], { type: 'text/csv' }))
      toast(t('price.imported'), t('price.importedText', { added: r.added, updated: r.updated }), 'teal', Upload)
    } catch (e) {
      if (e instanceof ApiError && e.code === 'csv_invalid') setProblems({ message: e.message, rows: importProblems(e.fields) })
      else toast(e instanceof ApiError ? e.message : t('common.serverError'), '', 'rose', CircleX)
    } finally {
      setBusy(false)
      void queries.invalidateQueries({ queryKey: ['settings', 'tariffs'] })
      void queries.invalidateQueries({ queryKey: ['settings', 'departments'] })
      void queries.invalidateQueries({ queryKey: ['setup'] })
    }
  }
  const download = async () => {
    if (busy) return
    setBusy(true)
    try {
      const blob = await hospital.file('/settings/tariffs.csv')
      const a = document.createElement('a')
      a.href = URL.createObjectURL(blob)
      a.download = 'price-list.csv'
      a.click()
      URL.revokeObjectURL(a.href)
    } catch (e) {
      toast(e instanceof ApiError ? e.message : t('common.serverError'), '', 'rose', CircleX)
    } finally {
      setBusy(false)
    }
  }

  return (
    <>
      <div className="mb-4 flex flex-wrap items-end gap-3">
        {several && <div className="w-48"><Select label={t('hset.branch')} value={branch} onChange={(e) => setBranch(e.target.value)} options={branches.map((b) => [b.id, b.name])} /></div>}
        <span className="flex-1" />
        <input ref={picker} type="file" accept=".csv,text/csv" className="hidden" aria-label={t('price.import')} onChange={(e) => { const f = e.target.files?.[0]; e.target.value = ''; if (f) void upload(f) }} />
        <Button icon={Upload} disabled={busy} onClick={() => picker.current?.click()}>{t('price.import')}</Button>
        <Button icon={Download} disabled={busy} onClick={() => void download()}>{t('price.export')}</Button>
        <Button kind="primary" icon={Plus} onClick={() => setEditing('new')}>{t('price.add')}</Button>
      </div>
      {problems && (
        <div className="mb-4 rounded-xl border border-rose-200 bg-rose-50 p-4 text-sm dark:border-rose-500/30 dark:bg-rose-500/10" role="alert">
          <p className="mb-2 font-semibold text-rose-700 dark:text-rose-300">{problems.message}</p>
          <ul className="space-y-1 text-rose-700 dark:text-rose-300">
            {problems.rows.map((p) => <li key={`${p.row}.${p.column}`}>{t('price.problem', { row: p.row, column: p.column })} {p.problem}</li>)}
          </ul>
        </div>
      )}
      <Loader q={q}>{(list) => (
        <Table<Tariff> rowKey={(x) => x.id} rows={list} minWidth="720px" empty={t('price.none')} rowClass={(x) => x.active ? '' : 'opacity-60'} columns={[
          { head: t('price.code'), cell: (x) => <span className="font-mono text-xs">{x.code}</span> },
          { head: t('hset.service'), cell: (x) => <span className="font-medium">{x.name}</span> },
          { head: t('dept.title'), cell: (x) => depName(x.departmentId) },
          { head: t('price.tax'), cell: (x) => taxName(x.taxRuleId) },
          { head: t('price.price'), right: true, cell: (x) => <span className={several && x.branchPaise != null ? 'text-slate-400 line-through' : 'font-semibold'}>{inr(x.pricePaise)}</span> },
          ...(several ? [{ head: t('price.here', { branch: here.name }), right: true, cell: (x: Tariff) => x.branchPaise != null ? <span className="font-semibold">{inr(x.branchPaise)}</span> : <span className="text-xs text-slate-400">{t('price.same')}</span> }] : []),
          { head: '', right: true, cell: (x) => <span className="inline-flex items-center gap-2">{!x.active && <Badge tone="slate">{t('price.off')}</Badge>}<IconButton icon={Pencil} label={t('price.edit', { name: x.name })} onClick={() => setEditing(x)} /></span> },
        ]} />
      )}</Loader>
      <p className="mt-3 text-xs text-slate-500">{t('price.csvHelp')}</p>
      {editing && <TariffDialog tariff={editing === 'new' ? null : editing} branch={several ? here : null} rules={rules} departments={departments} onClose={() => setEditing(null)} />}
    </>
  )
}

function TariffDialog({ tariff: x, branch, rules, departments, onClose }: { tariff: Tariff | null; branch: Branch | null; rules: TaxRule[]; departments: Department[]; onClose: () => void }) {
  const { t } = useTranslation()
  const queries = useQueryClient()
  const submit = useSubmit()
  const [code, setCode] = useState(x?.code ?? '')
  const [name, setName] = useState(x?.name ?? '')
  const [dep, setDep] = useState(x?.departmentId ?? '')
  const [tax, setTax] = useState(x?.taxRuleId ?? rules[0]?.id ?? '')
  const [price, setPrice] = useState(x ? rupeesOf(x.pricePaise) : '')
  const [own, setOwn] = useState(x?.branchPaise != null ? rupeesOf(x.branchPaise) : '')
  const [active, setActive] = useState(x?.active ?? true)
  const send = () => {
    const bad: Record<string, string> = {}
    const paise = toPaise(price)
    const ownPaise = own.trim() ? toPaise(own) : null
    if (!x && !code.trim()) bad.code = t('common.required')
    if (!name.trim()) bad.name = t('common.required')
    if (Number.isNaN(paise)) bad.pricePaise = t('price.rupees')
    if (ownPaise !== null && Number.isNaN(ownPaise)) bad.own = t('price.rupees')
    if (Object.keys(bad).length) return submit.fail(bad)
    void submit.run(async () => {
      const b = { name, departmentId: dep, taxRuleId: tax, pricePaise: paise }
      let id = x?.id
      if (x) await hospital.put(`/settings/tariffs/${x.id}`, { ...b, active })
      else id = (await hospital.post<{ tariff: { id: string } }>('/settings/tariffs', { ...b, code })).tariff.id
      if (branch && id && ownPaise !== (x?.branchPaise ?? null)) await hospital.put(`/settings/tariffs/${id}/branches/${branch.id}`, { pricePaise: ownPaise })
      void queries.invalidateQueries({ queryKey: ['settings', 'tariffs'] })
      void queries.invalidateQueries({ queryKey: ['settings', 'departments'] })
      void queries.invalidateQueries({ queryKey: ['setup'] })
      toast(t(x ? 'price.saved' : 'price.added'), name, 'teal', IndianRupee)
      onClose()
    }, (e) => {
      if (e.code === 'code_exists') { submit.fail({ code: e.message }); return true }
    })
  }
  const f = submit.fields
  return (
    <Modal title={x ? t('price.edit', { name: x.name }) : t('price.add')} icon={IndianRupee} ok={x ? t('common.save') : t('price.add')} submit={submit} onSubmit={send} onClose={onClose}>
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label={t('price.code')} mono value={code} onChange={(e) => setCode(e.target.value.toUpperCase())} error={f.code} required={!x} readOnly={!!x} maxLength={20} placeholder="CONS-GEN" hint={x ? t('price.codeFixed') : t('price.codeHint')} />
        <Field label={t('hset.service')} value={name} onChange={(e) => setName(e.target.value)} error={f.name} required maxLength={120} />
        <Select label={t('dept.title')} value={dep} onChange={(e) => setDep(e.target.value)} error={f.departmentId} options={[['', '—'], ...departments.map((d): [string, string] => [d.id, d.name])]} />
        <Select label={t('price.tax')} value={tax} onChange={(e) => setTax(e.target.value)} error={f.taxRuleId} options={rules.map((r): [string, string] => [r.id ?? '', r.service])} />
        <Field label={t('price.priceRupees')} inputMode="decimal" value={price} onChange={(e) => setPrice(e.target.value)} error={f.pricePaise} required />
        {branch && <Field label={t('price.ownPrice', { branch: branch.name })} inputMode="decimal" value={own} onChange={(e) => setOwn(e.target.value)} error={f.own} hint={t('price.ownHint')} />}
        {x && (
          <div className="flex items-center gap-4 sm:col-span-2">
            <div className="flex-1"><p className="text-sm font-medium">{t('price.offered')}</p><p className="text-xs text-slate-500">{t('price.offeredSub')}</p></div>
            <Switch on={active} onChange={setActive} label={t('price.offered')} />
          </div>
        )}
        {submit.error && <div className="sm:col-span-2"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
      </div>
    </Modal>
  )
}
