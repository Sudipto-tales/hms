import { CloudOff, Printer } from 'lucide-react'
import { useEffect, useRef, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { ApiError } from '../../lib/api.ts'
import { printSheet } from '../../lib/print.ts'
import { Button } from '../../ui/Button.tsx'
import { Page } from '../../ui/Page.tsx'
import { Empty, Failed, Loading } from '../../ui/states.tsx'
import { Modal } from '../../ui/Modal.tsx'

export function PortalPage({ title, sub, children }: { title: string; sub?: string; children: ReactNode }) {
  const { t } = useTranslation()
  return <Page title={title} sub={sub} crumbs={[[t('portal.nav.home'), '/'], [title]]}>{children}</Page>
}

type Query<T> = { data?: T; isError: boolean; error: Error | null; refetch: () => unknown }

/** Loading, failed, switched off, or the content. */
export function Loaded<T>({ q, children }: { q: Query<T>; children: (data: T) => ReactNode }) {
  const { t } = useTranslation()
  if (q.data) return children(q.data)
  if (!q.isError) return <Loading />
  if (q.error instanceof ApiError && (q.error.code === 'module_paused' || q.error.code === 'module_disabled')) return <Empty icon={CloudOff} tone="amber" title={t('portal.unavailable')} text={t('portal.unavailableText')} />
  return <Failed onRetry={() => void q.refetch()} />
}

/** A printable sheet in a dialog. print: straight to the print window, where "Save as PDF" is the download. */
export function SheetDialog<T>({ q, title, icon, size = 'A4', print, extra, onClose, children }: {
  q: Query<T>; title: string; icon: Parameters<typeof Modal>[0]['icon']; size?: 'A4' | 'A5'; print?: boolean; extra?: ReactNode; onClose: () => void; children: (data: T) => ReactNode
}) {
  const { t } = useTranslation()
  const sheet = useRef<HTMLDivElement>(null)
  const printed = useRef(false)
  const ready = !!q.data
  useEffect(() => {
    if (!print || !ready || printed.current) return
    printed.current = true
    printSheet(sheet.current, size)
  }, [print, ready, size])
  return (
    <Modal title={title} icon={icon} tone="emerald" size="max-w-3xl" onClose={onClose}
      foot={ready && <>{extra}<Button kind="primary" icon={Printer} onClick={() => printSheet(sheet.current, size)}>{t('portal.printSave')}</Button></>}>
      <Loaded q={q}>{(d) => <div ref={sheet} className="overflow-x-auto rounded-xl ring-1 ring-slate-200 dark:ring-slate-700">{children(d)}</div>}</Loaded>
    </Modal>
  )
}
