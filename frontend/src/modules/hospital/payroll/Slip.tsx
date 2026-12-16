import { useTranslation } from 'react-i18next'
import { amountInWords, inr } from '../../../lib/money.ts'
import { showMonth } from '../hr/hr.ts'
import { useHospital } from '../session.ts'
import { paidDays, type Slip } from './payroll.ts'

const Row = ({ k, v }: { k: string; v: number }) => <p className="flex justify-between py-0.5"><span>{k}</span><span className="tabular-nums">{inr(v)}</span></p>

/** demo slipHTML, with the numbers the law asks for. */
export function SlipSheet({ slip: s, month }: { slip: Slip; month: string }) {
  const { t } = useTranslation()
  const { name } = useHospital()
  const ids = ([['pan', s.pan], ['uan', s.uan], ['esiNo', s.esiNo]] as const).filter(([, v]) => v)
  const cuts = ([['pf', s.pf], ['esi', s.esi], ['pt', s.pt], ['tds', s.tds]] as const).filter(([, v]) => v > 0)
  return (
    <div className="rounded-xl border border-slate-200 text-sm dark:border-slate-700">
      <div className="flex justify-between gap-4 border-b border-slate-200 p-4 dark:border-slate-700">
        <div><p className="font-bold text-teal-700 dark:text-teal-300">{name}</p><p className="text-xs text-slate-500">{t('payroll.slip')} · {showMonth(month)}</p></div>
        <div className="text-right"><p className="font-semibold">{s.name}</p><p className="text-xs text-slate-500">{s.code} · {t(`staff.jobs.${s.jobType}`)}</p></div>
      </div>
      {ids.length > 0 && <p className="border-b border-slate-200 px-4 py-2 text-xs text-slate-500 dark:border-slate-700">{ids.map(([k, v]) => `${t(`payroll.${k}`)}: ${v}`).join(' · ')}</p>}
      <div className="grid grid-cols-2 divide-x divide-slate-200 dark:divide-slate-700">
        <div className="p-4"><p className="mb-2 text-xs font-semibold uppercase text-slate-400">{t('payroll.earnings')}</p>
          <Row k={t('payroll.basic')} v={s.basic} /><Row k={t('payroll.hra')} v={s.hra} /><Row k={t('payroll.special')} v={s.special} />
          <div className="mt-1 border-t border-slate-100 pt-1 font-medium dark:border-slate-800"><Row k={t('payroll.gross')} v={s.gross} /></div></div>
        <div className="p-4"><p className="mb-2 text-xs font-semibold uppercase text-slate-400">{t('payroll.deductions')}</p>
          {s.lop > 0 && <Row k={t('payroll.lopDays', { n: s.lopHalves / 2 })} v={s.lop} />}
          {cuts.map(([k, v]) => <Row key={k} k={t(`payroll.${k}`)} v={v} />)}
          {s.lop + cuts.length === 0 && <p className="text-slate-400">—</p>}
          <div className="mt-1 border-t border-slate-100 pt-1 font-medium dark:border-slate-800"><Row k={t('payroll.allCuts')} v={s.gross - s.net} /></div></div>
      </div>
      <div className="border-t border-slate-200 bg-slate-50 p-4 dark:border-slate-700 dark:bg-slate-800/50">
        <div className="flex justify-between gap-4 font-semibold"><span>{t('payroll.netLine', { paid: paidDays(s), days: s.days })}{s.last4 && ` → ${s.bankName} ••${s.last4}`}</span><span className="tabular-nums">{inr(s.net)}</span></div>
        <p className="mt-1 text-xs text-slate-500">{amountInWords(s.net)}</p>
      </div>
      <p className="px-4 py-2 text-[11px] text-slate-500">{s.employerPf + s.employerEsi > 0 && `${t('payroll.employer', { pf: inr(s.employerPf), esi: inr(s.employerEsi) })} · `}{t('payroll.computer')}</p>
    </div>
  )
}
