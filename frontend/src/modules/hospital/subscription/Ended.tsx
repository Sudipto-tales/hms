import { CalendarX, Hourglass, LogOut, Phone, Receipt, RotateCcw } from 'lucide-react'
import { useEffect } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { fmtDate } from '../../../lib/date.ts'
import { Note } from '../../../ui/display.tsx'
import { initials, TONES } from '../../../ui/styles.ts'
import { useHospital, useMe, useSession } from '../session.ts'

/** Subscription ended (Doc 08 §6): the admin is sent to renew; everyone else is told whom to call. Demo: renderExpired. */
export function Ended() {
  const { t } = useTranslation()
  const me = useMe()
  const { name } = useHospital()
  const { signOut } = useSession()
  const admin = me.user.admin
  useEffect(() => { document.title = `${t(admin ? 'hsub.renewTitle' : 'hsub.endedHead')} · HMS` }, [admin, t])

  return (
    <>
      <div className="mb-6">
        <p className="mb-1.5 text-[13px] text-slate-500 dark:text-slate-400">{t('hsub.endedCrumb')}</p>
        <h1 className="text-2xl font-bold tracking-tight text-slate-900 sm:text-[28px] dark:text-white">{t(admin ? 'hsub.renewTitle' : 'hsub.endedHead')}</h1>
        <p className="mt-1 text-sm text-slate-500 dark:text-slate-400">{name} · {window.location.hostname}</p>
      </div>
      <div className="fade-in mx-auto max-w-xl rounded-2xl border border-slate-200 bg-white p-8 text-center shadow-card dark:border-slate-800 dark:bg-slate-900">
        <span className={`mx-auto grid h-14 w-14 place-items-center rounded-2xl ${TONES.rose}`}><CalendarX className="h-7 w-7" /></span>
        {admin ? (
          <>
            <h2 className="mt-5 text-xl font-semibold text-slate-900 dark:text-white">{t('hsub.adminEnded', { name })}</h2>
            <p className="mt-2 text-sm text-slate-500 dark:text-slate-400">{t('hsub.adminEndedText')}</p>
            <div className="mt-6 flex flex-wrap justify-center gap-2">
              <Link to="/subscription" className="inline-flex h-10 items-center gap-2 rounded-xl bg-teal-600 px-5 text-sm font-semibold text-white hover:bg-teal-700"><RotateCcw className="h-4 w-4" />{t('hsub.renew')}</Link>
            </div>
          </>
        ) : (
          <>
            <h2 className="mt-5 text-xl font-semibold text-slate-900 dark:text-white">{t('hsub.staffEnded')}</h2>
            <p className="mt-2 text-sm text-slate-500 dark:text-slate-400">{t('hsub.staffEndedText', { name })}</p>
            {me.contact && (
              <div className="mx-auto mt-6 flex max-w-sm items-center gap-3 rounded-xl border border-slate-200 p-3 text-left dark:border-slate-700">
                <span className="grid h-10 w-10 shrink-0 place-items-center rounded-full bg-teal-50 text-sm font-bold text-teal-700 dark:bg-teal-500/10 dark:text-teal-300">{initials(me.contact.name)}</span>
                <div className="min-w-0 flex-1"><p className="text-sm font-semibold text-slate-900 dark:text-white">{me.contact.name}</p><p className="text-xs text-slate-500">{t('hsub.administrator')}{me.contact.phone && ` · ${me.contact.phone}`}</p></div>
                {me.contact.phone && <a href={`tel:${me.contact.phone}`} className="rounded-lg p-2 text-teal-700 hover:bg-teal-50 dark:text-teal-400 dark:hover:bg-teal-500/10" aria-label={t('hsub.call', { name: me.contact.name })}><Phone className="h-4 w-4" /></a>}
              </div>
            )}
            <p className="mt-4 text-xs text-slate-400">{t('hsub.safe')}</p>
            <button type="button" onClick={() => void signOut()} className="mt-5 inline-flex h-10 items-center gap-2 rounded-xl border border-slate-200 px-4 text-sm font-semibold hover:bg-slate-50 dark:border-slate-700 dark:hover:bg-slate-800"><LogOut className="h-4 w-4" />{t('shell.signOut')}</button>
          </>
        )}
      </div>
    </>
  )
}

/** For the admin only: the invoice is out, or the renewal date has passed. */
export function Banner() {
  const { t } = useTranslation()
  const { user, subscription: s } = useMe()
  if (!user.admin || !s) return null
  if (s.status === 'grace') {
    return <div className="mb-5"><Note tone="rose" icon={Hourglass}><b>{t('hsub.bannerGrace', { date: fmtDate(s.renewsAt) })}</b> {t('hsub.bannerGraceText', { date: fmtDate(s.graceEndsAt) })} <Link to="/subscription" className="font-semibold underline">{t('hsub.bannerLink')}</Link></Note></div>
  }
  if (s.status === 'due' && s.daysLeft <= 15) {
    return <div className="mb-5"><Note tone="amber" icon={Receipt}><b>{t('hsub.bannerDue', { date: fmtDate(s.renewsAt), count: Math.max(0, s.daysLeft) })}</b> <Link to="/subscription" className="font-semibold underline">{t('hsub.bannerLink')}</Link></Note></div>
  }
  return null
}
