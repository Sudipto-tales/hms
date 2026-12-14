import { ScanLine, Siren } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { fmtDateTime } from '../../../lib/date.ts'
import { IconButton } from '../../../ui/Button.tsx'
import { Badge } from '../../../ui/display.tsx'
import { Failed, Loading } from '../../../ui/states.tsx'
import { TONES } from '../../../ui/styles.ts'
import { SheetDialog } from './dialogs.tsx'
import { RadBadge } from './RadiologyPage.tsx'
import { useStudiesOf } from './rad.ts'

/** The patient record's Imaging tab (demo openPatient), and the consultation's list of this visit's studies. */
export function StudyList({ by, id, none }: { by: 'patient' | 'encounter'; id: string; none?: boolean }) {
  const { t } = useTranslation()
  const q = useStudiesOf(by, id)
  const [open, setOpen] = useState('')
  if (!q.data) return q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />
  const list = q.data.orders
  if (!list.length) return none ? <p className="py-8 text-center text-sm text-slate-500">{t('rad.tabNone')}</p> : null
  return (
    <>
      <ul className="divide-y divide-slate-100 dark:divide-slate-800">
        {list.map((x) => (
          <li key={x.id} className="flex items-center gap-3 py-2.5">
            <span className={`grid h-8 w-8 place-items-center rounded-lg ${TONES.violet}`}><ScanLine className="h-4 w-4" /></span>
            <div className="min-w-0 flex-1 text-sm"><p className="truncate font-medium">{t(`rad.mod.${x.modality}`)} · {x.study}</p><p className="truncate text-xs text-slate-500">{x.number} · {fmtDateTime(x.slotAt)}{x.orderedBy && ` · ${x.orderedBy}`}</p></div>
            {x.critical && <Badge tone="rose" icon={Siren}>{t('lab.critical')}</Badge>}
            <RadBadge status={x.status} />
            {x.status === 'reported' && <IconButton icon={ScanLine} label={t('rad.viewReport', { study: x.study })} onClick={() => setOpen(x.id)} />}
          </li>
        ))}
      </ul>
      {open && <SheetDialog id={open} onClose={() => setOpen('')} />}
    </>
  )
}
