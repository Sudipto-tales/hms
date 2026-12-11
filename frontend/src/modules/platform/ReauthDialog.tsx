import { CircleX, ShieldCheck } from 'lucide-react'
import { useLayoutEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Note } from '../../ui/display.tsx'
import { Field } from '../../ui/form.tsx'
import { Modal } from '../../ui/Modal.tsx'
import { useSubmit } from '../../ui/useSubmit.ts'
import { platform } from './api.ts'

/** Opens by itself when the server answers "reauth_required". Lives inside the signed-in shell. */
export function ReauthDialog() {
  const [asking, setAsking] = useState(false)
  const pending = useRef<((ok: boolean) => void) | null>(null)

  // Before paint, so no click can come first.
  useLayoutEffect(() => {
    platform.hooks.reauth = () => new Promise((resolve) => {
      pending.current = resolve
      setAsking(true)
    })
    return () => {
      platform.hooks.reauth = async () => false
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
  const [code, setCode] = useState('')

  const send = () => submit.run(async () => {
    await platform.post('/auth/reauth', { password, code })
    finish(true)
  })

  return (
    <Modal title={t('reauth.title')} sub={t('reauth.sub')} icon={ShieldCheck} size="max-w-md" ok={t('reauth.ok')} submit={submit} onSubmit={send} onClose={() => finish(false)}>
      <div className="space-y-4">
        <Field label={t('login.password')} type="password" autoComplete="current-password" maxLength={128} value={password} onChange={(e) => setPassword(e.target.value)} error={submit.fields.password} />
        <Field label={t('reauth.code')} hint={t('reauth.codeHint')} autoComplete="one-time-code" maxLength={40} mono value={code} onChange={(e) => setCode(e.target.value)} error={submit.fields.code} />
        {submit.error && <Note tone="rose" icon={CircleX}>{submit.error}</Note>}
      </div>
    </Modal>
  )
}
