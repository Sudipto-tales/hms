import { useQueryClient } from '@tanstack/react-query'
import { Building2, CircleX, Info, Pencil, Plus } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '../../../ui/Button.tsx'
import { Badge, Note } from '../../../ui/display.tsx'
import { Field, Switch } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { Empty } from '../../../ui/states.tsx'
import { TONES } from '../../../ui/styles.ts'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { hospital } from '../api.ts'
import { Loader } from './SettingsPage.tsx'
import { useBranches, type Branch } from './settings.ts'

export function BranchesTab() {
  const { t } = useTranslation()
  const q = useBranches()
  const [editing, setEditing] = useState<Branch | 'new' | null>(null)
  return (
    <Loader q={q}>{(d) => {
      const open = d.branches.filter((b) => b.active).length
      const full = d.limit != null && open >= d.limit
      return (
        <>
          {d.branches.length === 0 ? <Empty icon={Building2} tone="teal" title={t('hset.noBranches')} /> : (
            <ul className="divide-y divide-slate-100 dark:divide-slate-800">
              {d.branches.map((b, i) => (
                <li key={b.id} className="flex items-center gap-3 py-3">
                  <span className={`grid h-9 w-9 place-items-center rounded-xl ${TONES[i ? 'sky' : 'teal']}`}><Building2 className="h-4 w-4" /></span>
                  <div className="flex-1"><p className="font-medium">{b.name}</p><p className="text-xs text-slate-500">{b.area || t('hset.noArea')}</p></div>
                  {b.main && <Badge tone="teal">{t('hset.main')}</Badge>}
                  {!b.active && <Badge tone="slate">{t('hset.closed')}</Badge>}
                  <Button icon={Pencil} size="h-8 px-3" onClick={() => setEditing(b)}>{t('hset.edit')}</Button>
                </li>
              ))}
            </ul>
          )}
          <div className="mt-3"><Note tone="sky" icon={Info}>{d.limit == null ? t('hset.branchNoteAny') : t('hset.branchNote', { count: d.limit })}</Note></div>
          <div className="mt-3">
            <Button kind="primary" icon={Plus} onClick={() => full ? toast(t('hset.limitTitle'), t('hset.limitText', { count: d.limit ?? 0 }), 'amber', Building2) : setEditing('new')}>{t('hset.addBranch')}</Button>
          </div>
          {editing && <BranchDialog branch={editing === 'new' ? null : editing} onClose={() => setEditing(null)} />}
        </>
      )
    }}</Loader>
  )
}

function BranchDialog({ branch, onClose }: { branch: Branch | null; onClose: () => void }) {
  const { t } = useTranslation()
  const queries = useQueryClient()
  const submit = useSubmit()
  const [name, setName] = useState(branch?.name ?? '')
  const [area, setArea] = useState(branch?.area ?? '')
  const [active, setActive] = useState(branch?.active ?? true)
  const send = () => {
    const bad: Record<string, string> = {}
    if (!name.trim()) bad.name = t('common.required')
    if (!area.trim()) bad.area = t('common.required')
    if (Object.keys(bad).length) return submit.fail(bad)
    void submit.run(async () => {
      if (branch) await hospital.put(`/settings/branches/${branch.id}`, { name, area, active })
      else await hospital.post('/settings/branches', { name, area })
      void queries.invalidateQueries({ queryKey: ['settings', 'branches'] })
      void queries.invalidateQueries({ queryKey: ['setup'] })
      toast(t(branch ? 'hset.branchSaved' : 'hset.branchAdded'), name, 'teal', Building2)
      onClose()
    }, (e) => {
      if (e.code === 'branch_exists') { submit.fail({ name: e.message }); return true }
    })
  }
  return (
    <Modal title={t(branch ? 'hset.editBranch' : 'hset.addBranch')} icon={Building2} ok={t(branch ? 'common.save' : 'hset.addBranch')} submit={submit} onSubmit={send} onClose={onClose}>
      <div className="grid gap-4">
        <Field label={t('hset.branchName')} placeholder={t('hset.branchNamePh')} value={name} onChange={(e) => setName(e.target.value)} error={submit.fields.name} required maxLength={100} />
        <Field label={t('hset.area')} placeholder={t('hset.areaPh')} value={area} onChange={(e) => setArea(e.target.value)} error={submit.fields.area} required maxLength={100} />
        {branch && (
          <div className="flex items-center gap-4">
            <div className="flex-1"><p className="text-sm font-medium">{t('hset.open')}</p><p className="text-xs text-slate-500">{t(branch.main ? 'hset.mainStays' : 'hset.openSub')}</p></div>
            <Switch on={active} onChange={setActive} label={t('hset.open')} disabled={branch.main} />
          </div>
        )}
        {submit.error && <Note tone="rose" icon={CircleX}>{submit.error}</Note>}
      </div>
    </Modal>
  )
}
