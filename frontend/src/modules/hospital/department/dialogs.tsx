import { useQueryClient } from '@tanstack/react-query'
import { CircleX, Info, PackageCheck, PackageMinus, PackagePlus, Search, Send, Undo2, X } from 'lucide-react'
import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { inr } from '../../../lib/money.ts'
import { useDebounced } from '../../../lib/useDebounced.ts'
import { IconButton } from '../../../ui/Button.tsx'
import { Note } from '../../../ui/display.tsx'
import { Field, Segmented, Select, Switch } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { Failed, Loading } from '../../../ui/states.tsx'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { hospital } from '../api.ts'
import { PatientPick, type Picked } from '../appointments/dialogs.tsx'
import { useMe } from '../session.ts'
import { unitsOf } from '../stock/stock.ts'
import { isDept, pickPlace, qtyOf, refreshDept, useDeptPlaces, useShelf, useShelfOf, type DeptPlace, type Issue, type ItemRequest, type Line } from './department.ts'

const label = (p: DeptPlace): [string, string] => [p.id, p.branch ? `${p.name} · ${p.branch}` : p.name]

/** Finds items and collects how many of each. limit: never more than is here (for a use). */
function Lines({ place, lines, onChange, fields, limit }: { place: string; lines: Line[]; onChange: (l: Line[]) => void; fields: Record<string, string>; limit?: boolean }) {
  const { t } = useTranslation()
  const id = useId()
  const [q, setQ] = useState('')
  const needle = useDebounced(q.trim(), 250)
  const found = useShelf(place, needle)
  const set = (i: number, l: Partial<Line>) => onChange(lines.map((x, j) => (j === i ? { ...x, ...l } : x)))
  const rows = needle.length >= 2 ? (found.data?.items ?? []).filter((x) => !lines.some((l) => l.item.id === x.id)) : []
  return (
    <div className="sm:col-span-2">
      <label htmlFor={id} className="mb-1.5 block text-sm font-medium">{t('deptStock.find')}</label>
      <div className="relative">
        <Search className="pointer-events-none absolute bottom-3 left-3 h-4 w-4 text-slate-400" />
        <input id={id} type="search" value={q} onChange={(e) => setQ(e.target.value)} placeholder={t('deptStock.findPh')} maxLength={60} autoComplete="off"
          onKeyDown={(e) => { if (e.key === 'Enter') e.preventDefault() }} className={`field pl-9 ${fields.lines ? 'invalid' : ''}`} aria-invalid={!!fields.lines} />
      </div>
      {fields.lines && <span className="mt-1 block text-xs text-rose-600">{fields.lines}</span>}
      {found.isError && needle.length >= 2 && <Failed onRetry={() => void found.refetch()} />}
      {found.data && needle.length >= 2 && rows.length === 0 && <p className="mt-2 text-xs text-slate-500">{t('deptStock.noMatch')}</p>}
      {rows.length > 0 && (
        <ul className="thin-scroll mt-2 max-h-48 divide-y divide-slate-100 overflow-y-auto rounded-xl border border-slate-200 dark:divide-slate-800 dark:border-slate-700">
          {rows.map((x) => (
            <li key={x.id}><button type="button" disabled={limit && x.qty === 0} onClick={() => { onChange([...lines, { item: x, count: '1', perBase: 1 }]); setQ('') }}
              className="flex w-full items-center gap-3 px-3 py-2 text-left text-sm hover:bg-slate-50 disabled:opacity-50 dark:hover:bg-slate-800/60">
              <span className="min-w-0 flex-1 truncate font-medium">{x.name}{x.strength && ` ${x.strength}`}</span>
              <span className="text-xs text-slate-500">{x.qty ? t('deptStock.here', { n: x.qty, unit: x.baseUnit }) : t('deptStock.none')}</span></button></li>
          ))}
        </ul>
      )}
      {lines.length > 0 && (
        <ul className="mt-3 divide-y divide-slate-100 rounded-xl border border-slate-200 dark:divide-slate-800 dark:border-slate-700" aria-label={t('deptStock.items')}>
          {lines.map((l, i) => {
            const bad = fields[`lines.${i}.qty`] ?? fields[`lines.${i}.itemId`]
            return (
              <li key={l.item.id} className="px-3 py-2.5">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="min-w-[140px] flex-1"><span className="block text-sm font-medium">{l.item.name}</span><span className="text-xs text-slate-500">{l.item.qty ? t('deptStock.here', { n: l.item.qty, unit: l.item.baseUnit }) : t('deptStock.none')}</span></span>
                  <input inputMode="numeric" maxLength={7} value={l.count} onChange={(e) => set(i, { count: e.target.value })} aria-label={t('deptStock.qtyOf', { item: l.item.name })} aria-invalid={!!bad}
                    className={`field !w-20 text-right tabular-nums ${bad ? 'invalid' : ''}`} />
                  <select value={l.perBase} onChange={(e) => set(i, { perBase: Number(e.target.value) })} aria-label={t('deptStock.unit', { item: l.item.name })} className="adm-select">
                    {unitsOf(l.item).map((u) => <option key={u.name} value={u.perBase}>{u.perBase > 1 ? `${u.name} (${u.perBase})` : u.name}</option>)}
                  </select>
                  <IconButton icon={X} label={t('deptStock.remove', { item: l.item.name })} type="button" onClick={() => onChange(lines.filter((_, j) => j !== i))} />
                </div>
                {bad && <p className="mt-1 text-xs text-rose-600">{bad}</p>}
              </li>
            )
          })}
        </ul>
      )}
    </div>
  )
}

