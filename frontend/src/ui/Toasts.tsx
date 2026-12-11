import { X } from 'lucide-react'
import { useSyncExternalStore } from 'react'
import { useTranslation } from 'react-i18next'
import { TONES } from './styles.ts'
import { dismiss, snapshot, subscribe } from './toast.ts'

export function Toasts() {
  const { t } = useTranslation()
  const toasts = useSyncExternalStore(subscribe, snapshot)
  return (
    <div aria-live="polite" className="pointer-events-none fixed right-4 top-20 z-[100] flex w-80 max-w-[calc(100vw-2rem)] flex-col gap-2">
      {toasts.map(({ id, title, text, tone, icon: Icon, leaving }) => (
        <div key={id} className={`toast ${leaving ? 'leaving' : ''} pointer-events-auto flex items-start gap-3 rounded-2xl border border-slate-200 bg-white p-3.5 shadow-xl dark:border-slate-700 dark:bg-slate-800`}>
          <span className={`grid h-8 w-8 shrink-0 place-items-center rounded-lg ${TONES[tone]}`}><Icon className="h-4 w-4" /></span>
          <div className="min-w-0 flex-1">
            <p className="text-sm font-semibold text-slate-900 dark:text-white">{title}</p>
            {text && <p className="mt-0.5 text-xs text-slate-500 dark:text-slate-400">{text}</p>}
          </div>
          <button type="button" className="rounded p-0.5 text-slate-400 hover:text-slate-700 dark:hover:text-slate-200" aria-label={t('common.dismiss')} onClick={() => dismiss(id)}><X className="h-4 w-4" /></button>
        </div>
      ))}
    </div>
  )
}
