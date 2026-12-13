import { useQueryClient } from '@tanstack/react-query'
import { Building2, CircleX, Info, LayoutGrid, Pencil, Plus, Stethoscope } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { ApiError } from '../../../lib/api.ts'
import { Button } from '../../../ui/Button.tsx'
import { Note } from '../../../ui/display.tsx'
import { Field, Segmented, Select, Switch } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { Page } from '../../../ui/Page.tsx'
import { Empty, Failed, Loading, NoAccess } from '../../../ui/states.tsx'
import { CARD, TONES } from '../../../ui/styles.ts'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { hospital } from '../api.ts'
import { can, useMe } from '../session.ts'
import { useBranches, useDepartments, type Branch, type Department, type Person } from './settings.ts'

type Kind = 'all' | 'clinical' | 'support'

/** Demo pages-care renderDepartments and deptForm. */
export default function DepartmentsPage() {
  const { t } = useTranslation()
  const me = useMe()
  const crumbs: [string, string?][] = [[t('hshell.overview'), '/'], [t('dept.title')]]
  if (!can(me, 'settings:manage')) return <Page title={t('dept.title')} crumbs={crumbs}><NoAccess /></Page>
  return <Page title={t('dept.title')} sub={t('dept.sub')} crumbs={crumbs}><Loaded /></Page>
}

function Loaded() {
  const { t } = useTranslation()
  const deps = useDepartments()
  const branches = useBranches()
  const open = (branches.data?.branches ?? []).filter((b) => b.active)
  const [branch, setBranch] = useState('')
  const [kind, setKind] = useState<Kind>('all')
  const [editing, setEditing] = useState<Department | 'new' | null>(null)
  if (!deps.data || !branches.data) {
    return <div className={CARD}>{deps.isError || branches.isError ? <Failed onRetry={() => { void deps.refetch(); void branches.refetch() }} /> : <Loading />}</div>
  }
  const here = branch || open[0]?.id || ''
  const inBranch = deps.data.departments.filter((d) => d.branchId === here)
  const list = inBranch.filter((d) => kind === 'all' || (kind === 'clinical' ? d.clinical : !d.clinical))
  const people = deps.data.people

  return (
    <div className="fade-in space-y-5">
      <div className="flex flex-wrap items-center gap-3">
        <Segmented label={t('dept.kind')} value={kind} onChange={setKind} options={[
          ['all', t('dept.all'), inBranch.length], ['clinical', t('dept.clinical'), inBranch.filter((d) => d.clinical).length], ['support', t('dept.support'), inBranch.filter((d) => !d.clinical).length],
        ]} />
        {open.length > 1 && <div className="w-48"><Select label={t('hset.branch')} value={here} onChange={(e) => setBranch(e.target.value)} options={open.map((b) => [b.id, b.name])} /></div>}
        <span className="flex-1" />
        <Button kind="primary" icon={Plus} disabled={!here} onClick={() => setEditing('new')}>{t('dept.add')}</Button>
      </div>
      {list.length === 0 ? (
        <div className={CARD}><Empty icon={LayoutGrid} tone="teal" title={t(inBranch.length ? 'dept.noneOfKind' : 'dept.none')} text={inBranch.length ? undefined : t('dept.noneText')} /></div>
      ) : (
        <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
          {list.map((d) => <Card key={d.id} d={d} people={people} onEdit={() => setEditing(d)} />)}
        </div>
      )}
      {editing && <DepartmentDialog department={editing === 'new' ? null : editing} branch={open.find((b) => b.id === here) as Branch} people={people} onClose={() => setEditing(null)} />}
    </div>
  )
}

const save = (d: Department, part: Partial<Department>) => hospital.put(`/settings/departments/${d.id}`, {
  name: part.name ?? d.name, location: part.location ?? d.location, clinical: part.clinical ?? d.clinical, headId: (part.headId === undefined ? d.headId : part.headId) ?? '', active: part.active ?? d.active,
})

