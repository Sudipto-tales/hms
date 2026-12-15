import { useQueryClient } from '@tanstack/react-query'
import { CircleX, GitMerge, TriangleAlert } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Field } from '../../../ui/form.tsx'
import { Note } from '../../../ui/display.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { hospital } from '../api.ts'
import { PatientPick, type Picked } from '../appointments/dialogs.tsx'

/** Step 21, built from the kit: an emergency record's visits, bills, orders and files move to the real patient. Can't be undone. */
export function MergeDialog({ from, onClose }: { from: { id: string; name: string; mrn: string }; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const submit = useSubmit()
  const [into, setInto] = useState<Picked | null>(null)
  const [reason, setReason] = useState('')
  const send = () => {
    const f: Record<string, string> = {}
    if (!into) f.into = t('merge.err.into')
    else if (into.id === from.id) f.into = t('merge.err.self')
    if (reason.trim().length < 3) f.reason = t('merge.err.reason')
    if (Object.keys(f).length) return submit.fail(f)
    void submit.run(async () => {
      await hospital.post(`/patients/${from.id}/merge`, { into: into!.id, reason: reason.trim() })
      toast(t('merge.done'), `${from.mrn} → ${into!.name} · ${into!.mrn}`, 'teal', GitMerge)
      void qc.invalidateQueries()
      onClose()
    })
  }
  return (
    <Modal title={t('merge.title')} sub={`${from.name} · ${from.mrn}`} icon={GitMerge} tone="amber" danger ok={t('merge.ok')} submit={submit} onSubmit={send} onClose={onClose}>
      <div className="grid gap-4 sm:grid-cols-2">
        <PatientPick value={into} onChange={setInto} error={submit.fields.into} />
        <Field full required label={t('merge.reason')} maxLength={200} placeholder={t('merge.reasonPh')} value={reason} onChange={(e) => setReason(e.target.value)} error={submit.fields.reason} />
      </div>
      <div className="mt-4"><Note tone="amber" icon={TriangleAlert}>{t('merge.warn')}</Note></div>
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}
