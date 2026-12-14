import { CircleCheck, Clock } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { fmtDate } from '../../../lib/date.ts'
import { amountInWords } from '../../../lib/money.ts'
import { Badge } from '../../../ui/display.tsx'
import { initials } from '../../../ui/styles.ts'
import { STATUS_TONE } from './billing.ts'
import { useHospital } from '../session.ts'
import { rowsOf, taxSplit, type Bill } from './billing.ts'

/** A bill as one of the demo's three designs (pages-invoice classic, minimal, modern). */
export type Shown = Omit<Bill, 'id' | 'branchId' | 'patientId' | 'issuedBy' | 'payments' | 'creditNumber'> & { id?: string }

const money = (p: number) => (p / 100).toLocaleString('en-IN', { minimumFractionDigits: 2, maximumFractionDigits: 2 })
const inr = (p: number) => '₹' + (p / 100).toLocaleString('en-IN', { maximumFractionDigits: 2 })

function useParts(b: Shown) {
  const { t } = useTranslation()
  const { theme } = useHospital()
  const ac = theme?.primary || '#0f766e'
  const h = b.header.hospital, p = b.header.patient, c = b.choices
  const who = [c.mrn ? p.mrn : '', c.ageSex && p.age != null ? `${p.age}${p.sex}` : '', c.phone ? p.phone : ''].filter(Boolean).join(' · ')
  return {
    t, ac, h, p, c, who, logo: c.logo ? theme?.logoUrl ?? '' : '', title: t(`bills.title.${b.title}`),
    open: b.status === 'due' || b.status === 'partial', st: t(`bills.st.${b.status}`), tone: STATUS_TONE[b.status], net: b.paidPaise - b.refundedPaise,
    date: fmtDate(b.createdAt.slice(0, 10)), rows: rowsOf(b), split: taxSplit(b), words: c.words ? amountInWords(b.totalPaise) : '',
  }
}
type Parts = ReturnType<typeof useParts>

function LogoBox({ x, size, round }: { x: Parts; size: number; round?: boolean }) {
  return (
    <span style={{ width: size, height: size, background: x.logo ? '#fff' : x.ac, borderRadius: round ? 999 : 14 }} className={`grid shrink-0 place-items-center overflow-hidden text-white shadow-sm ${x.logo ? 'ring-1 ring-slate-200' : ''}`}>
      {x.logo ? <img src={x.logo} alt="" className="h-full w-full object-cover" /> : <b style={{ fontSize: size * 0.38 }}>{initials(x.h.name)}</b>}
    </span>
  )
}

function Sign({ on }: { on: boolean }) {
  const { t } = useTranslation()
  if (!on) return null
  return (
    <div className="text-center text-[11px] text-slate-500">
      <svg width="120" height="30" viewBox="0 0 120 30" className="mx-auto" aria-hidden="true"><path d="M5 22c14-18 22 6 34-6s18-10 26 2 20-4 30-8 14 6 20 2" fill="none" stroke="#334155" strokeWidth="1.6" /></svg>
      <div className="mt-0.5 border-t border-slate-300 pt-1">{t('bills.signatory')}</div>
    </div>
  )
}

/** Always printed: HSN/SAC and the CGST/SGST split of every taxed rate. */
function TaxTable({ x, b }: { x: Parts; b: Shown }) {
  if (!x.split.length) return null
  return (
    <table className="mt-3 w-full text-[11px] text-slate-500">
      <thead><tr className="border-b border-slate-200 text-left"><th className="py-1 font-semibold">{x.t('bills.hsn')}</th><th className="py-1 text-right font-semibold">{x.t('bills.taxable')}</th>
        <th className="py-1 text-right font-semibold">CGST</th><th className="py-1 text-right font-semibold">SGST</th></tr></thead>
      <tbody>{x.split.map((s) => (
        <tr key={s.bp}><td className="py-1">{s.code || '—'}</td><td className="py-1 text-right">{money(s.amount)}</td>
          <td className="py-1 text-right">{money(s.cgst)} @{s.bp / 200}%</td><td className="py-1 text-right">{money(s.sgst)} @{s.bp / 200}%</td></tr>
      ))}</tbody>
      {b.lines.some((l) => l.exempt) && <tfoot><tr><td colSpan={4} className="pt-1 italic">{x.t('bills.exemptNote')}</td></tr></tfoot>}
    </table>
  )
}

