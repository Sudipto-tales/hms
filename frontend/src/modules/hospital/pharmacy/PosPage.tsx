import { useQueryClient } from '@tanstack/react-query'
import { Banknote, Boxes, Check, CircleCheck, CircleX, CreditCard, FlaskConical, Minus, Pause, Pill, Plus, QrCode, ScanBarcode, SearchX, ShieldAlert, ShoppingCart, Syringe, Trash2, Undo2, X } from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { ApiError } from '../../../lib/api.ts'
import { inr } from '../../../lib/money.ts'
import { Button, IconButton } from '../../../ui/Button.tsx'
import { Note } from '../../../ui/display.tsx'
import { Page } from '../../../ui/Page.tsx'
import { Empty, Loading, NoAccess } from '../../../ui/states.tsx'
import { CARD, TONES } from '../../../ui/styles.ts'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { hospital } from '../api.ts'
import { can, useHospital, useMe } from '../session.ts'
import { HeldDialog, ReturnPicker, SlipDialog } from './dialogs.tsx'
import { WithPharmacy } from './Picker.tsx'
import { cartTotals, METHODS, needsRegister, needsRx, refreshPharmacy, unitPaise, useHeld, useShelf, type CartLine, type Counter, type Method, type ShelfItem } from './pharmacy.ts'

const DISCOUNTS = [0, 5, 10, 12, 15, 20]
const METHOD_ICON = { cash: Banknote, upi: QrCode, card: CreditCard }

export function SchBadge({ s }: { s: string }) {
  if (s === 'otc' || s === 'none') return null
  return <span className={`shrink-0 text-[10px] font-bold ${s === 'h1' || s === 'x' ? 'text-rose-600' : 'text-amber-600'}`}>{s.toUpperCase()}</span>
}

const formIcon = (form: string) => (/inj/i.test(form) ? Syringe : /syrup|bottle|liquid/i.test(form) ? FlaskConical : Pill)
const mmyy = (iso: string | null) => (iso ? `${iso.slice(5, 7)}/${iso.slice(2, 4)}` : '')
const daysTo = (iso: string | null) => (iso ? (new Date(iso).getTime() - Date.now()) / 864e5 : Infinity)

/** demo pages-shop renderPOS. */
export default function PosPage() {
  const { t } = useTranslation()
  const me = useMe()
  const { name } = useHospital()
  const crumbs: [string, string?][] = [[name, '/'], [t('hshell.pos')]]
  if (!can(me, 'pos:sell')) return <Page title={t('hshell.pos')} crumbs={crumbs}><div className={CARD}><NoAccess /></div></Page>
  return <Page title={t('hshell.pos')} sub={t('pos.sub')} crumbs={crumbs}>
    <WithPharmacy>{(ph, picker) => <Counter key={ph.id} ph={ph} picker={picker} canDiscount={can(me, 'invoice:discount')} canReturn={can(me, 'pos:return')} />}</WithPharmacy>
  </Page>
}

type Dialog = { kind: 'held' } | { kind: 'return' } | { kind: 'slip'; id: string }

