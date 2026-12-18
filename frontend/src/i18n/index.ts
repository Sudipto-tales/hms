import i18n from 'i18next'
import { initReactI18next } from 'react-i18next'
import { store } from '../lib/store.ts'
import { en } from './en.ts'

declare module 'i18next' {
  interface CustomTypeOptions {
    resources: { translation: typeof en }
  }
}

type Texts<T> = { [K in keyof T]?: T[K] extends string ? string : T[K] extends readonly string[] ? string[] : Texts<T[K]> }
/** A translation may leave keys out (they show in English), but can't have a key English lacks. */
export type Translation = Texts<typeof en>

export const LANGS = { en: 'English', hi: 'हिन्दी', bn: 'বাংলা' } as const
export type Lang = keyof typeof LANGS
export const isLang = (v: string | null): v is Lang => !!v && v in LANGS

const KEY = 'hms-lang'
const load = { hi: () => import('./hi.ts').then((m) => m.hi), bn: () => import('./bn.ts').then((m) => m.bn) }

void i18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  resources: { en: { translation: en } },
  interpolation: { escapeValue: false }, // React escapes
})

export async function setLang(lang: Lang) {
  if (lang !== 'en' && !i18n.hasResourceBundle(lang, 'translation')) i18n.addResourceBundle(lang, 'translation', await load[lang]())
  await i18n.changeLanguage(lang)
  document.documentElement.lang = lang
  store.set(KEY, lang)
}

export const savedLang = () => store.get(KEY)
const saved = savedLang()
if (isLang(saved) && saved !== 'en') void setLang(saved).catch(() => {}) // stays in English

export default i18n