function Extra({ x, b }: { x: Parts; b: Shown }) {
  return (
    <>
      {x.c.address && x.p.address && <p className="text-slate-500">{x.p.address}</p>}
      {b.diagnosis && <p className="mt-1 text-slate-500"><b>{x.t('bills.diagnosis')}:</b> {b.diagnosis}</p>}
    </>
  )
}

function Classic({ b }: { b: Shown }) {
  const x = useParts(b)
  return (
    <div className="relative overflow-hidden rounded-xl bg-white text-[13px] text-slate-800 shadow-sm ring-1 ring-slate-200" style={{ fontFeatureSettings: "'tnum'" }}>
      <div className="pointer-events-none absolute bottom-36 left-8 rotate-[-12deg] rounded-lg border-[3px] px-3 py-1 text-xl font-black uppercase tracking-[.2em] opacity-[.18]" style={{ borderColor: x.open ? '#e11d48' : '#059669', color: x.open ? '#e11d48' : '#059669' }}>{x.st}</div>
      <div className="flex flex-wrap items-start gap-4 p-6 pb-4"><LogoBox x={x} size={56} />
        <div className="min-w-0 flex-1"><p className="text-lg font-bold" style={{ color: x.ac }}>{x.h.name}</p>{x.h.legalName && x.h.legalName !== x.h.name && <p className="text-xs font-semibold text-slate-600">{x.h.legalName}</p>}
          <p className="text-xs text-slate-500">{[b.header.branch, x.h.address].filter(Boolean).join(' · ')}</p><p className="text-xs text-slate-500">{[x.h.phone, x.h.email].filter(Boolean).join(' · ')}</p></div>
        <div className="text-right"><p className="text-xs font-bold uppercase tracking-[.2em] text-slate-400">{x.title}</p><p className="mt-1 font-mono text-base font-semibold">{b.number}</p><p className="text-xs text-slate-500">{x.date}</p></div></div>
      <div className="h-1" style={{ background: `linear-gradient(90deg,${x.ac},${x.ac}55)` }} />
      <div className="grid grid-cols-3 gap-4 px-6 py-4 text-xs">
        <div><p className="font-semibold uppercase tracking-wider text-slate-400">{x.t('bills.billedTo')}</p><p className="mt-1 text-sm font-semibold">{x.p.name}</p><p className="text-slate-500">{x.who}</p><Extra x={x} b={b} /></div>
        <div><p className="font-semibold uppercase tracking-wider text-slate-400">{x.t('bills.payer')}</p><p className="mt-1 text-sm font-semibold">{x.t('bills.self')}</p><p className="text-slate-500">{x.h.gstin ? `GSTIN ${x.h.gstin}` : ''}</p></div>
        <div className="text-right"><p className="font-semibold uppercase tracking-wider text-slate-400">{x.t('bills.status')}</p><p className="mt-1"><Badge tone={x.tone}>{x.st}</Badge></p>{x.open && <p className="mt-1 font-semibold text-rose-600">{x.t('bills.dueAmount', { amount: inr(b.duePaise) })}</p>}</div></div>
      <div className="px-6"><table className="w-full"><thead><tr className="text-left text-[11px] uppercase tracking-wider" style={{ background: `${x.ac}12`, color: x.ac }}><th className="rounded-l-lg px-3 py-2">#</th><th className="px-3 py-2">{x.t('bills.description')}</th><th className="px-3 py-2 text-right">{x.t('bills.qty')}</th><th className="px-3 py-2 text-right">{x.t('bills.rate')}</th><th className="rounded-r-lg px-3 py-2 text-right">{x.t('bills.amount')}</th></tr></thead>
        <tbody>{x.rows.map((r) => <tr key={r.n} className="border-b border-slate-100"><td className="px-3 py-2 text-slate-400">{r.n}</td><td className="px-3 py-2 font-medium">{r.d}{r.code && <span className="ml-1 text-[11px] font-normal text-slate-400">{r.code}</span>}{r.sub && <span className="block text-[11px] font-normal text-slate-500">{r.sub}</span>}</td><td className="px-3 py-2 text-right">{r.q}</td><td className="px-3 py-2 text-right">{money(r.r)}</td><td className="px-3 py-2 text-right font-medium">{money(r.a)}</td></tr>)}</tbody></table>
        <TaxTable x={x} b={b} /></div>
      <div className="flex flex-wrap items-end justify-between gap-4 px-6 py-4"><p className="max-w-[55%] text-xs italic text-slate-500">{x.words}</p>
        <dl className="w-56 space-y-1 text-right text-xs"><div className="flex justify-between"><dt className="text-slate-500">{x.t('bills.subtotal')}</dt><dd>{money(b.subtotalPaise)}</dd></div>
          {b.discountPaise > 0 && <div className="flex justify-between"><dt className="text-slate-500">{x.t('bills.discount')}</dt><dd>−{money(b.discountPaise)}</dd></div>}
          <div className="flex justify-between"><dt className="text-slate-500">GST</dt><dd>{b.taxPaise ? money(b.taxPaise) : x.t('bills.exempt')}</dd></div>
          {b.roundPaise !== 0 && <div className="flex justify-between"><dt className="text-slate-500">{x.t('bills.roundOff')}</dt><dd>{money(b.roundPaise)}</dd></div>}
          <div className="flex justify-between border-t border-slate-200 pt-1 text-sm font-bold"><dt>{x.t('bills.total')}</dt><dd>{money(b.totalPaise)}</dd></div>
          <div className="flex justify-between text-emerald-700"><dt>{x.t('bills.paid')}</dt><dd>{money(x.net)}</dd></div>
          {x.open && <div className="mt-1 flex justify-between rounded-lg px-2 py-1.5 text-sm font-bold text-white" style={{ background: x.ac }}><dt>{x.t('bills.balance')}</dt><dd>{money(b.duePaise)}</dd></div>}</dl></div>
      <div className="flex flex-wrap items-end justify-between gap-4 border-t border-dashed border-slate-200 px-6 py-4"><div /><p className="max-w-[240px] text-center text-[11px] text-slate-500">{x.c.footer ? x.t('bills.footer') : ''}</p><Sign on={x.c.signature} /></div></div>
  )
}

