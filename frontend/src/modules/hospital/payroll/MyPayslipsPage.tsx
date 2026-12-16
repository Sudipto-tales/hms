import { FileBadge, Printer } from 'lucide-react'
import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { inr } from '../../../lib/money.ts'
import { printSheet } from '../../../lib/print.ts'
import { Button } from '../../../ui/Button.tsx'
import { CardHead } from '../../../ui/display.tsx'
import { Page } from '../../../ui/Page.tsx'
import { Empty, Failed, Loading } from '../../../ui/states.tsx'
import { CARD, TONES } from '../../../ui/styles.ts'
import { showMonth } from '../hr/hr.ts'
import { useHospital } from '../session.ts'
import { useMySlips } from './payroll.ts'
import { SlipSheet } from './Slip.tsx'

/** demo renderMyPayslips */
export default function MyPayslipsPage() {
  const { t } = useTranslation()
  const { name } = useHospital()
  const q = useMySlips()
  const [month, setMonth] = useState('')
  const sheet = useRef<HTMLDivElement>(null)
  const slips = q.data?.slips ?? []
  const s = slips.find((x) => x.month === month) ?? slips[0]
  return (
    <Page title={t('hshell.myPayslips')} sub={t('payroll.mySub')} crumbs={[[name, '/'], [t('hshell.myPayslips')]]}>
      {!q.data ? <div className={CARD}>{q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />}</div>
        : !s ? <div className={CARD}><Empty icon={FileBadge} title={t('payroll.noSlips')} text={t('payroll.noSlipsText')} /></div> : (
          <div className="fade-in grid gap-5 lg:grid-cols-[300px_minmax(0,1fr)]">
            <div className={`${CARD} self-start`}>
              <CardHead title={t('payroll.slips')} sub={`${slips[0].code} · ${t(`staff.jobs.${slips[0].jobType}`)}`} />
              <ul className="divide-y divide-slate-100 dark:divide-slate-800">{slips.map((x) => (
                <li key={x.month}><button type="button" aria-pressed={x === s} onClick={() => setMonth(x.month)} className={`flex w-full items-center gap-3 px-5 py-3 text-left transition ${x === s ? 'bg-teal-50 dark:bg-teal-500/10' : 'hover:bg-slate-50 dark:hover:bg-slate-800/40'}`}>
                  <span className={`grid h-9 w-9 place-items-center rounded-xl ${TONES.sky}`}><FileBadge className="h-4 w-4" /></span><span className="flex-1 text-sm font-medium">{showMonth(x.month)}</span><span className="text-sm tabular-nums text-slate-500">{inr(x.net)}</span></button></li>))}</ul>
            </div>
            <div className="space-y-4">
              <div ref={sheet}><SlipSheet slip={s} month={s.month} /></div>
              <Button kind="primary" icon={Printer} onClick={() => printSheet(sheet.current, 'A4')}>{t('payroll.print')}</Button>
            </div>
          </div>
        )}
    </Page>
  )
}
