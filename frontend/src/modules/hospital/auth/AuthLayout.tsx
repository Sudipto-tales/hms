import { CalendarCheck, FileCheck, HeartPulse, IndianRupee, KeyRound, LaptopMinimalCheck, ScanQrCode } from 'lucide-react'
import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { useHospital } from '../session.ts'
import { LangMenu } from '../personal/LangMenu.tsx'
import { ThemeButton } from '../../../ui/AppShell.tsx'

const rules = [['rule1', KeyRound], ['rule2', ScanQrCode], ['rule3', LaptopMinimalCheck]] as const
const patientRules = [['rule1', FileCheck], ['rule2', CalendarCheck], ['rule3', IndianRupee]] as const
/** patient: the portal's own words on the side panel. */
export function AuthLayout({ stepper, patient, children }: { stepper?: ReactNode; patient?: boolean; children: ReactNode }) {
  const { t } = useTranslation()
  const words = patient ? 'portal.door' : 'hlogin'
  const { theme } = useHospital()
  const name = theme?.displayName ?? t('brand.name')
  return (
    <div className="grid min-h-screen lg:grid-cols-[minmax(0,1fr)_minmax(0,1fr)]">
      <aside className={`relative hidden overflow-hidden bg-gradient-to-br from-teal-600 via-teal-700 ${theme ? 'to-teal-900' : 'to-cyan-900'} p-10 text-white lg:sticky lg:top-0 lg:flex lg:h-screen lg:flex-col xl:p-14 [@media(max-height:760px)]:py-8`}>
        {theme?.backgroundUrl && <><img src={theme.backgroundUrl} alt="" className="absolute inset-0 h-full w-full object-cover" /><div className="absolute inset-0 bg-teal-950/80" /></>}
        <div className="pointer-events-none absolute -right-24 -top-24 h-96 w-96 rounded-full bg-white/10 blur-2xl" />
        <div className="pointer-events-none absolute -bottom-32 -left-20 h-[28rem] w-[28rem] rounded-full bg-cyan-400/20 blur-3xl" style={theme ? { background: `${theme.accent}33` } : undefined} />
        <div className="relative flex items-center gap-3">
          {theme?.logoUrl ? <img src={theme.logoUrl} alt="" className="h-10 w-10 rounded-xl bg-white object-contain" /> : <div className="grid h-10 w-10 place-items-center rounded-xl bg-white/15 ring-1 ring-white/25 backdrop-blur"><HeartPulse className="h-5 w-5" /></div>}
          <div className="leading-tight">
            <p className="text-base font-bold tracking-tight">{name}</p>
            <p className="text-xs text-teal-100/80">{t(`${words}.sub`)}</p>
          </div>
        </div>
        <div className="relative my-auto max-w-md py-8 [@media(max-height:760px)]:py-4">
          <svg className="ecg mb-6 h-14 w-full text-teal-200/70 [@media(max-height:760px)]:hidden" viewBox="0 0 400 60" fill="none" aria-hidden="true">
            <path d="M0 30h120l10-14 12 30 14-44 14 50 10-22h40l8-8 8 8h164" stroke="currentColor" strokeWidth="2.5" strokeLinecap="round" strokeLinejoin="round" />
          </svg>
          <h2 className="text-3xl font-bold leading-tight tracking-tight xl:text-4xl">{t(`${words}.panelTitle`)}</h2>
          <p className="mt-4 text-[15px] leading-relaxed text-teal-50/85">{t(`${words}.panelText`)}</p>
          <ul className="mt-8 space-y-4 [@media(max-height:760px)]:mt-5 [@media(max-height:760px)]:space-y-3">
            {(patient ? patientRules : rules).map(([key, Icon]) => (
              <li key={key} className="flex gap-4">
                <span className="grid h-10 w-10 shrink-0 place-items-center rounded-xl bg-white/10 ring-1 ring-white/20"><Icon className="h-5 w-5" /></span>
                <div><p className="font-semibold">{t(`${words}.${key}`)}</p><p className="text-sm text-teal-50/75">{t(`${words}.${key}Text`)}</p></div>
              </li>
            ))}
          </ul>
        </div>
        <p className="relative text-xs text-teal-100/70">{t('hlogin.foot')}</p>
      </aside>

      <main className="flex min-w-0 flex-col px-4 py-5 sm:px-8">
        <header className="flex items-center justify-between">
          <div className="flex items-center gap-2.5 lg:invisible">
            {theme?.logoUrl ? <img src={theme.logoUrl} alt="" className="h-9 w-9 rounded-xl bg-white object-contain" /> : <div className={`grid h-9 w-9 place-items-center rounded-xl bg-gradient-to-br from-teal-500 ${theme ? 'to-teal-700' : 'to-cyan-700'} text-white shadow-sm`}><HeartPulse className="h-5 w-5" /></div>}
            <p className="text-[15px] font-bold tracking-tight text-slate-900 dark:text-white">{name}</p>
          </div>
          <LangMenu />
          <ThemeButton className="grid h-9 w-9 place-items-center rounded-lg border border-slate-200 bg-white text-slate-600 transition hover:bg-slate-100 dark:border-slate-800 dark:bg-slate-900 dark:text-slate-300 dark:hover:bg-slate-800" />
        </header>
        <div className="mx-auto flex w-full max-w-[440px] flex-1 flex-col justify-center py-8">
          {stepper}
          <section className="rounded-3xl border border-slate-200 bg-white p-6 shadow-card sm:p-8 dark:border-slate-800 dark:bg-slate-900" aria-live="polite">{children}</section>
        </div>
        <footer className="text-center text-xs text-slate-500">{t('hlogin.copyright')}</footer>
      </main>
    </div>
  )
}
