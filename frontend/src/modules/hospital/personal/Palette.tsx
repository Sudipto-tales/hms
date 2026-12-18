import { useQuery } from '@tanstack/react-query'
import { CornerDownLeft, IdCard, Moon, Search, User, UserPlus, CalendarPlus, type LucideIcon } from 'lucide-react'
import { useEffect, useId, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'
import { useDebounced } from '../../../lib/useDebounced.ts'
import { Modal } from '../../../ui/Modal.tsx'
import { flipTheme } from '../../../lib/theme.ts'
import { hospital } from '../api.ts'
import { MENU, visible } from '../menu.ts'
import { can, useMe } from '../session.ts'

type Hit = { key: string; group: 'actions' | 'pages' | 'patients' | 'staff'; icon: LucideIcon; label: string; sub: string; run: () => void }
type Found = { patients: { id: string; name: string; mrn: string; phone: string }[] }
type Staff = { staff: { id: string; name: string; code: string; jobType: string }[] }

const EACH = 8

/** demo #paletteModal. It finds only what this person's menu and permissions already show. */
export function Palette({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation()
  const me = useMe()
  const go = useNavigate()
  const id = useId()
  const [text, setText] = useState('')
  const [at, setAt] = useState(0)
  const list = useRef<HTMLDivElement>(null)
  const find = useDebounced(text.trim(), 250)
  const on = (module: string, perm: string) => me.modules[module] === 'on' && can(me, perm)
  const patients = useQuery({ queryKey: ['me', 'find', 'patients', find], queryFn: () => hospital.get<Found>(`/patients?${new URLSearchParams({ q: find, filter: 'all' })}`), enabled: find.length > 1 && on('patients', 'patient:read'), gcTime: 0 })
  const staff = useQuery({ queryKey: ['me', 'find', 'staff'], queryFn: () => hospital.get<Staff>('/staff'), enabled: find.length > 1 && can(me, 'staff:read'), staleTime: 60_000 })

  const needle = text.trim().toLowerCase(), has = (s: string) => !needle || s.toLowerCase().includes(needle)
  const to = (path: string) => () => void go(path)
  const act = (show: boolean, key: string, icon: LucideIcon, label: string, run: () => void): Hit[] => (show && has(label) ? [{ key, group: 'actions', icon, label, sub: '', run }] : [])
  const actions = [
    ...act(on('patients', 'patient:create'), 'register', UserPlus, t('home.register'), to('/patients/new')),
    ...act(on('appointments', 'appointment:create'), 'book', CalendarPlus, t('home.book'), to('/appointments')),
    ...act(true, 'theme', Moon, t('me.theme'), () => void flipTheme()),
  ]
  const hits: Hit[] = [
    ...actions,
    ...visible(MENU, me).map((e): Hit => ({ key: e.to, group: 'pages', icon: e.icon, label: t(`hshell.${e.label}`), sub: '', run: to(e.to) })).filter((h) => has(h.label)).slice(0, needle ? EACH : 99),
    ...(find.length > 1 && needle === find.toLowerCase() ? patients.data?.patients ?? [] : []).slice(0, EACH).map((p): Hit => ({ key: p.id, group: 'patients', icon: User, label: p.name, sub: [p.mrn, p.phone].filter(Boolean).join(' · '), run: to(`/patients?open=${p.id}`) })),
    ...(needle.length > 1 ? staff.data?.staff ?? [] : []).filter((s) => has(`${s.name} ${s.code}`)).slice(0, EACH).map((s): Hit => ({ key: s.id, group: 'staff', icon: IdCard, label: s.name, sub: s.code, run: to(`/staff?find=${encodeURIComponent(s.code || s.name)}`) })),
  ]
  const now = Math.min(at, hits.length - 1)
  const waiting = needle.length > 1 && (needle !== find.toLowerCase() || patients.isFetching || staff.isFetching)
  useEffect(() => { list.current?.querySelector('[aria-selected=true]')?.scrollIntoView?.({ block: 'nearest' }) }, [now])
  const pick = (h: Hit | undefined) => { if (h) { onClose(); h.run() } }
  const keys = (e: React.KeyboardEvent) => {
    if (e.key === 'Enter') { e.preventDefault(); return pick(hits[now]) }
    if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp' || !hits.length) return
    e.preventDefault()
    setAt((now + (e.key === 'ArrowDown' ? 1 : -1) + hits.length) % hits.length)
  }
  return (
    <Modal title={t('me.search')} sub={t('me.searchHint')} icon={Search} size="max-w-xl" onClose={onClose} foot={false}>
      <input type="text" role="combobox" aria-expanded="true" aria-controls={`${id}-list`} aria-activedescendant={hits[now] ? `${id}-${now}` : undefined} aria-label={t('me.searchPh')} placeholder={t('me.searchPh')} className="field" autoComplete="off" maxLength={60}
        value={text} onChange={(e) => { setText(e.target.value); setAt(0) }} onKeyDown={keys} />
      <div ref={list} id={`${id}-list`} role="listbox" aria-label={t('me.results')} className="thin-scroll mt-3 max-h-[50vh] overflow-y-auto">
        {hits.map((h, i) => (
          <div key={`${h.group}:${h.key}`}>
            {hits[i - 1]?.group !== h.group && <p className="px-3 pb-1 pt-3 text-[11px] font-semibold uppercase tracking-wider text-slate-500" aria-hidden="true">{t(`me.groups.${h.group}`)}</p>}
            <button type="button" id={`${id}-${i}`} role="option" aria-selected={i === now} tabIndex={-1} onMouseMove={() => setAt(i)} onClick={() => pick(h)}
              className={`flex w-full items-center gap-3 rounded-xl px-3 py-2 text-left ${i === now ? 'bg-teal-50 dark:bg-teal-500/10' : ''}`}>
              <span className={`grid h-8 w-8 shrink-0 place-items-center rounded-lg ${i === now ? 'bg-teal-600 text-white' : 'bg-slate-100 text-slate-500 dark:bg-slate-800'}`}><h.icon className="h-4 w-4" /></span>
              <span className="min-w-0 flex-1"><span className="block truncate text-sm font-medium">{h.label}</span>{h.sub && <span className="block truncate text-xs text-slate-500">{h.sub}</span>}</span>
              {i === now && <CornerDownLeft className="h-4 w-4 text-teal-600" />}
            </button>
          </div>
        ))}
      </div>
      <p role="status" className="px-3 pt-3 text-sm text-slate-500">{waiting ? t('me.searching') : patients.isError || staff.isError ? t('me.searchFailed') : hits.length === 0 ? t('me.noHits') : ''}</p>
    </Modal>
  )
}
