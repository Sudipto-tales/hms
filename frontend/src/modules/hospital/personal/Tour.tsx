import { X } from 'lucide-react'
import { useEffect, useLayoutEffect, useRef, useState, type CSSProperties } from 'react'
import { createPortal } from 'react-dom'
import { useTranslation } from 'react-i18next'
import { Button, IconButton } from '../../../ui/Button.tsx'

const STEPS = ['menu', 'place', 'page', 'search', 'bell', 'lang', 'helper'] as const
type Step = (typeof STEPS)[number]
const seen = (s: Step) => {
  const el = document.querySelector<HTMLElement>(`[data-tour="${s}"]`)
  // The menu and the branch sit in the sidebar, which phones keep closed.
  return el && !((s === 'menu' || s === 'place') && window.innerWidth < 1024) ? el : null
}

/** demo startTour: each step points at the real thing; what this person doesn't have is left out. */
export function Tour({ onEnd }: { onEnd: () => void }) {
  const { t } = useTranslation()
  const [steps] = useState(() => STEPS.filter(seen))
  const [at, setAt] = useState(0)
  const [spot, setSpot] = useState<CSSProperties>({})
  const [pop, setPop] = useState<CSSProperties>({})
  const box = useRef<HTMLDivElement>(null)
  const step = steps[at]

  useLayoutEffect(() => {
    if (!step) return
    const place = () => {
      const el = seen(step), p = box.current
      if (!el || !p) return
      const r = el.getBoundingClientRect(), w = window.innerWidth, h = window.innerHeight
      const tall = Math.min(r.height, h - Math.max(0, r.top) - 8)
      setSpot({ left: r.left - 6, top: Math.max(4, r.top - 6), width: r.width + 12, height: tall + 12 })
      const beside = step === 'menu', big = r.height > h * 0.6 && !beside
      const top = beside ? 120 : big ? Math.max(80, r.top + 20) : r.bottom + 14 + p.offsetHeight > h ? r.top - p.offsetHeight - 14 : r.bottom + 14
      const left = beside ? r.right + 14 : big ? w / 2 - p.offsetWidth / 2 : r.left
      setPop({ left: Math.min(Math.max(8, left), w - p.offsetWidth - 8), top: Math.max(8, top) })
    }
    place()
    window.addEventListener('resize', place)
    return () => window.removeEventListener('resize', place)
  }, [step])

  useEffect(() => { box.current?.focus() }, [at])
  if (!step) return null
  const [title, text] = t(`me.steps.${step}`, { returnObjects: true }) as unknown as [string, string]
  const last = at === steps.length - 1
  return createPortal(
    <div className="fixed inset-0 z-[90] print:hidden">
      <div className="pointer-events-none absolute rounded-2xl ring-2 ring-teal-400 transition-all duration-300 motion-reduce:transition-none" style={{ ...spot, boxShadow: '0 0 0 9999px rgb(15 23 42 / .55)' }} />
      <div ref={box} role="dialog" aria-modal="true" aria-label={title} tabIndex={-1} style={pop} onKeyDown={(e) => { if (e.key === 'Escape') onEnd() }}
        className="absolute w-80 max-w-[calc(100vw-1rem)] rounded-2xl border border-slate-200 bg-white p-4 shadow-2xl outline-none dark:border-slate-700 dark:bg-slate-900">
        <div className="flex items-center justify-between"><span className="text-[11px] font-semibold uppercase tracking-wider text-teal-700 dark:text-teal-400">{t('me.tourStep', { n: at + 1, all: steps.length })}</span><IconButton icon={X} label={t('me.tourEnd')} onClick={onEnd} /></div>
        <p className="mt-1 font-semibold">{title}</p>
        <p className="mt-1 text-[13px] leading-relaxed text-slate-500 dark:text-slate-400">{text}</p>
        <div className="mt-4 flex justify-end gap-2">
          {at > 0 && <Button onClick={() => setAt(at - 1)}>{t('common.back')}</Button>}
          <Button kind="primary" onClick={() => (last ? onEnd() : setAt(at + 1))}>{t(last ? 'me.finish' : 'me.next')}</Button>
        </div>
      </div>
    </div>, document.body)
}
