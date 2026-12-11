import { useEffect, useRef, useState } from 'react'
import { ApiError, isSessionOver } from '../lib/api.ts'
import i18n from '../i18n/index.ts'

/** One form's saving state: ignores a second submit, and sorts errors into per-field and general. */
export function useSubmit() {
  const form = useRef<HTMLFormElement>(null)
  const running = useRef(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [fields, setFields] = useState<Record<string, string>>({})

  useEffect(() => {
    if (Object.keys(fields).length) form.current?.querySelector<HTMLElement>('.invalid')?.focus()
  }, [fields])

  function fail(f: Record<string, string>, message = '') {
    setFields(f)
    setError(message)
  }

  /** onError returns true when it dealt with the error itself. */
  async function run(work: () => Promise<void>, onError?: (e: ApiError) => boolean | void) {
    if (running.current) return
    running.current = true
    setBusy(true)
    fail({})
    try {
      await work()
    } catch (e) {
      if (!(e instanceof ApiError)) {
        console.error(e)
        fail({}, i18n.t('common.serverError'))
      } else if (e.code !== 'cancelled' && !isSessionOver(e) && !onError?.(e)) {
        fail(e.fields, e.code === 'invalid_input' && form.current ? '' : e.message)
      }
    } finally {
      running.current = false
      setBusy(false)
    }
  }

  return { form, busy, error, fields, run, fail }
}
