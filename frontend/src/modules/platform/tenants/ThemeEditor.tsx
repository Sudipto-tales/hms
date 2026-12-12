import { CircleCheck, Image, ImageUp, Lock, Sparkles, Trash2, TriangleAlert, type LucideIcon } from 'lucide-react'
import { useId, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { whiteContrast } from '../../../lib/theme.ts'
import { IconButton } from '../../../ui/Button.tsx'
import { Note } from '../../../ui/display.tsx'
import { Field } from '../../../ui/form.tsx'
import { BTN, initials } from '../../../ui/styles.ts'
import { PALETTES, PICTURES, readable, type Look, type PictureKind } from './theme.ts'

const ICON: Record<PictureKind, LucideIcon> = { logo: ImageUp, background: Image, favicon: Sparkles }

type Props = {
  look: Look
  onLook: (change: Partial<Look>) => void
  pictures: Record<PictureKind, string>
  /** null: take it away */
  onPicture: (kind: PictureKind, file: File | null) => void
  onProblem: (text: string) => void
  busy?: boolean
  errors: Record<string, string>
  children?: ReactNode
}

export function ThemeEditor({ look, onLook, pictures, onPicture, onProblem, busy, errors, children }: Props) {
  const { t } = useTranslation()
  const id = useId()
  const contrast = whiteContrast(look.primary)
  const ok = readable(look)

  function pick(kind: PictureKind, input: HTMLInputElement) {
    const file = input.files?.[0]
    input.value = '' // the same file can be chosen again
    if (!file) return
    if (!['image/png', 'image/jpeg'].includes(file.type)) return onProblem(t('theme.wrongType'))
    if (file.size > PICTURES[kind] * 1024) return onProblem(t('theme.tooBig', { kb: PICTURES[kind] }))
    onProblem('')
    onPicture(kind, file)
  }

  return (
    <div className="grid gap-5 lg:grid-cols-5">
      <div className="space-y-5 lg:col-span-2">
        <Field label={t('theme.name')} required maxLength={100} hint={t('theme.nameHint')} value={look.displayName} onChange={(e) => onLook({ displayName: e.target.value })} error={errors.displayName} />
        <div>
          <p className="mb-2 text-[13px] font-medium text-slate-700 dark:text-slate-300">{t('theme.palettes')}</p>
          <div className="grid grid-cols-4 gap-2 sm:grid-cols-7 lg:grid-cols-4">
            {PALETTES.map((p) => {
              const on = p.primary === look.primary && p.accent === look.accent
              return (
                <button key={p.key} type="button" aria-pressed={on} onClick={() => onLook({ primary: p.primary, accent: p.accent })} className={`rounded-xl border p-2 text-center text-[11px] font-medium transition ${on ? 'border-teal-500 ring-2 ring-teal-500/20' : 'border-slate-200 hover:border-slate-300 dark:border-slate-700'}`}>
                  <span className="mx-auto mb-1 flex h-7 w-10 overflow-hidden rounded-lg"><span className="flex-1" style={{ background: p.primary }} /><span className="w-3" style={{ background: p.accent }} /></span>{t(`theme.palette.${p.key}`)}
                </button>
              )
            })}
          </div>
        </div>
        <div className="grid grid-cols-2 gap-3">
          {(['primary', 'accent'] as const).map((k) => (
            <label key={k} className="block">
              <span className="mb-1.5 block text-[13px] font-medium text-slate-700 dark:text-slate-300">{t(`theme.${k}`)}</span>
              <span className="flex items-center gap-2 rounded-xl border border-slate-200 p-1.5 dark:border-slate-700">
                <input type="color" value={look[k]} onChange={(e) => onLook({ [k]: e.target.value.toLowerCase() })} className="h-8 w-10 cursor-pointer rounded-lg border-0 bg-transparent" />
                <span className="font-mono text-xs">{look[k]}</span>
              </span>
            </label>
          ))}
        </div>
        <Note tone={ok ? 'emerald' : 'rose'} icon={ok ? CircleCheck : TriangleAlert}>{t('theme.contrast')} <b>{contrast.toFixed(2)} : 1</b> — {t(ok ? 'theme.passes' : 'theme.fails')}</Note>
        <div className="grid grid-cols-2 gap-3">
          {(['logo', 'background', 'favicon'] as const).map((kind) => {
            const Icon = ICON[kind]
            return (
              <div key={kind} className="flex items-center gap-1">
                <label htmlFor={`${id}-${kind}`} className={`inline-flex h-9 min-w-0 flex-1 cursor-pointer items-center justify-center gap-1.5 whitespace-nowrap rounded-xl px-3 text-sm font-semibold transition focus-within:ring-4 focus-within:ring-teal-500/20 ${BTN.ghost} ${busy ? 'pointer-events-none opacity-50' : ''}`}>
                  {pictures[kind] ? <img src={pictures[kind]} alt="" className="h-5 w-5 rounded object-contain" /> : <Icon className="h-4 w-4" />}
                  <span className="truncate">{t(`theme.upload.${kind}`)}</span>
                  <input id={`${id}-${kind}`} type="file" accept="image/png,image/jpeg" disabled={busy} className="sr-only" onChange={(e) => pick(kind, e.target)} />
                </label>
                {pictures[kind] && <IconButton icon={Trash2} disabled={busy} label={t(`theme.remove.${kind}`)} onClick={() => onPicture(kind, null)} />}
              </div>
            )
          })}
        </div>
        <p className="text-[11px] text-slate-500 dark:text-slate-400">{t('theme.files')}</p>
        {errors.image && <Note tone="rose" icon={TriangleAlert}>{errors.image}</Note>}
        <Note icon={Lock}>{t('theme.teamOnly')}</Note>
        {children}
      </div>
      <div className="lg:col-span-3">
        <p className="mb-2 text-[13px] font-medium text-slate-700 dark:text-slate-300">{t('theme.preview')}</p>
        <Preview look={look} pictures={pictures} />
      </div>
    </div>
  )
}

function Preview({ look: { displayName, primary, accent }, pictures }: { look: Look; pictures: Record<PictureKind, string> }) {
  const { t } = useTranslation()
  const name = displayName || t('theme.newTenant')
  const gradient = `linear-gradient(120deg, ${primary}, ${accent})`
  return (
    <div className="overflow-hidden rounded-2xl border border-slate-200 bg-slate-50 dark:border-slate-700 dark:bg-slate-950" aria-hidden>
      <div className="flex h-56">
        <div className="w-36 shrink-0 border-r border-slate-200 bg-white p-3 dark:border-slate-800 dark:bg-slate-900">
          <div className="mb-3 flex items-center gap-2">
            {pictures.logo
              ? <img src={pictures.logo} alt="" className="h-7 w-7 rounded-lg bg-white object-contain" />
              : <span className="grid h-7 w-7 place-items-center rounded-lg text-[10px] font-bold text-white" style={{ background: `linear-gradient(135deg, ${primary}, ${accent})` }}>{initials(name)}</span>}
            <span className="truncate text-[11px] font-bold">{name}</span>
          </div>
          {(['dashboard', 'patients', 'appointments', 'billing'] as const).map((x, i) => <div key={x} className="mb-1 rounded-lg px-2 py-1.5 text-[11px] font-medium" style={i === 0 ? { background: `${primary}1a`, color: primary } : { color: '#64748b' }}>{t(`theme.sample.${x}`)}</div>)}
        </div>
        <div className="flex-1 p-4">
          <p className="text-sm font-bold text-slate-900 dark:text-white">{t('theme.sample.dashboard')}</p>
          <div className="mt-3 grid grid-cols-2 gap-2">
            {(['patients', 'revenue'] as const).map((x, i) => (
              <div key={x} className="rounded-xl bg-white p-2.5 shadow-card dark:bg-slate-900">
                <span className="block h-1.5 w-8 rounded-full" style={{ background: i ? accent : primary }} /><p className="mt-2 text-sm font-bold">{i ? '₹8.4L' : '3,482'}</p><p className="text-[10px] text-slate-500">{t(`theme.sample.${x}`)}</p>
              </div>
            ))}
          </div>
          <div className="mt-3 flex gap-2"><span className="rounded-lg px-3 py-1.5 text-[11px] font-semibold text-white" style={{ background: primary }}>{t('theme.sample.button')}</span><span className="rounded-lg border px-3 py-1.5 text-[11px] font-semibold" style={{ borderColor: primary, color: primary }}>{t('theme.sample.export')}</span></div>
          <div className="mt-3 h-12 rounded-xl" style={{ background: `linear-gradient(180deg, ${primary}33, transparent)` }} />
        </div>
      </div>
      <div className="flex items-center gap-3 border-t border-slate-200 bg-white p-3 dark:border-slate-800 dark:bg-slate-900">
        <span className="text-[11px] text-slate-500">{t('theme.sample.login')}</span>
        <div className="flex flex-1 items-center gap-2 rounded-xl bg-cover bg-center p-2" style={{ background: gradient, ...(pictures.background ? { backgroundImage: `url("${pictures.background}")`, backgroundSize: 'cover' } : {}) }}>
          <span className="rounded-lg bg-white/90 px-2 py-1 text-[10px] font-bold" style={{ color: primary }}>{name}</span><span className="ml-auto rounded-md bg-white px-2 py-1 text-[10px] font-semibold" style={{ color: primary }}>{t('theme.sample.signIn')}</span>
        </div>
      </div>
    </div>
  )
}