function Card({ d, people, onEdit }: { d: Department; people: Person[]; onEdit: () => void }) {
  const { t } = useTranslation()
  const queries = useQueryClient()
  const [busy, setBusy] = useState(false)
  const Icon = d.clinical ? Stethoscope : LayoutGrid
  const toggle = async () => {
    if (busy) return
    setBusy(true)
    try {
      await save(d, { active: !d.active })
      toast(t(d.active ? 'dept.paused' : 'dept.activeAgain'), t(d.active ? 'dept.pausedText' : 'dept.activeText', { name: d.name }), d.active ? 'slate' : 'teal', Building2)
    } catch (e) {
      toast(e instanceof ApiError ? e.message : t('common.serverError'), '', 'rose', CircleX)
    } finally {
      setBusy(false)
      void queries.invalidateQueries({ queryKey: ['settings', 'departments'] })
      void queries.invalidateQueries({ queryKey: ['setup'] })
    }
  }
  return (
    <article className={`${CARD} p-5 ${d.active ? '' : 'opacity-70'}`}>
      <div className="flex items-start gap-3">
        <span className={`grid h-11 w-11 shrink-0 place-items-center rounded-xl ${TONES[d.clinical ? 'teal' : 'slate']}`}><Icon className="h-5 w-5" /></span>
        <div className="min-w-0 flex-1"><h3 className="font-semibold">{d.name}</h3><p className="text-xs text-slate-500">{d.location || '—'} · {t(d.clinical ? 'dept.clinical' : 'dept.support')}</p></div>
        <Switch on={d.active} onChange={() => void toggle()} label={t('dept.active', { name: d.name })} disabled={busy} />
      </div>
      <div className="mt-4 grid grid-cols-2 gap-3 text-sm">
        <div><p className="text-xs text-slate-500">{t('dept.head')}</p><p className="truncate font-medium">{people.find((p) => p.id === d.headId)?.name ?? t('dept.noHead')}</p></div>
        <div><p className="text-xs text-slate-500">{t('dept.services')}</p><p className="font-medium">{d.services.length}</p></div>
      </div>
      {d.services.length > 0 && <div className="mt-3 flex flex-wrap gap-1.5">{d.services.map((s) => <span key={s} className="rounded-md bg-slate-100 px-2 py-0.5 text-[11px] text-slate-600 dark:bg-slate-800 dark:text-slate-300">{s}</span>)}</div>}
      <div className="mt-4 flex gap-2"><Button icon={Pencil} size="h-8 px-3" onClick={onEdit}>{t('hset.edit')}</Button></div>
    </article>
  )
}

function DepartmentDialog({ department: d, branch, people, onClose }: { department: Department | null; branch: Branch; people: Person[]; onClose: () => void }) {
  const { t } = useTranslation()
  const queries = useQueryClient()
  const submit = useSubmit()
  const [name, setName] = useState(d?.name ?? '')
  const [location, setLocation] = useState(d?.location ?? '')
  const [kind, setKind] = useState(d && !d.clinical ? 'support' : 'clinical')
  const [head, setHead] = useState(d?.headId ?? '')
  const send = () => {
    if (!name.trim()) return submit.fail({ name: t('common.required') })
    void submit.run(async () => {
      if (d) await save(d, { name, location, clinical: kind === 'clinical', headId: head || null })
      else await hospital.post('/settings/departments', { branchId: branch.id, name, location, clinical: kind === 'clinical', headId: head })
      void queries.invalidateQueries({ queryKey: ['settings', 'departments'] })
      void queries.invalidateQueries({ queryKey: ['setup'] })
      toast(t(d ? 'dept.saved' : 'dept.added'), name, 'teal', Building2)
      onClose()
    }, (e) => {
      if (e.code === 'department_exists') { submit.fail({ name: e.message }); return true }
    })
  }
  return (
    <Modal title={d ? t('dept.editTitle', { name: d.name }) : t('dept.add')} sub={branch?.name} icon={d && !d.clinical ? LayoutGrid : Building2} tone={d && !d.clinical ? 'slate' : 'teal'}
      ok={d ? t('common.save') : t('dept.add')} submit={submit} onSubmit={send} onClose={onClose}>
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label={t('dept.name')} value={name} onChange={(e) => setName(e.target.value)} error={submit.fields.name} required maxLength={100} />
        <Field label={t('dept.location')} placeholder={t('dept.locationPh')} value={location} onChange={(e) => setLocation(e.target.value)} error={submit.fields.location} maxLength={100} />
        <Select label={t('dept.type')} value={kind} onChange={(e) => setKind(e.target.value)} options={[['clinical', t('dept.typeClinical')], ['support', t('dept.typeSupport')]]} />
        <Select label={t('dept.head')} value={head} onChange={(e) => setHead(e.target.value)} error={submit.fields.headId} options={[['', t('dept.noHead')], ...people.map((p): [string, string] => [p.id, p.name])]} />
        <div className="sm:col-span-2"><Note tone="sky" icon={Info}>{t('dept.servicesNote')} <Link className="font-semibold underline" to="/settings?tab=prices" onClick={onClose}>{t('hset.tabs.prices')}</Link></Note></div>
        {submit.error && <div className="sm:col-span-2"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
      </div>
    </Modal>
  )
}