function Counter({ ph, picker, canDiscount, canReturn }: { ph: Counter; picker: React.ReactNode; canDiscount: boolean; canReturn: boolean }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const submit = useSubmit()
  const search = useRef<HTMLInputElement>(null)
  const [q, setQ] = useState('')
  const [hi, setHi] = useState(0)
  const [lines, setLines] = useState<CartLine[]>([])
  const [customer, setCustomer] = useState('')
  const [phone, setPhone] = useState('')
  const [doctor, setDoctor] = useState('')
  const [reg, setReg] = useState('')
  const [disc, setDisc] = useState(0)
  const [pay, setPay] = useState<Method>('cash')
  const [tender, setTender] = useState('')
  const [ref, setRef] = useState('')
  const [heldId, setHeldId] = useState<string | null>(null)
  const [key, setKey] = useState(() => crypto.randomUUID())
  const [dialog, setDialog] = useState<Dialog | null>(null)
  const shelf = useShelf(ph.id, q.trim())
  const held = useHeld(ph.id)
  const list = shelf.data?.items ?? []
  const k = useMemo(() => cartTotals(lines.map((l) => ({ ...l, discountBp: disc * 100 }))), [lines, disc])
  const rxNames = [...new Set(lines.filter((l) => needsRx(l.item.schedule)).map((l) => l.item.name))]
  const register = lines.some((l) => needsRegister(l.item.schedule))
  const units = lines.reduce((a, l) => a + l.qty, 0)
  const inCart = (id: string) => lines.filter((l) => l.item.id === id).reduce((a, l) => a + l.qty, 0)

  const add = (x: ShelfItem, n = 1) => {
    if (x.qty - inCart(x.id) <= 0) return toast(t('pos.out'), x.name, 'rose', CircleX)
    setLines((ls) => {
      const i = ls.findIndex((l) => l.item.id === x.id)
      if (i < 0) return [...ls, { item: x, qty: Math.min(n, x.qty), discountBp: 0 }]
      return ls.map((l, j) => (j === i ? { ...l, qty: Math.min(l.qty + n, x.qty) } : l))
    })
    setQ('')
    search.current?.focus()
  }
  /** Typing keeps the line at 0 while the box is empty; the buttons drop it at 0. */
  const setQty = (i: number, n: number, drop = true) => setLines((ls) => ls.map((l, j) => (j === i ? { ...l, qty: Math.max(0, Math.min(n, l.item.qty)) } : l)).filter((l, j) => !drop || j !== i || l.qty > 0))
  const clear = () => {
    setLines([]); setCustomer(''); setPhone(''); setDoctor(''); setReg(''); setDisc(0); setTender(''); setRef(''); setHeldId(null); setKey(crypto.randomUUID()); submit.fail({})
  }
  const body = () => lines.filter((l) => l.qty > 0).map((l) => ({ itemId: l.item.id, qty: l.qty, discountBp: disc * 100 }))

  const charge = () => {
    if (!lines.some((l) => l.qty > 0)) return
    if (rxNames.length && !doctor.trim()) return submit.fail({ prescriber: t('pos.err.doctor') }, t('pos.err.doctor'))
    if (register && !customer.trim()) return submit.fail({ customer: t('pos.err.name') }, t('pos.err.name'))
    if (k.short.length) return submit.fail({}, t('pos.err.short', { names: k.short.join(', ') }))
    void submit.run(async () => {
      const r = await hospital.post<{ id: string; number: string }>('/pharmacy/sales', {
        pharmacyId: ph.id, key, customer: customer.trim(), phone: phone.trim(), prescriber: doctor.trim(), prescriberReg: reg.trim(), heldId: heldId ?? '',
        lines: body(), payments: k.total > 0 ? [{ method: pay, amountPaise: k.total, reference: ref.trim() }] : [],
      })
      toast(t('pos.charged'), `${r.number} · ${inr(k.total)} · ${t(`pos.methods.${pay}`)}`, 'emerald', CircleCheck)
      refreshPharmacy(qc)
      clear()
      setDialog({ kind: 'slip', id: r.id })
    }, (e) => { if (e.code === 'not_enough_stock') refreshPharmacy(qc); return false })
  }
  const hold = () => {
    if (!lines.length) return
    void submit.run(async () => {
      await hospital.post('/pharmacy/held', { pharmacyId: ph.id, key: crypto.randomUUID(), label: customer.trim() || t('pos.walkIn'), lines: body() })
      toast(t('pos.heldDone'), customer.trim() || t('pos.walkIn'), 'sky', Pause)
      void qc.invalidateQueries({ queryKey: ['pharmacy', 'held'] })
      clear()
    })
  }
  const resume = async (h: { id: string; label: string; lines: { itemId: string; qty: number; discountBp: number }[] }) => {
    try {
      const r = await hospital.get<{ items: ShelfItem[] }>(`/pharmacy/shelf?pharmacy=${ph.id}&ids=${h.lines.map((l) => l.itemId).join(',')}`)
      const next: CartLine[] = []
      for (const l of h.lines) {
        const x = r.items.find((y) => y.id === l.itemId)
        if (x && x.qty > 0) next.push({ item: x, qty: Math.min(l.qty, x.qty), discountBp: 0 })
      }
      if (next.length < h.lines.length) toast(t('pos.resumeShort'), '', 'amber', CircleX)
      setLines(next); setCustomer(h.label === t('pos.walkIn') ? '' : h.label); setDisc(Math.round((h.lines[0]?.discountBp ?? 0) / 100)); setHeldId(h.id)
      setKey(crypto.randomUUID())
      setDialog(null)
    } catch (e) {
      toast(e instanceof ApiError ? e.message : t('common.serverError'), '', 'rose', CircleX)
    }
  }

  const keys = (e: React.KeyboardEvent) => {
    if (e.key === 'F2') { e.preventDefault(); search.current?.focus() }
    if (e.key === 'F8') { e.preventDefault(); hold() }
    if (e.key === 'F9') { e.preventDefault(); charge() }
    if (e.key === 'F4') { e.preventDefault(); document.getElementById('posName')?.focus() }
  }
  const searchKeys = (e: React.KeyboardEvent) => {
    if (e.key === 'ArrowDown') { e.preventDefault(); setHi((h) => Math.min(h + 1, list.length - 1)) }
    if (e.key === 'ArrowUp') { e.preventDefault(); setHi((h) => Math.max(h - 1, 0)) }
    if (e.key === 'Enter' && q.trim()) {
      e.preventDefault()
      const x = list[hi] ?? list[0]
      if (x && !shelf.isFetching) add(x)
    }
  }
  useEffect(() => { search.current?.focus() }, [])

  const tenders = [k.total, Math.ceil(k.total / 10000) * 10000, Math.ceil(k.total / 50000) * 50000, Math.ceil(k.total / 200000) * 200000].filter((v, i, a) => v > 0 && a.indexOf(v) === i).slice(0, 4)
  const given = Math.round(Number.parseFloat(tender) * 100)
  const slabs = [...new Set(lines.map((l) => l.item.gstBp))].filter((r) => r > 0)

  return (
    <div className="space-y-4" onKeyDown={keys}>
      <div className="flex flex-wrap items-center gap-2">{picker}
        <span className="flex-1" />
        <Button icon={Pause} onClick={() => setDialog({ kind: 'held' })}>{t('pos.held')}{held.data?.held.length ? ` · ${held.data.held.length}` : ''}</Button>
        {canReturn && <Button icon={Undo2} onClick={() => setDialog({ kind: 'return' })}>{t('pos.saleReturn')}</Button>}
        <Link to="/stock" className="inline-flex h-9 items-center justify-center gap-1.5 whitespace-nowrap rounded-xl border border-slate-200 bg-white px-3.5 text-sm font-semibold text-slate-700 transition hover:bg-slate-50 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-200 dark:hover:bg-slate-800"><Boxes className="h-4 w-4" />{t('hshell.stock')}</Link>
      </div>
      <div className="grid items-start gap-4 xl:grid-cols-5">
        <section className={`${CARD} xl:col-span-3`}>
          <div className="flex flex-wrap items-center gap-2 border-b border-slate-100 p-4 dark:border-slate-800">
            <div className="relative min-w-[220px] flex-1"><ScanBarcode className="pointer-events-none absolute left-3.5 top-1/2 h-5 w-5 -translate-y-1/2 text-slate-400" />
              <input ref={search} type="search" autoComplete="off" value={q} onChange={(e) => { setQ(e.target.value); setHi(0) }} onKeyDown={searchKeys} maxLength={60}
                placeholder={t('pos.searchPh')} aria-label={t('pos.search')}
                className="h-12 w-full rounded-xl border border-slate-200 bg-white pl-11 pr-14 text-[15px] outline-none transition focus:border-emerald-500 focus:ring-4 focus:ring-emerald-500/15 dark:border-slate-700 dark:bg-slate-900" />
              <kbd className="absolute right-3 top-1/2 -translate-y-1/2 rounded-md border border-slate-200 px-1.5 text-[11px] text-slate-400 dark:border-slate-700">F2</kbd></div>
          </div>
          <div>
            {!shelf.data ? <Loading />
              : q.trim() ? (list.length ? (
                <ul className="divide-y divide-slate-100 dark:divide-slate-800">{list.map((x, i) => {
                  const left = x.qty - inCart(x.id), b = x.batches[0], Icon = formIcon(x.form)
                  return <li key={x.id}><button type="button" onClick={() => add(x)} className={`flex w-full items-center gap-3 px-4 py-3 text-left transition hover:bg-emerald-50/60 dark:hover:bg-emerald-500/5 ${i === hi ? 'bg-emerald-50 dark:bg-emerald-500/10' : ''} ${x.qty ? '' : 'opacity-60'}`}>
                    <span className={`grid h-10 w-10 shrink-0 place-items-center rounded-xl ${TONES[x.qty ? 'emerald' : 'slate']}`}><Icon className="h-5 w-5" /></span>
                    <span className="min-w-0 flex-1"><span className="flex items-center gap-2"><b className="truncate text-sm text-slate-900 dark:text-white">{x.name}</b><SchBadge s={x.schedule} /></span>
                      <span className="block truncate text-xs text-slate-500">{x.generic} · {x.manufacturer}{x.barcode && <> · <span className="font-mono">{x.barcode}</span></>}</span></span>
                    <span className="text-right text-xs"><b className="block text-sm tabular-nums text-slate-900 dark:text-white">{b ? inr(unitPaise(b.mrpE4)) : '—'}<span className="font-normal text-slate-400">/{x.baseUnit}</span></b>
                      {x.qty ? <span className={left <= 10 ? 'text-amber-600' : 'text-slate-500'}>{t('pos.left', { n: left })}{b && daysTo(b.expiry) <= 90 ? ` · ${t('pos.exp', { d: mmyy(b.expiry) })}` : ''}</span>
                        : <span className="font-semibold text-rose-600">{t('pos.outOfStock')}</span>}</span></button></li>
                })}</ul>
              ) : <Empty icon={SearchX} title={t('pos.noMatch')} text={t('pos.noMatchText', { q: q.trim() })} />)
              : <>
                <div className="px-4 pb-1 pt-3 text-xs font-semibold uppercase tracking-wider text-slate-400">{t('pos.onShelf')}</div>
                {list.length ? <div className="grid grid-cols-2 gap-2 p-4 pt-2 sm:grid-cols-3 lg:grid-cols-4">{list.map((x) => {
                  const left = x.qty - inCart(x.id), b = x.batches[0]
                  return <button key={x.id} type="button" onClick={() => add(x)} className={`group rounded-xl border border-slate-200 p-3 text-left transition hover:-translate-y-0.5 hover:border-emerald-400 hover:shadow-sm dark:border-slate-700 ${x.qty ? '' : 'opacity-50'}`}>
                    <span className="flex items-start justify-between gap-1"><b className="line-clamp-2 text-[13px] leading-tight text-slate-900 dark:text-white">{x.name}</b><SchBadge s={x.schedule} /></span>
                    <span className="mt-1 block truncate text-[11px] text-slate-500">{x.form} · {x.generic}</span>
                    <span className="mt-2 flex items-end justify-between"><b className="text-sm tabular-nums">{b ? inr(unitPaise(b.mrpE4)) : '—'}</b><span className={`text-[11px] ${!x.qty ? 'font-semibold text-rose-600' : left <= 10 ? 'text-amber-600' : 'text-slate-400'}`}>{x.qty ? t('pos.left', { n: left }) : t('pos.outShort')}</span></span></button>
                })}</div> : <Empty icon={Pill} title={t('pos.emptyShelf')} text={t('pos.emptyShelfText')} />}
              </>}
          </div>
        </section>
        <section className={`${CARD} xl:sticky xl:top-20 xl:col-span-2`}>
          <div className="flex items-center gap-3 border-b border-slate-100 px-4 py-3 dark:border-slate-800">
            <span className={`grid h-9 w-9 place-items-center rounded-xl ${TONES.emerald}`}><ShoppingCart className="h-5 w-5" /></span>
            <div className="min-w-0 flex-1"><p className="font-semibold">{t('pos.bill')}</p><p className="text-xs text-slate-500">{lines.length ? t('pos.count', { n: lines.length, units }) : t('pos.emptyBill')}</p></div>
            {lines.length > 0 && <Button icon={X} size="h-8 px-3" onClick={clear}>{t('pos.clear')}</Button>}</div>
          <div className="grid grid-cols-5 gap-2 border-b border-slate-100 px-4 py-3 dark:border-slate-800">
            <label className="col-span-3"><span className="sr-only">{t('pos.customer')}</span><input id="posName" className={`field !h-9 ${submit.fields.customer ? 'invalid' : ''}`} placeholder={t('pos.customerPh')} maxLength={80} value={customer} onChange={(e) => setCustomer(e.target.value)} autoComplete="off" /></label>
            <label className="col-span-2"><span className="sr-only">{t('pos.phone')}</span><input className={`field !h-9 ${submit.fields.phone ? 'invalid' : ''}`} placeholder={t('pos.phonePh')} inputMode="tel" maxLength={20} value={phone} onChange={(e) => setPhone(e.target.value)} autoComplete="off" /></label>
          </div>
          {lines.length ? <ul className="max-h-[42vh] divide-y divide-slate-100 overflow-y-auto thin-scroll dark:divide-slate-800">{lines.map((l, i) => {
            const m = cartTotals([{ ...l, discountBp: disc * 100 }], false), b = l.item.batches[0], strip = l.item.units[0]
            return <li key={l.item.id} className="px-4 py-3"><div className="flex items-start gap-2">
              <div className="min-w-0 flex-1"><p className="flex items-center gap-1.5 text-sm font-medium"><span className="truncate">{l.item.name}</span><SchBadge s={l.item.schedule} /></p>
                <div className="mt-1 flex flex-wrap items-center gap-1.5 text-xs text-slate-500">
                  {b && <span className="rounded-md border border-slate-200 px-1 py-0.5 font-mono text-[11px] dark:border-slate-700">{b.no}{b.expiry ? ` · ${t('pos.exp', { d: mmyy(b.expiry) })}` : ''} · {b.qty}</span>}
                  <span>{b ? inr(unitPaise(b.mrpE4)) : ''} {t('pos.each')} · GST {l.item.gstBp / 100}%</span></div></div>
              <b className="text-sm tabular-nums">{inr(m.taxable + m.tax)}</b></div>
              <div className="mt-2 flex items-center gap-1.5">
                <button type="button" className="grid h-8 w-8 place-items-center rounded-lg border border-slate-200 hover:bg-slate-50 dark:border-slate-700 dark:hover:bg-slate-800" onClick={() => setQty(i, l.qty - 1)} aria-label={t('pos.less')}><Minus className="h-3.5 w-3.5" /></button>
                <input type="number" min="0" className="field !h-8 !w-16 text-center tabular-nums" value={l.qty} onChange={(e) => setQty(i, Number.parseInt(e.target.value, 10) || 0, false)} aria-label={t('pos.qty')} />
                <button type="button" className="grid h-8 w-8 place-items-center rounded-lg border border-slate-200 hover:bg-slate-50 dark:border-slate-700 dark:hover:bg-slate-800" onClick={() => setQty(i, l.qty + 1)} aria-label={t('pos.more')}><Plus className="h-3.5 w-3.5" /></button>
                {strip && strip.perBase > 1 && <button type="button" className="h-8 rounded-lg border border-slate-200 px-2 text-xs font-semibold hover:bg-slate-50 dark:border-slate-700 dark:hover:bg-slate-800" onClick={() => setQty(i, l.qty + strip.perBase)}>{t('pos.addPack', { name: strip.name, n: strip.perBase })}</button>}
                <span className="flex-1" />
                <IconButton icon={Trash2} label={t('pos.remove')} onClick={() => setQty(i, 0)} /></div></li>
          })}</ul>
            : <div className="px-6 py-10 text-center text-sm text-slate-500"><ScanBarcode className="mx-auto mb-2 h-8 w-8 text-slate-300" />{t('pos.startHint')}</div>}
          {rxNames.length > 0 && <div className="mx-4 mb-1 mt-3 rounded-xl border border-amber-200 bg-amber-50 p-3 text-[13px] text-amber-900 dark:border-amber-500/20 dark:bg-amber-500/10 dark:text-amber-100">
            <p className="flex items-center gap-1.5 font-semibold"><ShieldAlert className="h-4 w-4" />{t('pos.rxOnly', { names: rxNames.join(', ') })}</p>
            <p className="mt-0.5 text-xs">{t(register ? 'pos.h1Note' : 'pos.hNote')}</p>
            <div className="mt-2 grid grid-cols-5 gap-2">
              <input className={`field col-span-3 !h-9 ${submit.fields.prescriber ? 'invalid' : ''}`} placeholder={t('pos.doctorPh')} maxLength={80} value={doctor} onChange={(e) => setDoctor(e.target.value)} autoComplete="off" aria-label={t('pos.doctor')} />
              <input className="field col-span-2 !h-9 font-mono" placeholder={t('pos.regPh')} maxLength={40} value={reg} onChange={(e) => setReg(e.target.value)} autoComplete="off" aria-label={t('pos.reg')} /></div></div>}
          <div className="space-y-1.5 px-4 py-3 text-sm">
            <div className="flex justify-between text-slate-500"><span>{t('pos.mrpTotal')}</span><span className="tabular-nums">{inr(k.gross)}</span></div>
            <div className="flex items-center justify-between text-slate-500"><span className="flex items-center gap-2">{t('pos.discount')}
              <select className="rounded-md border border-slate-200 bg-transparent px-1 py-0.5 text-xs disabled:opacity-50 dark:border-slate-700" value={disc} disabled={!canDiscount} onChange={(e) => setDisc(Number(e.target.value))} aria-label={t('pos.discount')}>
                {DISCOUNTS.map((v) => <option key={v} value={v}>{v}%</option>)}</select></span>
              <span className={`tabular-nums ${k.discount ? 'text-emerald-600' : ''}`}>{k.discount ? `−${inr(k.discount)}` : inr(0)}</span></div>
            <div className="flex justify-between text-slate-500"><span>{t('pos.taxable')}</span><span className="tabular-nums">{inr(k.taxable)}</span></div>
            {slabs.length > 0 && <div className="flex justify-between text-xs text-slate-400"><span>{t('pos.gstSplit', { rates: slabs.map((r) => `${r / 100}%`).join(', '), half: inr(Math.floor(k.tax / 2)) })}</span><span className="tabular-nums">{inr(k.tax)}</span></div>}
            {k.round !== 0 && <div className="flex justify-between text-xs text-slate-400"><span>{t('pos.round')}</span><span className="tabular-nums">{k.round > 0 ? '+' : ''}{inr(k.round)}</span></div>}
            <div className="flex items-end justify-between border-t border-dashed border-slate-200 pt-2 dark:border-slate-700"><span className="font-semibold">{t('pos.payable')}</span><span className="text-3xl font-extrabold tabular-nums text-slate-900 dark:text-white">{inr(k.total)}</span></div>
          </div>
          <div className="border-t border-slate-100 px-4 py-3 dark:border-slate-800">
            <div className="grid grid-cols-3 gap-1.5" role="radiogroup" aria-label={t('pos.payBy')}>{METHODS.map((m) => {
              const Icon = METHOD_ICON[m]
              return <button key={m} type="button" role="radio" aria-checked={pay === m} onClick={() => setPay(m)} className={`flex h-11 flex-col items-center justify-center rounded-xl border text-[11px] font-semibold transition ${pay === m ? 'border-emerald-600 bg-emerald-50 text-emerald-700 dark:bg-emerald-500/10 dark:text-emerald-300' : 'border-slate-200 hover:bg-slate-50 dark:border-slate-700 dark:hover:bg-slate-800'}`}><Icon className="h-4 w-4" />{t(`pos.methods.${m}`)}</button>
            })}</div>
            {pay === 'cash' ? <><div className="mt-3 flex flex-wrap items-center gap-2"><label className="flex-1"><span className="sr-only">{t('pos.cashIn')}</span><input type="number" min="0" className="field !h-10 tabular-nums" placeholder={t('pos.cashIn')} value={tender} onChange={(e) => setTender(e.target.value)} /></label>
              {tenders.map((v) => <button key={v} type="button" className="h-10 rounded-lg border border-slate-200 px-2.5 text-xs font-semibold tabular-nums hover:bg-slate-50 dark:border-slate-700 dark:hover:bg-slate-800" onClick={() => setTender(String(v / 100))}>{inr(v)}</button>)}</div>
              <p className="mt-2 text-sm">{Number.isNaN(given) || !tender ? <span className="text-slate-400">{t('pos.changeHint')}</span> : given >= k.total ? <span className="font-semibold text-emerald-700 dark:text-emerald-300">{t('pos.change', { amount: inr(given - k.total) })}</span> : <span className="font-semibold text-rose-600">{t('pos.short', { amount: inr(k.total - given) })}</span>}</p></>
              : <div className="mt-3"><label><span className="sr-only">{t('pos.reference')}</span><input className="field !h-10 font-mono" maxLength={60} placeholder={t(pay === 'upi' ? 'pos.upiRef' : 'pos.cardRef')} value={ref} onChange={(e) => setRef(e.target.value)} /></label>
                <p className="mt-2 text-xs text-slate-500">{t(pay === 'upi' ? 'pos.upiHint' : 'pos.cardHint')}</p></div>}
            {submit.error && <div className="mt-3"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
            <div className="mt-3 grid grid-cols-3 gap-2">
              <Button icon={Pause} size="h-12" onClick={hold} disabled={!lines.length || submit.busy} title="F8">{t('pos.hold')}</Button>
              <button type="button" onClick={charge} disabled={!lines.length || submit.busy} className="col-span-2 inline-flex h-12 items-center justify-center gap-2 rounded-xl bg-emerald-600 text-[15px] font-bold text-white shadow-sm transition hover:bg-emerald-700 disabled:opacity-40"><Check className="h-5 w-5" />{t('pos.charge', { amount: inr(k.total) })}<kbd className="ml-1 rounded bg-white/20 px-1 text-[10px] font-semibold">F9</kbd></button>
            </div></div>
        </section>
      </div>
      <p className="text-center text-xs text-slate-400">{t('pos.keys')}</p>
      {dialog?.kind === 'held' && <HeldDialog ph={ph.id} onResume={resume} onClose={() => setDialog(null)} />}
      {dialog?.kind === 'return' && <ReturnPicker ph={ph.id} onClose={() => setDialog(null)} />}
      {dialog?.kind === 'slip' && <SlipDialog id={dialog.id} onClose={() => { setDialog(null); search.current?.focus() }} />}
    </div>
  )
}
