import { CircleX, Inbox, LoaderCircle, Lock, RefreshCw, type LucideIcon } from 'lucide-react'
import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from './Button.tsx'
import { TONES, type Tone } from './styles.ts'

export function Empty({ icon: Icon = Inbox, tone = 'slate', title, text, action }: { icon?: LucideIcon; tone?: Tone; title: string; text?: string; action?: ReactNode }) {
  return (
    <div className="grid place-items-center px-5 py-12 text-center">
      <span className={`grid h-12 w-12 place-items-center rounded-2xl ${TONES[tone]}`}><Icon className="h-6 w-6" /></span>
      <p className="mt-4 font-semibold text-slate-900 dark:text-white">{title}</p>
      {text && <p className="mt-1 max-w-md text-sm text-slate-500 dark:text-slate-400">{text}</p>}
      {action && <div className="mt-4">{action}</div>}
    </div>
  )
}

export function Loading() {
  const { t } = useTranslation()
  return (
    <div role="status" className="grid place-items-center px-5 py-12 text-slate-400">
      <LoaderCircle className="h-6 w-6 animate-spin" />
      <span className="sr-only">{t('common.loading')}</span>
    </div>
  )
}

export function Failed({ text, onRetry }: { text?: string; onRetry: () => void }) {
  const { t } = useTranslation()
  return <Empty icon={CircleX} tone="rose" title={t('common.failed')} text={text} action={<Button icon={RefreshCw} onClick={onRetry}>{t('common.tryAgain')}</Button>} />
}

export function NoAccess() {
  const { t } = useTranslation()
  return <Empty icon={Lock} tone="amber" title={t('common.noAccess')} text={t('common.noAccessText')} />
}
