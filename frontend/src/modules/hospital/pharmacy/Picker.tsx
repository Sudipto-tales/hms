import { Pause } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Note } from '../../../ui/display.tsx'
import { Empty, Failed, Loading } from '../../../ui/states.tsx'
import { CARD } from '../../../ui/styles.ts'
import { usePharmacyCounters, type Counter } from './pharmacy.ts'

const KEY = 'hms.pharmacy'

/** The pharmacy a page works at: a counter login has only its own; others choose (remembered on this device). */
export function WithPharmacy({ children }: { children: (ph: Counter, picker: ReactNode) => ReactNode }) {
  const { t } = useTranslation()
  const q = usePharmacyCounters()
  const [pick, setPick] = useState(() => localStorage.getItem(KEY) ?? '')
  if (!q.data) return <div className={CARD}>{q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />}</div>
  const list = q.data.pharmacies
  if (list.length === 0) return <div className={CARD}><Empty icon={Pause} title={t('pharm.noneTitle')} text={t('pharm.none')} /></div>
  const ph = list.find((x) => x.id === pick) ?? list.find((x) => x.status === 'active') ?? list[0]
  const choose = (id: string) => { localStorage.setItem(KEY, id); setPick(id) }
  const picker = list.length > 1
    ? <label><span className="sr-only">{t('pharm.pharmacy')}</span>
        <select className="field !h-9 !w-auto" value={ph.id} onChange={(e) => choose(e.target.value)}>
          {list.map((x) => <option key={x.id} value={x.id}>{x.name}{x.status === 'paused' ? ` · ${t('pharm.paused')}` : ''}</option>)}
        </select></label>
    : <span className="text-sm font-semibold">{ph.name}</span>
  return <>
    {ph.status === 'paused' && <div className="mb-4"><Note tone="amber" icon={Pause}><b>{t('pharm.pausedTitle', { name: ph.name })}</b> {t(ph.own ? 'pharm.pausedOwn' : 'pharm.pausedAdmin')}</Note></div>}
    {children(ph, picker)}
  </>
}
