import { CircleX, ShieldCheck } from 'lucide-react'
import { useLayoutEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Note } from '../../../ui/display.tsx'
import { Field } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { hospital } from '../api.ts'

/** Opens by itself when the server answers "reauth_required": the password again, then the call is retried. */
export function ReauthDialog() {
  const [asking, setAsking] = useState(false)
  const pending = useRef<((ok: boolean) => void) | null>(null)

  // Before paint, so no click can come first.
  useLayoutEffect(() => {
    hospital.hooks.reauth = () => new Promise((resolve) => {
      pending.current = resolve
      setAsking(true)
    })
    return () => {
      hospital.hooks.reauth = async () => false
      pending.current?.(false)
    }
  }, [])

  const finish = (ok: boolean) => {
    pending.current?.(ok)
    pending.current = null
    setAsking(false)
  }

  return asking && <Dialog finish={finish} />
}

function Dialog({ finish }: { finish: (ok: boolean) => void }) {
  const { t } = useTranslation()
  const submit = useSubmit()
  const [password, setPassword] = useState('')
  const send = () => {
    if (!password) return submit.fail({ password: t('common.required') })
    void submit.run(async () => {
      await hospital.post('/auth/reauth', { password })
      finish(true)
    })
  }
  return (
    <Modal title={t('reauth.title')} sub={t('hreauth.sub')} icon={ShieldCheck} size="max-w-md" ok={t('reauth.ok')} submit={submit} onSubmit={send} onClose={() => finish(false)}>
      <div className="space-y-4">
        <Field label={t('login.password')} type="password" autoComplete="current-password" maxLength={128} value={password} onChange={(e) => setPassword(e.target.value)} error={submit.fields.password} />
        {submit.error && <Note tone="rose" icon={CircleX}>{submit.error}</Note>}
      </div>
    </Modal>
  )
}
