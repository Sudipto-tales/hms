import { useQuery, useQueryClient } from '@tanstack/react-query'
import { CircleX, Copy, Crown, Info, Lock, Plus, Shield, ShieldPlus, Trash2 } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Badge, Note } from '../../../ui/display.tsx'
import { Field, Select } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { Page } from '../../../ui/Page.tsx'
import { Failed, Loading, NoAccess } from '../../../ui/states.tsx'
import { CARD } from '../../../ui/styles.ts'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { hospital } from '../api.ts'
import { can, useHospital, useMe } from '../session.ts'
import type { PermGroup, Role } from './staff.ts'

type Data = { roles: Role[]; catalogue: PermGroup[]; modules: Record<string, boolean> }
const useRoles = () => useQuery({ queryKey: ['roles'], queryFn: () => hospital.get<Data>('/roles') })

/** demo admin renderRoles, renderRoleList, renderRoleEditor, submitNewRole. */
export default function RolesPage() {
  const { t } = useTranslation()
  const me = useMe()
  const { name } = useHospital()
  const crumbs: [string, string?][] = [[name, '/'], [t('hshell.people'), '/staff'], [t('hshell.roles')]]
  if (!can(me, 'role:manage')) return <Page title={t('hshell.roles')} crumbs={crumbs}><div className={CARD}><NoAccess /></div></Page>
  return <Page title={t('hshell.roles')} sub={t('roles2.sub')} crumbs={crumbs}><Loaded /></Page>
}

function Loaded() {
  const { t } = useTranslation()
  const { name } = useHospital()
  const q = useRoles()
  const [sel, setSel] = useState('')
  const [making, setMaking] = useState<{ from: string } | null>(null)
  if (!q.data) return <div className={CARD}>{q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />}</div>
  const roles = q.data.roles
  const role = roles.find((r) => r.id === sel) ?? roles.find((r) => r.systemKey === 'hr_manager') ?? roles[0]
  return (
    <div className="fade-in grid gap-5 lg:grid-cols-[300px_minmax(0,1fr)]">
      <div className={`${CARD} self-start`}>
        <div className="flex items-center justify-between border-b border-slate-100 px-5 py-4 dark:border-slate-800">
          <div><h2 className="font-semibold text-slate-900 dark:text-white">{t('roles2.roles')}</h2><p className="text-xs text-slate-500 dark:text-slate-400">{t('roles2.count', { n: roles.length, name })}</p></div>
          <button type="button" className="inline-flex h-8 items-center gap-1.5 rounded-lg bg-teal-600 px-2.5 text-xs font-semibold text-white hover:bg-teal-700" onClick={() => setMaking({ from: '' })}><Plus className="h-3.5 w-3.5" />{t('roles2.new')}</button>
        </div>
        <div className="space-y-1 p-2">
          {roles.map((r) => {
            const on = r.id === role?.id, locked = r.systemKey === 'admin'
            const Icon = locked ? Crown : Shield
            return (
              <button key={r.id} type="button" aria-current={on} onClick={() => setSel(r.id)} className={`flex w-full items-center gap-3 rounded-xl px-3 py-2.5 text-left transition ${on ? 'bg-teal-50 ring-1 ring-teal-200 dark:bg-teal-500/10 dark:ring-teal-500/30' : 'hover:bg-slate-50 dark:hover:bg-slate-800/60'}`}>
                <span className={`grid h-8 w-8 shrink-0 place-items-center rounded-lg ${locked ? 'bg-slate-900 text-white dark:bg-white dark:text-slate-900' : on ? 'bg-teal-600 text-white' : 'bg-slate-100 text-slate-500 dark:bg-slate-800'}`}><Icon className="h-4 w-4" /></span>
                <span className="min-w-0 flex-1">
                  <span className="flex items-center gap-1.5"><span className="truncate text-sm font-semibold text-slate-900 dark:text-white">{r.name}</span>{!r.systemKey && <Badge tone="amber">{t('roles2.custom')}</Badge>}</span>
                  <span className="block text-[11px] text-slate-500 dark:text-slate-400">{t('roles2.people', { count: r.people })} · {locked ? t('roles2.allPerms') : t('staff.perms', { count: r.perms.length })}</span>
                </span>
              </button>
            )
          })}
        </div>
        <p className="border-t border-slate-100 px-5 py-3 text-xs leading-relaxed text-slate-500 dark:border-slate-800 dark:text-slate-400">{t('roles2.jobNotRole')}</p>
      </div>
      <div className="min-w-0">{role && <Editor key={role.id} role={role} data={q.data} onClone={() => setMaking({ from: role.id })} onGone={() => setSel('')} />}</div>
      {making && <NewRole roles={roles} from={making.from} onClose={() => setMaking(null)} onMade={(id) => { setMaking(null); setSel(id) }} />}
    </div>
  )
}

