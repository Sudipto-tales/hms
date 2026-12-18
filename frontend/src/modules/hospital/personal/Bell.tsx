import { useQueryClient } from '@tanstack/react-query'
import { Bell as BellIcon, CalendarCheck, CalendarRange, FileBadge, FlaskRound, PackageOpen, ScanLine, TriangleAlert, Boxes, type LucideIcon } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'
import { fmtDateTime } from '../../../lib/date.ts'
import { Menu } from '../../../ui/Menu.tsx'
import { TONES, type Tone } from '../../../ui/styles.ts'
import { useLive } from '../appointments/appointments.ts'
import { hospital } from '../api.ts'
import { useNotices, type Notice } from './personal.ts'

const LOOK: Record<string, [LucideIcon, Tone]> = {
  leave_asked: [CalendarCheck, 'amber'], leave_decided: [CalendarCheck, 'teal'], correction_decided: [CalendarCheck, 'teal'], roster_published: [CalendarRange, 'sky'], swap_asked: [CalendarRange, 'amber'], swap_decided: [CalendarRange, 'teal'],
  payslip_ready: [FileBadge, 'emerald'], lab_ready: [FlaskRound, 'sky'], lab_critical: [TriangleAlert, 'rose'], rad_ready: [ScanLine, 'sky'], rad_critical: [TriangleAlert, 'rose'],
  item_request: [PackageOpen, 'amber'], item_request_urgent: [PackageOpen, 'rose'], low_stock: [Boxes, 'amber'],
}

/** demo #notifWrap. New ones arrive by themselves. */
export function Bell() {
  const { t } = useTranslation()
  const q = useNotices()
  const qc = useQueryClient()
  const go = useNavigate()
  useLive('/me/notifications/stream', ['me', 'bell'])
  const list = (q.data?.list ?? []).filter((n) => n.kind in LOOK), unread = q.data?.unread ?? 0
  const read = (id: string | null) => hospital.post('/me/notifications/read', { id }).then(() => qc.invalidateQueries({ queryKey: ['me', 'bell'] }), () => {}) // still unread: it can be tried again
  const words = (n: Notice) => t(`me.kinds.${n.kind as 'lab_ready'}`, { ...n.params, status: n.params.status && t(`me.status.${n.params.status as 'approved'}`, { defaultValue: n.params.status }) })
  return (
    <Menu label={unread ? t('me.bellNew', { count: unread }) : t('me.bell')} width="w-96" className="relative rounded-lg p-2 text-slate-500 hover:bg-slate-100 hover:text-slate-800 dark:hover:bg-slate-800 dark:hover:text-white"
      trigger={<span data-tour="bell" className="block"><BellIcon className="h-5 w-5" />{unread > 0 && <span className="absolute right-0.5 top-0.5 grid h-4 min-w-4 place-items-center rounded-full bg-rose-600 px-1 text-[10px] font-bold text-white">{unread > 99 ? '99+' : unread}</span>}</span>}>
      {(close) => (
        <>
          <div className="flex items-center justify-between gap-3 px-2.5 py-2">
            <p className="text-sm font-semibold">{t('me.bell')}</p>
            {unread > 0 && <button type="button" role="menuitem" tabIndex={-1} className="rounded-lg px-2 py-1 text-xs font-semibold text-teal-700 hover:bg-teal-50 dark:text-teal-300 dark:hover:bg-teal-500/10" onClick={() => void read(null)}>{t('me.readAll')}</button>}
          </div>
          {list.length === 0 ? <div className="px-4 py-8 text-center text-sm text-slate-500"><p className="font-medium">{q.isError ? t('common.failed') : t('me.noBells')}</p>{!q.isError && <p className="mt-1 text-xs">{t('me.noBellsText')}</p>}</div> : (
            <div className="thin-scroll max-h-96 overflow-y-auto">
              {list.map((n) => {
                const [Icon, tone] = LOOK[n.kind]!
                return (
                  <button key={n.id} type="button" role="menuitem" tabIndex={-1} className="flex w-full gap-3 rounded-xl p-2.5 text-left outline-none hover:bg-slate-50 focus:bg-slate-50 dark:hover:bg-slate-700/50 dark:focus:bg-slate-700/50"
                    onClick={() => { close(); if (!n.read) void read(n.id); void go(n.link) }}>
                    <span className={`grid h-9 w-9 shrink-0 place-items-center rounded-xl ${TONES[tone]}`}><Icon className="h-4 w-4" /></span>
                    <span className="min-w-0 flex-1"><span className={`block text-[13px] ${n.read ? 'text-slate-500 dark:text-slate-400' : 'font-semibold'}`}>{words(n)}</span><span className="block text-[11px] text-slate-500">{fmtDateTime(n.at)}</span></span>
                    {!n.read && <span className="mt-1.5 h-2 w-2 shrink-0 rounded-full bg-teal-500"><span className="sr-only">{t('me.unread')}</span></span>}
                  </button>
                )
              })}
            </div>
          )}
        </>
      )}
    </Menu>
  )
}
