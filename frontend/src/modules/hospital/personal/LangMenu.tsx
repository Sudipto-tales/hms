import { Check, CircleX, Languages } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { LANGS, setLang, type Lang } from '../../../i18n/index.ts'
import { Menu } from '../../../ui/Menu.tsx'
import { toast } from '../../../ui/toast.ts'

/** onPick keeps the choice with the person's login; without it (the sign-in page) this browser remembers it. */
export function LangMenu({ onPick }: { onPick?: (lang: Lang) => void }) {
  const { t, i18n } = useTranslation()
  const pick = (lang: Lang) => setLang(lang).then(() => onPick?.(lang), () => toast(t('me.langFailed'), '', 'rose', CircleX))
  return (
    <Menu label={t('me.lang')} width="w-64" className="rounded-lg p-2 text-slate-500 hover:bg-slate-100 hover:text-slate-800 dark:hover:bg-slate-800 dark:hover:text-white" trigger={<Languages data-tour="lang" className="h-5 w-5" />}>
      {(close) => (
        <>
          {(Object.keys(LANGS) as Lang[]).map((l) => (
            <button key={l} type="button" role="menuitem" tabIndex={-1} lang={l} className="flex w-full items-center gap-2.5 rounded-lg px-2.5 py-2 text-left text-sm outline-none hover:bg-slate-100 focus:bg-slate-100 dark:hover:bg-slate-700 dark:focus:bg-slate-700" onClick={() => { close(); void pick(l) }}>
              <span className="flex-1">{LANGS[l]}</span>{i18n.language === l && <Check className="h-4 w-4 text-teal-600" />}
            </button>
          ))}
          {i18n.language !== 'en' && <p className="px-2.5 py-2 text-[11px] text-slate-500">{t('me.draft')}</p>}
        </>
      )}
    </Menu>
  )
}
