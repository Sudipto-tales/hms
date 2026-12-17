import { Download, Eye, FileText, Pill, ScanLine } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { fmtDate } from '../../lib/date.ts'
import { Button } from '../../ui/Button.tsx'
import { Card } from '../../ui/display.tsx'
import { Modal } from '../../ui/Modal.tsx'
import { Empty } from '../../ui/states.tsx'
import { CARD, TONES } from '../../ui/styles.ts'
import { RxSheet, ScanPages } from '../hospital/prescriptions/dialogs.tsx'
import type { Rx } from '../hospital/prescriptions/rx.ts'
import { Loaded, PortalPage, SheetDialog } from './parts.tsx'
import { portal, useMe, usePerson, useRxs } from './portal.ts'

/** demo pages-people renderMyRx. */
export default function RxPage() {
  const { t } = useTranslation()
  const me = useMe()
  const { person } = usePerson()
  const q = useRxs()
  const [open, setOpen] = useState<{ rx: Rx; print: boolean } | null>(null)
  const close = () => setOpen(null)
  return (
    <PortalPage title={t('portal.nav.rx')} sub={t('portal.rxSub')}>
      <Loaded q={q}>{(d) => d.prescriptions.length === 0 ? <Card><Empty icon={FileText} title={t('portal.noRx')} text={t('portal.noRxText')} /></Card> : (
        <div className="grid gap-4 md:grid-cols-2">
          {d.prescriptions.map((r) => (
            <article key={r.id} className={`${CARD} p-5`}>
              <div className="flex items-start gap-3"><span className={`grid h-10 w-10 place-items-center rounded-xl ${TONES.sky}`}><FileText className="h-4 w-4" /></span>
                <div className="min-w-0 flex-1"><p className="font-semibold">{r.diagnosis || t('rx.scanned')}</p><p className="text-xs text-slate-500">{[fmtDate(r.createdAt), r.doctor, r.number].join(' · ')}</p></div></div>
              {r.kind === 'scan' && <div className="mt-4 flex items-center gap-3 rounded-xl bg-violet-50/70 p-3 dark:bg-violet-500/10"><ScanLine className="h-5 w-5 shrink-0 text-violet-600" /><p className="text-sm text-slate-600 dark:text-slate-300">{t('portal.scanNote', { count: r.pages })}</p></div>}
              {r.lines.length > 0 && <ul className="mt-4 space-y-2">{r.lines.map((l, i) => <li key={i} className="flex items-center gap-2 rounded-xl bg-slate-50 px-3 py-2 text-sm dark:bg-slate-800/50"><Pill className="h-4 w-4 text-violet-500" /><span className="flex-1 font-medium">{l.drug}</span><span className="text-xs text-slate-500">{[l.frequency, l.duration].filter(Boolean).join(' · ')}</span></li>)}</ul>}
              <div className="mt-4 flex gap-2">
                <Button size="h-8 px-3" icon={Eye} aria-label={t('portal.viewOf', { what: r.number })} onClick={() => setOpen({ rx: r, print: false })}>{t('portal.view')}</Button>
                {r.kind === 'typed' && <Button size="h-8 px-3" icon={Download} aria-label={t('portal.downloadOf', { what: r.number })} onClick={() => setOpen({ rx: r, print: true })}>{t('portal.download')}</Button>}
              </div>
            </article>
          ))}
        </div>
      )}</Loaded>
      {open?.rx.kind === 'typed' && <SheetDialog q={{ data: open.rx, isError: false, error: null, refetch: close }} title={open.rx.number} icon={FileText} size="A5" print={open.print} onClose={close}>
        {(rx) => <RxSheet rx={rx} branch={me.branches.find((b) => b.id === rx.branchId)?.name ?? ''} />}
      </SheetDialog>}
      {open?.rx.kind === 'scan' && <Modal title={open.rx.number} icon={ScanLine} tone="violet" size="max-w-xl" onClose={close} foot={false}>
        <ScanPages rx={open.rx} page={(id, n) => portal.get(`/p/${person.id}/prescriptions/${id}/pages/${n}`)} />
      </Modal>}
    </PortalPage>
  )
}