function Minimal({ b }: { b: Shown }) {
  const x = useParts(b)
  return (
    <div className="rounded-xl bg-white p-7 text-[13px] text-slate-700 shadow-sm ring-1 ring-slate-200" style={{ fontFeatureSettings: "'tnum'" }}>
      <div className="flex flex-wrap items-start justify-between gap-4"><div><p className="text-xs font-semibold uppercase tracking-[.25em] text-slate-900">{x.h.name}</p><p className="mt-1 text-xs text-slate-500">{[b.header.branch, x.h.address].filter(Boolean).join(' · ')}</p></div>
        <div className="text-right"><p className="text-4xl font-extralight tracking-tight text-slate-900">{x.title}</p><p className="font-mono text-xs text-slate-500">{b.number} · {x.date}</p></div></div>
      <div className="mt-8 grid grid-cols-3 gap-4 text-xs"><div><p className="text-[10px] uppercase tracking-[.2em] text-slate-400">{x.t('bills.to')}</p><p className="mt-1 text-slate-900">{x.p.name}</p><p className="text-slate-500">{x.who}</p><Extra x={x} b={b} /></div>
        <div><p className="text-[10px] uppercase tracking-[.2em] text-slate-400">{x.t('bills.payer')}</p><p className="mt-1 text-slate-900">{x.t('bills.self')}</p></div>
        <div className="text-right"><p className="text-[10px] uppercase tracking-[.2em] text-slate-400">{x.t('bills.status')}</p><p className="mt-1 inline-flex items-center gap-1.5 text-slate-900"><span className={`h-2 w-2 rounded-full ${x.open ? 'bg-rose-500' : 'bg-emerald-500'}`} />{x.st}</p></div></div>
      <table className="mt-8 w-full"><thead><tr className="border-b border-slate-900 text-left text-[10px] uppercase tracking-[.2em] text-slate-400"><th className="py-2 font-normal">{x.t('bills.item')}</th><th className="py-2 text-right font-normal">{x.t('bills.qty')}</th><th className="py-2 text-right font-normal">{x.t('bills.rate')}</th><th className="py-2 text-right font-normal">{x.t('bills.amount')}</th></tr></thead>
        <tbody>{x.rows.map((r) => <tr key={r.n} className="border-b border-slate-100"><td className="py-2.5 text-slate-900">{r.d}{r.code && <span className="ml-1 text-[11px] text-slate-400">{r.code}</span>}{r.sub && <span className="block text-[11px] text-slate-500">{r.sub}</span>}</td><td className="py-2.5 text-right">{r.q}</td><td className="py-2.5 text-right">{money(r.r)}</td><td className="py-2.5 text-right text-slate-900">{money(r.a)}</td></tr>)}</tbody></table>
      <TaxTable x={x} b={b} />
      <div className="mt-6 flex flex-wrap items-end justify-between gap-6"><div className="space-y-1 text-xs text-slate-500"><p>{x.t('bills.total')} {money(b.totalPaise)} · {x.t('bills.paid')} {money(x.net)}{b.taxPaise ? ` · GST ${money(b.taxPaise)}` : ''}{b.discountPaise ? ` · ${x.t('bills.discount')} ${money(b.discountPaise)}` : ''}{b.roundPaise ? ` · ${x.t('bills.roundOff')} ${money(b.roundPaise)}` : ''}</p><p className="italic">{x.words}</p></div>
        <div className="text-right"><p className="text-[10px] uppercase tracking-[.2em] text-slate-400">{x.t(x.open ? 'bills.amountDue' : 'bills.totalPaid')}</p><p className="text-3xl font-light text-slate-900">{inr(x.open ? b.duePaise : x.net)}</p></div></div>
      <div className="mt-8 flex flex-wrap items-end justify-between gap-4 border-t border-slate-200 pt-4"><div /><Sign on={x.c.signature} /></div>
      <p className="mt-4 text-center text-[11px] text-slate-400">{[x.c.footer ? x.t('bills.footer') : '', x.h.phone, x.h.gstin ? `GSTIN ${x.h.gstin}` : ''].filter(Boolean).join(' · ')}</p></div>
  )
}

