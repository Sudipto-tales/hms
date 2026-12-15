import { useQuery, useQueryClient } from '@tanstack/react-query'
import { CircleX, Info, Send } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Note } from '../../../ui/display.tsx'
import { Select } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { Loading } from '../../../ui/states.tsx'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { hospital } from '../api.ts'
import type { Rx } from './rx.ts'

/** Puts a prescription in a pharmacy's queue at its branch (step 20). */
export function SendDialog({ rx, onClose }: { rx: Rx; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const submit = useSubmit()
  const q = useQuery({ queryKey: ['pharmacy', 'open', rx.branchId], queryFn: () => hospital.get<{ pharmacies: { id: string; name: string }[] }>(`/pharmacy/open?branch=${rx.branchId}`) })
  const [pick, setPick] = useState('')
  const list = q.data?.pharmacies ?? []
  const to = pick || list[0]?.id || ''
  const send = () => {
    if (!to) return
    void submit.run(async () => {
      await hospital.post(`/pharmacy/rx/${rx.id}/send`, { pharmacyId: to })
      toast(t('rx.sent'), `${rx.number} · ${list.find((x) => x.id === to)?.name ?? ''}`, 'sky', Send)
      void qc.invalidateQueries({ queryKey: ['prescriptions'] })
      onClose()
    })
  }
  return (
    <Modal title={t('rx.sendTitle')} sub={`${rx.number} · ${rx.patient.name}`} icon={Send} tone="sky" ok={t('rx.send')} submit={submit} onSubmit={send} onClose={onClose}>
      {!q.data ? <Loading /> : list.length === 0 ? <Note tone="amber" icon={Info}>{t('rx.noPharmacy')}</Note>
        : <Select label={t('rx.pharmacy')} value={to} onChange={(e) => setPick(e.target.value)} options={list.map((x) => [x.id, x.name] as [string, string])} error={submit.fields.pharmacyId} />}
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}
