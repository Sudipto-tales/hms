import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { cardInitials, memberSince, qrSvg, themeOf, type CardData } from './card.ts'
import './healthcard.css'

/** demo patient-card.js html(): a two-sided card that flips on tap or Enter. */
export function HealthCard({ d, link, width = 'min(100%,360px)', flipped, onFlip }: { d: CardData; link: string; width?: string; flipped?: boolean; onFlip?: () => void }) {
  const { t } = useTranslation()
  const [own, setOwn] = useState(false)
  const flip = flipped ?? own
  const toggle = () => (onFlip ? onFlip() : setOwn(!own))
  const [a, b, c] = themeOf(d)
  const sex = d.g === 'F' ? t('patients.sexes.F') : d.g === 'M' ? t('patients.sexes.M') : d.g === 'O' ? t('patients.sexes.O') : d.g
  return (
    <div className="pc-wrap" style={{ width }}>
      <div className={`pc ${flip ? 'flip' : ''}`} style={{ '--a': a, '--b': b, '--c': c, '--w': '100%' } as React.CSSProperties} role="button" tabIndex={0}
        aria-label={t('card.label', { name: d.n })} aria-pressed={flip} onClick={toggle} onKeyDown={(e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); toggle() } }}>
        <div className="pc-in">
          <div className="pc-f">
            <div className="pc-grid" /><div className="pc-mono" aria-hidden="true">{cardInitials(d.n)}</div>
            <div className="pc-top"><span className="pc-logo">{d.lg ? <img src={d.lg} alt="" /> : cardInitials(d.h || 'H')}</span><span><b style={{ display: 'block', fontSize: '1.1em' }}>{d.h || t('card.hospital')}</b><span style={{ opacity: 0.8, letterSpacing: '.18em', textTransform: 'uppercase', fontSize: '.78em' }}>{t('card.title')}</span></span></div>
            {d.b && d.b !== '—' && <span className="pc-blood"><svg width="10" height="12" viewBox="0 0 10 12" aria-hidden="true"><path d="M5 0C5 0 0 5.6 0 8a5 5 0 0 0 10 0C10 5.6 5 0 5 0Z" fill="#e11d48" /></svg>{d.b}</span>}
            <span className="pc-chip" />
            <svg className="pc-nfc" viewBox="0 0 24 24" fill="none" stroke="#fff" strokeWidth="2" strokeLinecap="round" aria-hidden="true"><path d="M8.5 7a7 7 0 0 1 0 10" /><path d="M12 4.5a11 11 0 0 1 0 15" /><path d="M5 9.5a3.5 3.5 0 0 1 0 5" /></svg>
            <div className="pc-name">{d.n}</div><div className="pc-id">{String(d.m).replace(/-/, ' · ')}</div>
            <span className="pc-hint"><svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" aria-hidden="true"><path d="M21 12a9 9 0 1 1-3-6.7L21 8" /><path d="M21 3v5h-5" /></svg>{t('card.tap')}</span>
          </div>
          <div className="pc-b">
            <div className="pc-stripe" />
            <div className="pc-body">
              {/* qrcode-generator builds the SVG from the link alone; no user markup goes in. */}
              <div className="pc-qr" role="img" aria-label={t('card.qr')} dangerouslySetInnerHTML={{ __html: qrSvg(link) }} />
              <dl className="pc-dl">
                <div><dt>{t('card.patient')}</dt><dd>{d.n}</dd></div><div><dt>{t('patients.mrn')}</dt><dd>{d.m}</dd></div>
                <div><dt>{t('patients.ageSex')}</dt><dd>{d.a} / {sex}</dd></div><div><dt>{t('card.blood')}</dt><dd>{d.b || '—'}</dd></div>
                <div><dt>{t('patients.allergies')}</dt><dd className={d.al ? 'al' : ''}>{d.al || t('patients.noneKnown')}</dd></div><div><dt>{t('patients.phone')}</dt><dd>{d.ph || '—'}</dd></div>
                <div><dt>{t('card.since')}</dt><dd>{d.r ? memberSince(d.r) : '—'}</dd></div><div><dt>{t('patients.homeBranch')}</dt><dd>{d.br || '—'}</dd></div>
              </dl>
            </div>
            <div className="pc-foot"><span>{t('card.foot', { who: d.hp || d.h })}</span><span className="pc-sig">{d.h}</span></div>
          </div>
        </div>
      </div>
    </div>
  )
}
