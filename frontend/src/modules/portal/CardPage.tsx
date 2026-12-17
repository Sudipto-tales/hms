import { CircleX, ExternalLink, HeartPulse, Link2, Lock, Printer, Rotate3d, ScanLine, Share2 } from 'lucide-react'
import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '../../ui/Button.tsx'
import { Card, Note } from '../../ui/display.tsx'
import { CARD, TONES } from '../../ui/styles.ts'
import { toast } from '../../ui/toast.ts'
import { cardUrl, type CardData } from '../hospital/patients/card.ts'
import { HealthCard } from '../hospital/patients/HealthCard.tsx'
import { useHospital } from '../hospital/session.ts'
import { Loaded, PortalPage } from './parts.tsx'
import { useCard, type Person } from './portal.ts'

const TIPS = [['scan', ScanLine], ['emergency', HeartPulse], ['share', Share2]] as const

/** demo pages-extras renderMyCard. */
export default function CardPage() {
  const { t } = useTranslation()
  const q = useCard()
  return (
    <PortalPage title={t('portal.nav.card')} sub={t('portal.cardSub')}>
      <Loaded q={q}>{(d) => (
        <div className="grid gap-6 lg:grid-cols-5">
          <div className={`${CARD} grid place-items-center overflow-hidden p-6 sm:p-10 lg:col-span-3`} style={{ background: 'radial-gradient(90% 70% at 50% 0%,rgba(13,148,136,.10),transparent 70%)' }}><Block p={d.card} token={d.token} /></div>
          <div className="space-y-4 lg:col-span-2">
            <Card className="p-5"><h2 className="font-semibold">{t('portal.cardTitle')}</h2><p className="mt-1 text-sm text-slate-500">{t('portal.cardText')}</p>
              <ul className="mt-4 space-y-3 text-sm">{TIPS.map(([key, Icon]) => <li key={key} className="flex gap-3"><span className={`grid h-9 w-9 shrink-0 place-items-center rounded-xl ${TONES.teal}`}><Icon className="h-4 w-4" /></span><span><b>{t(`portal.cardTips.${key}`)}</b><span className="block text-xs text-slate-500">{t(`portal.cardTips.${key}Text`)}</span></span></li>)}</ul></Card>
            <Note tone="sky" icon={Lock}>{t('portal.cardNote')}</Note>
          </div>
        </div>
      )}</Loaded>
    </PortalPage>
  )
}

function Block({ p, token }: { p: Person; token: string }) {
  const { t } = useTranslation()
  const { name } = useHospital()
  const area = useRef<HTMLDivElement>(null)
  const [flipped, setFlipped] = useState(false)
  const d: CardData = { n: p.name, m: p.mrn, a: p.age ?? '—', g: p.sex, b: p.blood ?? '—', al: p.allergies, ph: `•••• ${p.phone}`, r: p.registered, e: p.kin, h: name, hp: '', br: p.branch, lg: '' }
  const link = cardUrl(d, token)
  const copy = async () => {
    try { await navigator.clipboard.writeText(link); toast(t('card.linkCopied'), t('card.linkCopiedText')) } catch { toast(t('card.copyFailed'), '', 'rose', CircleX) }
  }
  const print = () => {
    area.current?.classList.add('print-area')
    window.print()
    setTimeout(() => area.current?.classList.remove('print-area'), 500)
  }
  return (
    <div className="flex w-full flex-col items-center">
      <div ref={area} className="pc-print-area flex w-full justify-center"><HealthCard d={d} link={link} width="min(100%,440px)" flipped={flipped} onFlip={() => setFlipped(!flipped)} /></div>
      <div className="mt-3 flex flex-wrap justify-center gap-2">
        <Button icon={Rotate3d} size="h-8 px-3" onClick={() => setFlipped(!flipped)}>{t('card.flip')}</Button>
        <Button icon={Link2} size="h-8 px-3" onClick={() => void copy()}>{t('card.copy')}</Button>
        <Button icon={ExternalLink} size="h-8 px-3" onClick={() => window.open(link, '_blank', 'noopener')}>{t('card.open')}</Button>
        <Button icon={Printer} size="h-8 px-3" onClick={print}>{t('card.print')}</Button>
      </div>
    </div>
  )
}