function Editor({ role: r, data, onClone, onGone }: { role: Role; data: Data; onClone: () => void; onGone: () => void }) {
  const { t } = useTranslation()
  const queries = useQueryClient()
  const submit = useSubmit()
  const locked = r.systemKey === 'admin'
  const [draft, setDraft] = useState(() => new Set(r.perms))
  const [deleting, setDeleting] = useState(false)
  const dirty = !locked && (draft.size !== r.perms.length || r.perms.some((p) => !draft.has(p)))
  const total = data.catalogue.reduce((n, g) => n + g.perms.length, 0)
  const flip = (keys: string[], on: boolean) => { const next = new Set(draft); keys.forEach((k) => (on ? next.add(k) : next.delete(k))); setDraft(next) }
  const save = () => void submit.run(async () => {
    await hospital.put(`/roles/${r.id}`, { name: r.name, description: r.description, perms: [...draft] })
    await queries.invalidateQueries({ queryKey: ['roles'] })
    void queries.invalidateQueries({ queryKey: ['staff'] })
    toast(t('roles2.saved'), r.name, 'teal', Shield)
  })

  return (
    <div className={CARD}>
      <div className="flex flex-wrap items-start gap-4 border-b border-slate-100 p-5 dark:border-slate-800">
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-2"><h2 className="text-lg font-semibold text-slate-900 dark:text-white">{r.name}</h2>
            {locked ? <Badge tone="slate" icon={Lock}>{t('roles2.locked')}</Badge> : r.systemKey ? <Badge tone="teal">{t('roles2.system')}</Badge> : <Badge tone="amber">{t('roles2.customRole')}</Badge>}</div>
          <p className="mt-0.5 text-sm text-slate-500 dark:text-slate-400">{r.description || t('roles2.bundle')}</p>
          <p className="mt-3 text-xs text-slate-500 dark:text-slate-400">{r.people ? t('roles2.holders', { count: r.people }) : t('roles2.nobody')}</p>
        </div>
        <div className="flex gap-2">
          <button type="button" className="inline-flex h-9 items-center gap-1.5 rounded-xl border border-slate-200 px-3 text-[13px] font-semibold hover:bg-slate-50 dark:border-slate-700 dark:hover:bg-slate-800" onClick={onClone}><Copy className="h-4 w-4 text-slate-400" />{t('roles2.clone')}</button>
          {!r.systemKey && <button type="button" disabled={r.people > 0} title={r.people ? t('roles2.moveFirst') : undefined} className="inline-flex h-9 items-center gap-1.5 rounded-xl border border-rose-200 px-3 text-[13px] font-semibold text-rose-600 hover:bg-rose-50 disabled:opacity-40 dark:border-rose-500/30 dark:hover:bg-rose-500/10" onClick={() => setDeleting(true)}><Trash2 className="h-4 w-4" />{t('roles2.delete')}</button>}
        </div>
      </div>
      {locked && <div className="mx-5 mt-5"><Note tone="sky" icon={Info}>{t('roles2.adminNote')}</Note></div>}
      <div className="grid gap-4 p-5 md:grid-cols-2">
        {data.catalogue.map((g) => {
          const usable = g.perms.filter((p) => !p.module || data.modules[p.module])
          const off = usable.length === 0
          const on = g.perms.filter((p) => locked || draft.has(p.key)).length
          return (
            <div key={g.name} className={`rounded-2xl border border-slate-200 dark:border-slate-700 ${off ? 'opacity-60' : ''}`}>
              <label className="flex cursor-pointer items-center gap-2.5 border-b border-slate-100 px-4 py-3 dark:border-slate-800">
                <GroupBox checked={on === g.perms.length} mixed={on > 0 && on < g.perms.length} disabled={locked || off} label={t('roles2.selectAll', { group: g.name })} onChange={(v) => flip(usable.map((p) => p.key), v)} />
                <span className="text-sm font-semibold text-slate-900 dark:text-white">{g.name}</span>
                <span className={`ml-auto text-xs ${on ? 'font-semibold text-teal-700 dark:text-teal-300' : 'text-slate-400'}`}>{on}/{g.perms.length}</span>
              </label>
              {off && <p className="px-4 pt-2 text-[11px] text-amber-600">{t('roles2.moduleOff')}</p>}
              <div className="p-2">
                {g.perms.map((p) => {
                  const pOff = !!p.module && !data.modules[p.module]
                  return (
                    <label key={p.key} className="flex cursor-pointer items-start gap-3 rounded-lg px-2 py-1.5 hover:bg-slate-50 dark:hover:bg-slate-800/60">
                      <input type="checkbox" className="mt-0.5 h-4 w-4 accent-teal-600" checked={locked || draft.has(p.key)} disabled={locked || pOff} onChange={(e) => flip([p.key], e.target.checked)} />
                      <span><span className="block text-[13px] text-slate-800 dark:text-slate-200">{p.label}</span><span className="font-mono text-[11px] text-slate-400">{p.key}</span></span>
                    </label>
                  )
                })}
              </div>
            </div>
          )
        })}
      </div>
      {submit.error && <div className="mx-5 mb-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
      {!locked && (
        <div className="sticky bottom-0 flex flex-wrap items-center justify-between gap-3 rounded-b-2xl border-t border-slate-100 bg-white/95 px-5 py-3 backdrop-blur dark:border-slate-800 dark:bg-slate-900/95">
          <span className="text-sm text-slate-600 dark:text-slate-300"><b>{draft.size}</b> {t('roles2.of', { total })}{dirty && <span className="ml-1 font-medium text-amber-600">· {t('roles2.unsaved')}</span>}</span>
          <div className="flex gap-2">
            <button type="button" className="h-9 rounded-xl border border-slate-200 px-4 text-sm font-semibold hover:bg-slate-50 disabled:opacity-40 dark:border-slate-700 dark:hover:bg-slate-800" disabled={!dirty || submit.busy} onClick={() => setDraft(new Set(r.perms))}>{t('roles2.discard')}</button>
            <button type="button" className="h-9 rounded-xl bg-teal-600 px-4 text-sm font-semibold text-white hover:bg-teal-700 disabled:opacity-40" disabled={!dirty || submit.busy} onClick={save}>{t('roles2.save')}</button>
          </div>
        </div>
      )}
      {deleting && <DeleteRole role={r} onClose={() => setDeleting(false)} onGone={onGone} />}
    </div>
  )
}

function GroupBox({ checked, mixed, disabled, label, onChange }: { checked: boolean; mixed: boolean; disabled: boolean; label: string; onChange: (v: boolean) => void }) {
  const box = useRef<HTMLInputElement>(null)
  useEffect(() => { if (box.current) box.current.indeterminate = mixed }, [mixed])
  return <input ref={box} type="checkbox" className="h-4 w-4 accent-teal-600" checked={checked} disabled={disabled} aria-label={label} onChange={(e) => onChange(e.target.checked)} />
}

function NewRole({ roles, from: start, onClose, onMade }: { roles: Role[]; from: string; onClose: () => void; onMade: (id: string) => void }) {
  const { t } = useTranslation()
  const queries = useQueryClient()
  const submit = useSubmit()
  const [name, setName] = useState('')
  const [description, setDescription] = useState('')
  const [from, setFrom] = useState(start)
  const send = () => {
    if (name.trim().length < 3) return submit.fail({ name: t('roles2.nameShort') })
    if (roles.some((r) => r.name.toLowerCase() === name.trim().toLowerCase())) return submit.fail({ name: t('roles2.nameTaken') })
    void submit.run(async () => {
      const r = await hospital.post<{ id: string }>('/roles', { name, description, from })
      await queries.invalidateQueries({ queryKey: ['roles'] })
      toast(t('roles2.created'), t('roles2.createdText', { name }), 'teal', ShieldPlus)
      onMade(r.id)
    }, (e) => {
      if (e.code !== 'role_exists') return false
      submit.fail({ name: e.message })
      return true
    })
  }
  return (
    <Modal title={t('roles2.newTitle')} icon={ShieldPlus} ok={t('roles2.create')} submit={submit} onSubmit={send} onClose={onClose}>
      <div className="space-y-4">
        <Field label={t('roles2.name')} required maxLength={60} placeholder={t('roles2.namePh')} value={name} onChange={(e) => setName(e.target.value)} error={submit.fields.name} />
        <Field label={t('roles2.description')} maxLength={200} value={description} onChange={(e) => setDescription(e.target.value)} error={submit.fields.description} />
        <Select label={t('roles2.startFrom')} value={from} onChange={(e) => setFrom(e.target.value)} error={submit.fields.from} options={[['', t('roles2.empty')], ...roles.map((r): [string, string] => [r.id, r.name])]} />
        {submit.error && <Note tone="rose" icon={CircleX}>{submit.error}</Note>}
      </div>
    </Modal>
  )
}

function DeleteRole({ role: r, onClose, onGone }: { role: Role; onClose: () => void; onGone: () => void }) {
  const { t } = useTranslation()
  const queries = useQueryClient()
  const submit = useSubmit()
  return (
    <Modal title={t('roles2.deleteTitle', { name: r.name })} icon={Trash2} tone="rose" danger ok={t('roles2.delete')} submit={submit} onClose={onClose}
      onSubmit={() => void submit.run(async () => {
        await hospital.del(`/roles/${r.id}`)
        await queries.invalidateQueries({ queryKey: ['roles'] })
        toast(t('roles2.deleted'), r.name, 'rose', Trash2)
        onGone()
        onClose()
      })}>
      <p className="text-sm text-slate-600 dark:text-slate-300">{t('roles2.deleteText')}</p>
      {submit.error && <p className="mt-3 text-sm font-medium text-rose-600 dark:text-rose-400" role="alert">{submit.error}</p>}
    </Modal>
  )
}
