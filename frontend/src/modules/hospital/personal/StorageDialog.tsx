import { Box, Cloud, CloudCog, FolderCheck, FolderCog, HardDriveDownload, ShieldCheck, type LucideIcon } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Note } from '../../../ui/display.tsx'
import { Field } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { STORES, useSavePrefs, type Prefs, type Store } from './personal.ts'

const ICON: Record<Store, LucideIcon> = { device: HardDriveDownload, gdrive: Cloud, onedrive: CloudCog, dropbox: Box }

/** demo pages-extras.js "Media storage" */
export function StorageDialog({ prefs, onClose }: { prefs: Prefs; onClose: () => void }) {
  const { t } = useTranslation()
  const submit = useSubmit()
  const save = useSavePrefs()
  const [storage, setStorage] = useState(prefs.storage)
  const [folder, setFolder] = useState(prefs.folder)
  const pick = (s: Store) => { setStorage(s); setFolder(s === prefs.storage ? prefs.folder : '') }
  return (
    <Modal title={t('me.storage')} sub={t('me.storageSub')} icon={FolderCog} size="max-w-xl" onClose={onClose} submit={submit} ok={t('common.save')} onSubmit={() => {
      if (storage !== 'device' && !folder.trim()) return submit.fail({ folder: t('common.required') })
      void submit.run(async () => {
        await save.mutateAsync({ storage, folder: storage === 'device' ? '' : folder.trim() })
        toast(t('me.storageSaved'), t(`me.${storage}`), 'teal', FolderCheck)
        onClose()
      })
    }}>
      <div className="space-y-4">
        <div role="radiogroup" aria-label={t('me.storage')} className="grid grid-cols-2 gap-2 sm:grid-cols-4">
          {STORES.map((s) => {
            const Icon = ICON[s]
            return (
              <label key={s} className="cursor-pointer"><input type="radio" name="storage" className="peer sr-only" checked={storage === s} onChange={() => pick(s)} />
                <span className="flex flex-col items-center gap-2 rounded-2xl border-2 border-slate-200 p-3 text-center text-sm font-medium peer-checked:border-teal-500 peer-checked:bg-teal-50/60 peer-focus-visible:ring-2 peer-focus-visible:ring-teal-500 dark:border-slate-700 dark:peer-checked:bg-teal-500/10"><Icon className="h-5 w-5" />{t(`me.${s}`)}</span></label>
            )
          })}
        </div>
        {storage === 'device' ? <p className="text-sm text-slate-500">{t('me.deviceHint')}</p>
          : <Field label={t('me.folder')} value={folder} onChange={(e) => setFolder(e.target.value)} error={submit.fields.folder} hint={t(`me.folderHint.${storage}`)} placeholder="https://…" maxLength={500} autoComplete="off" inputMode="url" full mono />}
        <Note icon={ShieldCheck}>{t('me.storageNote')}</Note>
      </div>
    </Modal>
  )
}