function useLineCheck() {
  const { t } = useTranslation()
  return (lines: Line[], limit: boolean) => {
    const f: Record<string, string> = {}
    if (!lines.length) f.lines = t('deptStock.err.lines')
    lines.forEach((l, i) => {
      const n = qtyOf(l)
      if (Number.isNaN(n)) f[`lines.${i}.qty`] = t('deptStock.err.qty')
      else if (limit && n > l.item.qty) f[`lines.${i}.qty`] = t('deptStock.err.over', { n: l.item.qty })
    })
    return f
  }
}

const payload = (lines: Line[]) => lines.map((l) => ({ itemId: l.item.id, qty: qtyOf(l) }))

export function RequestDialog({ places, onClose }: { places: DeptPlace[]; onClose: () => void }) {
  const { t } = useTranslation()
  const me = useMe()
  const qc = useQueryClient()
  const submit = useSubmit()
  const check = useLineCheck()
  const [key] = useState(() => crypto.randomUUID())
  const depts = places.filter((p) => p.active && p.can.includes('item:request'))
  const stores = places.filter((p) => p.active && !isDept(p))
  const [place, setPlace] = useState(pickPlace(depts, me.branch)?.id ?? '')
  const [from, setFrom] = useState((stores.find((p) => p.branchId === me.branch && p.kind === 'store') ?? stores.find((p) => p.branchId === me.branch) ?? stores[0])?.id ?? '')
  const [urgent, setUrgent] = useState(false)
  const [note, setNote] = useState('')
  const [lines, setLines] = useState<Line[]>([])
  const send = () => {
    const f = check(lines, false)
    if (!place) f.placeId = t('deptStock.err.place')
    if (!from) f.fromId = t('deptStock.err.from')
    if (Object.keys(f).length) return submit.fail(f)
    void submit.run(async () => {
      const r = await hospital.post<{ number: string }>('/department/requests', { key, placeId: place, fromId: from, urgent, note: note.trim(), lines: payload(lines) })
      toast(t('deptStock.sent'), r.number, 'teal', Send)
      refreshDept(qc)
      onClose()
    })
  }
  return (
    <Modal title={t('deptStock.ask')} icon={PackagePlus} size="max-w-2xl" ok={t('deptStock.send')} submit={submit} onSubmit={send} onClose={onClose}>
      <div className="grid gap-4 sm:grid-cols-2">
        {/* What is here depends on the department, so changing it starts the list again. */}
        <Select label={t('deptStock.department')} required value={place} onChange={(e) => { setPlace(e.target.value); setLines([]) }} options={depts.map(label)} error={submit.fields.placeId} />
        <Select label={t('deptStock.from')} required value={from} onChange={(e) => setFrom(e.target.value)} options={stores.map(label)} error={submit.fields.fromId} />
        <Lines place={place} lines={lines} onChange={setLines} fields={submit.fields} />
        <Field label={t('deptStock.note')} placeholder={t('deptStock.notePh')} maxLength={300} value={note} onChange={(e) => setNote(e.target.value)} error={submit.fields.note} />
        <div className="flex items-center gap-3 sm:pt-7"><Switch on={urgent} onChange={setUrgent} label={t('deptStock.urgent')} /><span className="text-sm" aria-hidden>{t('deptStock.urgent')}</span></div>
      </div>
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}

/** On a patient (from the bed board or lab worklist: that one) or by the department itself. */
export function UseDialog({ patient, want, onClose }: { patient?: Picked; want?: { name?: string; kind?: 'ward' | 'lab' }; onClose: () => void }) {
  const { t } = useTranslation()
  const me = useMe()
  const qc = useQueryClient()
  const submit = useSubmit()
  const check = useLineCheck()
  const q = useDeptPlaces()
  const [key] = useState(() => crypto.randomUUID())
  const [pick, setPick] = useState('')
  const [who, setWho] = useState<Picked | null>(patient ?? null)
  const [mode, setMode] = useState<'patient' | 'dept'>(patient || want?.kind !== 'lab' ? 'patient' : 'dept')
  const [note, setNote] = useState('')
  const [lines, setLines] = useState<Line[]>([])
  if (!q.data) return <Modal title={t('deptStock.useTitle')} icon={PackageMinus} onClose={onClose} foot={false}>{q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />}</Modal>
  const depts = q.data.places.filter((p) => p.active && p.can.includes('item:use'))
  if (!depts.length) return <Modal title={t('deptStock.useTitle')} icon={PackageMinus} onClose={onClose} foot={false}><Note tone="amber" icon={Info}>{t('deptStock.noPlacesText')}</Note></Modal>
  const place = pick || (pickPlace(depts, me.branch, want)?.id ?? '')
  const send = () => {
    const f = check(lines, true)
    if (mode === 'patient' && !who) f.patientId = t('deptStock.err.patient')
    if (Object.keys(f).length) return submit.fail(f)
    void submit.run(async () => {
      const r = await hospital.post<{ number: string; chargedPaise: number; unpriced: string[] }>('/department/usages',
        { key, placeId: place, patientId: mode === 'patient' ? who!.id : null, note: note.trim(), lines: payload(lines) })
      toast(`${t('deptStock.used')} · ${r.number}`, r.chargedPaise ? t('deptStock.charged', { amount: inr(r.chargedPaise) }) : mode === 'patient' ? t('deptStock.notCharged') : '', 'teal', PackageMinus)
      if (r.unpriced.length) toast(t('deptStock.unpriced', { items: r.unpriced.join(', ') }), '', 'amber', Info)
      refreshDept(qc)
      onClose()
    })
  }
  return (
    <Modal title={t('deptStock.useTitle')} sub={patient ? `${patient.name} · ${patient.mrn}` : undefined} icon={PackageMinus} size="max-w-2xl" ok={t('deptStock.save')} submit={submit} onSubmit={send} onClose={onClose}>
      <div className="grid gap-4 sm:grid-cols-2">
        {!patient && <div className="sm:col-span-2"><Segmented label={t('deptStock.who')} value={mode} onChange={setMode} options={[['patient', t('deptStock.onPatient')], ['dept', t('deptStock.onDept')]]} /></div>}
        {!patient && mode === 'patient' && <PatientPick value={who} onChange={setWho} error={submit.fields.patientId} />}
        {patient && submit.fields.patientId && <div className="sm:col-span-2"><Note tone="rose" icon={CircleX}>{submit.fields.patientId}</Note></div>}
        <Select label={t('deptStock.department')} required value={place} onChange={(e) => { setPick(e.target.value); setLines([]) }} options={depts.map(label)} error={submit.fields.placeId} />
        <Field label={t('deptStock.note')} placeholder={t('deptStock.useNotePh')} maxLength={200} value={note} onChange={(e) => setNote(e.target.value)} error={submit.fields.note} />
        <Lines place={place} lines={lines} onChange={setLines} fields={submit.fields} limit />
      </div>
      {mode === 'patient' && <p className="mt-3 text-xs text-slate-500">{t('deptStock.chargeNote')}</p>}
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}

export function IssueDialog({ request: r, place, onClose }: { request: ItemRequest; place: string; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const submit = useSubmit()
  const [key] = useState(() => crypto.randomUUID())
  const open = r.lines.filter((l) => l.issued < l.qty)
  const q = useShelfOf(r.fromId, open.map((l) => l.itemId))
  const [typed, setTyped] = useState<Record<string, string>>({})
  if (!q.data) return <Modal title={t('deptStock.issueTitle', { number: r.number })} icon={PackageCheck} onClose={onClose} foot={false}>{q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />}</Modal>
  const rows = open.map((l) => {
    const here = q.data.items.find((x) => x.id === l.itemId)?.qty ?? 0, left = l.qty - l.issued
    return { ...l, here, left, most: Math.min(here, left), count: typed[l.itemId] ?? String(Math.min(here, left)) }
  })
  const empty = rows.every((l) => l.here === 0)
  const send = () => {
    const f: Record<string, string> = {}
    const lines: { itemId: string; qty: number }[] = []
    for (const l of rows) {
      const n = /^\d{1,7}$/.test(l.count.trim()) ? Number(l.count) : NaN
      if (Number.isNaN(n)) f[l.itemId] = t('deptStock.err.qty')
      else if (n > l.most) f[l.itemId] = t('deptStock.err.overAsked', { n: l.most })
      else if (n > 0) lines.push({ itemId: l.itemId, qty: n })
    }
    if (!Object.keys(f).length && !lines.length) f.lines = t('deptStock.err.lines')
    if (Object.keys(f).length) return submit.fail(f)
    void submit.run(async () => {
      await hospital.post(`/department/requests/${r.id}/issue`, { key, lines })
      toast(t('deptStock.issuedDone'), `${r.number} → ${place}`, 'teal', PackageCheck)
      refreshDept(qc)
      onClose()
    }, (e) => {
      // The server names lines by position among those sent; show each under its item.
      if (e.code !== 'invalid_input') return false
      const back: Record<string, string> = {}
      for (const [k, v] of Object.entries(e.fields)) back[lines[Number(k.split('.')[1])]?.itemId ?? 'lines'] = v
      void q.refetch()
      submit.fail(back)
      return true
    })
  }
  return (
    <Modal title={t('deptStock.issueTitle', { number: r.number })} sub={t('deptStock.issueSub', { place })} icon={PackageCheck} size="max-w-xl" ok={t('deptStock.issueNow')} submit={submit}
      onSubmit={empty ? undefined : send} onClose={onClose}>
      {empty && <div className="mb-4"><Note tone="amber" icon={Info}>{t('deptStock.noStock')}</Note></div>}
      <ul className="divide-y divide-slate-100 rounded-xl border border-slate-200 dark:divide-slate-800 dark:border-slate-700">
        {rows.map((l) => (
          <li key={l.itemId} className="px-3 py-2.5">
            <div className="flex items-center gap-3">
              <span className="min-w-0 flex-1"><span className="block truncate text-sm font-medium">{l.item}</span>
                <span className="text-xs text-slate-500">{t('deptStock.left', { n: l.left, unit: l.unit })} · {t('deptStock.inStore', { n: l.here })}</span></span>
              <input inputMode="numeric" maxLength={7} value={l.count} disabled={!l.most} onChange={(e) => setTyped({ ...typed, [l.itemId]: e.target.value })} aria-label={t('deptStock.qtyOf', { item: l.item })}
                aria-invalid={!!submit.fields[l.itemId]} className={`field !w-24 text-right tabular-nums ${submit.fields[l.itemId] ? 'invalid' : ''}`} />
            </div>
            {submit.fields[l.itemId] && <p className="mt-1 text-xs text-rose-600">{submit.fields[l.itemId]}</p>}
          </li>
        ))}
      </ul>
      {submit.fields.lines && <p className="mt-2 text-xs text-rose-600">{submit.fields.lines}</p>}
      <p className="mt-3 text-xs text-slate-500">{t('deptStock.issueNote')}</p>
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}

export function ReceiveIssueDialog({ issue, onClose }: { issue: Issue; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const submit = useSubmit()
  const [got, setGot] = useState(() => issue.lines.map((l) => String(l.sent)))
  const [note, setNote] = useState('')
  const short = issue.lines.some((l, i) => Number(got[i]) < l.sent)
  const send = () => {
    const f: Record<string, string> = {}
    issue.lines.forEach((l, i) => {
      const n = /^\d{1,7}$/.test(got[i]!.trim()) ? Number(got[i]) : NaN
      if (Number.isNaN(n) || n > l.sent) f[`lines.${i}.received`] = t('deptStock.err.overAsked', { n: l.sent })
    })
    if (short && !note.trim()) f.note = t('deptStock.err.short')
    if (Object.keys(f).length) return submit.fail(f)
    void submit.run(async () => {
      await hospital.post(`/department/issues/${issue.id}/receive`, { lines: issue.lines.map((l, i) => ({ batchId: l.batchId, received: Number(got[i]) })), note: note.trim() })
      toast(t('deptStock.receivedDone'), issue.number, 'emerald', PackageCheck)
      refreshDept(qc)
      onClose()
    })
  }
  return (
    <Modal title={t('deptStock.receiveTitle', { number: issue.number })} sub={t('deptStock.receiveSub')} icon={PackageCheck} tone="emerald" ok={t('deptStock.receive')} submit={submit} onSubmit={send} onClose={onClose}>
      <ul className="divide-y divide-slate-100 rounded-xl border border-slate-200 dark:divide-slate-800 dark:border-slate-700">
        {issue.lines.map((l, i) => {
          const bad = submit.fields[`lines.${i}.received`]
          return (
            <li key={l.batchId} className="px-3 py-2.5">
              <div className="flex items-center gap-3">
                <span className="min-w-0 flex-1"><span className="block truncate text-sm font-medium">{l.item}</span><span className="text-xs text-slate-500">{t('deptStock.sentQty', { n: l.sent, batch: l.batchNo || '—' })}</span></span>
                <input inputMode="numeric" maxLength={7} value={got[i]} onChange={(e) => setGot(got.map((x, j) => (j === i ? e.target.value : x)))} aria-invalid={!!bad}
                  aria-label={t('deptStock.arrived', { item: l.item, batch: l.batchNo })} className={`field !w-24 text-right tabular-nums ${bad ? 'invalid' : ''}`} />
              </div>
              {bad && <p className="mt-1 text-xs text-rose-600">{bad}</p>}
            </li>
          )
        })}
      </ul>
      {short && <div className="mt-4"><Field label={t('deptStock.shortNote')} required maxLength={300} value={note} onChange={(e) => setNote(e.target.value)} error={submit.fields.note} /></div>}
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}

/** Cancelling or declining a request, or reversing a use: each needs a reason. */
export function ReasonDialog({ title, text, ok, path, done, onClose }: { title: string; text?: string; ok: string; path: string; done: string; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const submit = useSubmit()
  const [reason, setReason] = useState('')
  const send = () => {
    if (reason.trim().length < 3) return submit.fail({ reason: t('deptStock.err.reason') })
    void submit.run(async () => {
      await hospital.post(path, { reason: reason.trim() })
      toast(done, '', 'slate', Undo2)
      refreshDept(qc)
      onClose()
    })
  }
  return (
    <Modal title={title} icon={Undo2} tone="rose" danger ok={ok} submit={submit} onSubmit={send} onClose={onClose}>
      {text && <p className="mb-4 text-sm text-slate-600 dark:text-slate-300">{text}</p>}
      <Field label={t('deptStock.reason')} placeholder={t('deptStock.reasonPh')} required maxLength={200} value={reason} onChange={(e) => setReason(e.target.value)} error={submit.fields.reason} />
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}