function Modern({ b }: { b: Shown }) {
  const x = useParts(b)
  return (
    <div className="overflow-hidden rounded-2xl bg-white text-[13px] text-slate-700 shadow-sm ring-1 ring-slate-200" style={{ fontFeatureSettings: "'tnum'" }}>
      <div className="relative overflow-hidden p-6 text-white" style={{ background: `linear-gradient(135deg,${x.ac},${x.ac}cc 60%,${x.ac}99)` }}>
        <div className="absolute -right-10 -top-12 h-40 w-40 rounded-full bg-white/10" /><div className="absolute -bottom-16 right-28 h-32 w-32 rounded-full bg-white/10" />
        <div className="relative flex flex-wrap items-center gap-4"><LogoBox x={x} size={52} round /><div className="min-w-0 flex-1"><p className="text-lg font-bold">{x.h.name}</p><p className="text-xs text-white/75">{x.title} {b.number}{x.h.gstin ? ` · GSTIN ${x.h.gstin}` : ''}</p></div>
          <div className="text-right"><p className="text-[11px] uppercase tracking-wider text-white/70">{x.t(x.open ? 'bills.amountDue' : 'bills.paidFull')}</p><p className="text-3xl font-extrabold">{inr(x.open ? b.duePaise : b.totalPaise)}</p>
            <span className="mt-1 inline-flex items-center gap-1 rounded-full bg-white/20 px-2.5 py-0.5 text-[11px] font-semibold">{x.open ? <Clock className="h-3 w-3" /> : <CircleCheck className="h-3 w-3" />}{x.st}</span></div></div></div>
      <div className="grid grid-cols-2 gap-3 p-5 text-xs"><div className="rounded-xl bg-slate-50 p-3"><p className="text-slate-400">{x.t('bills.billedTo')}</p><p className="mt-0.5 text-sm font-semibold text-slate-900">{x.p.name}</p><p className="text-slate-500">{x.who}</p><Extra x={x} b={b} /></div>
        <div className="rounded-xl bg-slate-50 p-3"><p className="text-slate-400">{x.t('bills.issued')}</p><p className="mt-0.5 text-sm font-semibold text-slate-900">{x.date}</p><p className="text-slate-500">{[b.header.branch, `${x.t('bills.payer')}: ${x.t('bills.self')}`].filter(Boolean).join(' · ')}</p></div></div>
      <ul className="space-y-1.5 px-5">{x.rows.map((r) => (
        <li key={r.n} className="flex items-center gap-3 rounded-xl border border-slate-100 px-3 py-2.5"><span className="grid h-7 w-7 shrink-0 place-items-center rounded-lg text-[11px] font-bold" style={{ background: `${x.ac}14`, color: x.ac }}>{r.n}</span>
          <span className="min-w-0 flex-1"><span className="block truncate font-medium text-slate-900">{r.d}{r.code && <span className="ml-1 text-[11px] font-normal text-slate-400">{r.code}</span>}</span><span className="text-xs text-slate-500">{r.q} × {money(r.r)}{r.sub ? ` · ${r.sub}` : ''}</span></span><span className="font-semibold text-slate-900">{money(r.a)}</span></li>
      ))}</ul>
      <div className="px-5"><TaxTable x={x} b={b} /></div>
      <div className="m-5 rounded-xl p-4" style={{ background: `${x.ac}0d` }}>
        {b.discountPaise > 0 && <div className="flex justify-between text-xs"><span className="text-slate-500">{x.t('bills.discount')}</span><b>−{money(b.discountPaise)}</b></div>}
        {b.roundPaise !== 0 && <div className="flex justify-between text-xs"><span className="text-slate-500">{x.t('bills.roundOff')}</span><b>{money(b.roundPaise)}</b></div>}
        <div className="flex justify-between text-xs"><span className="text-slate-500">{x.t('bills.total')}{b.taxPaise ? ` (${x.t('bills.inclGst', { amount: money(b.taxPaise) })})` : ''}</span><b>{money(b.totalPaise)}</b></div>
        <div className="mt-1 flex justify-between text-xs"><span className="text-slate-500">{x.t('bills.paid')}</span><b className="text-emerald-700">{money(x.net)}</b></div>
        <div className="mt-2 flex justify-between border-t border-slate-200 pt-2 text-sm font-bold" style={{ color: x.ac }}><span>{x.t(x.open ? 'bills.balance' : 'bills.balanceNil')}</span><span>{money(b.duePaise)}</span></div>
        {x.words && <p className="mt-1 text-[11px] italic text-slate-500">{x.words}</p>}</div>
      <div className="flex flex-wrap items-end justify-between gap-4 px-5 pb-5"><div /><Sign on={x.c.signature} /></div>
      <p className="px-5 py-3 text-center text-[11px] text-white" style={{ background: x.ac }}>{[x.c.footer ? x.t('bills.footer') : '', x.h.phone].filter(Boolean).join(' · ')}</p></div>
  )
}

export function BillSheet({ b }: { b: Shown }) {
  return b.template === 'minimal' ? <Minimal b={b} /> : b.template === 'modern' ? <Modern b={b} /> : <Classic b={b} />
}
