import i18n from '../i18n/index.ts'

export class ApiError extends Error {
  status: number
  code: string
  fields: Record<string, string>
  constructor(status: number, code: string, message: string, fields: Record<string, string> = {}) {
    super(message)
    this.status = status
    this.code = code
    this.fields = fields
  }
}

const sessionOver = new Set(['not_signed_in', 'idle_timeout', 'session_expired', 'signed_in_elsewhere'])
export const isSessionOver = (e: unknown) => e instanceof ApiError && e.status === 401 && sessionOver.has(e.code)

type Method = 'GET' | 'POST' | 'PUT' | 'PATCH' | 'DELETE'
const host = import.meta.env.VITE_API_URL ?? ''

export function createApi(prefix: string) {
  const hooks = {
    /** The server no longer accepts this session. */
    onSessionOver: (() => {}) as (e: ApiError) => void,
    /** Asks for password and code; false when the person cancels. */
    reauth: async () => false,
    /** The server accepted a call, which restarts its idle clock. */
    onCall: () => {},
    /** Hospital pages: the subscription has ended since the page last asked. */
    onEnded: (() => {}) as (e: ApiError) => void,
    /** Sent with every call (the hospital app's branch). */
    headers: (): Record<string, string> => ({}),
    /** The branch sent is no longer the person's: true when it was forgotten and the call may go again. */
    onBranchGone: () => false,
  }
  let asking: Promise<boolean> | null = null

  async function send<T>(method: Method, path: string, body?: unknown, blob = false, retried = false): Promise<T> {
    let res: Response
    const file = body instanceof Blob ? body : null
    try {
      res = await fetch(host + prefix + path, {
        method,
        credentials: 'include',
        headers: { ...hooks.headers(), ...(body === undefined ? {} : { 'Content-Type': file ? file.type : 'application/json' }) },
        body: file ?? (body === undefined ? undefined : JSON.stringify(body)),
        signal: AbortSignal.timeout(30_000),
      })
    } catch {
      throw new ApiError(0, 'offline', i18n.t('common.offline'))
    }
    if (res.ok) {
      hooks.onCall()
      return (res.status === 204 ? undefined : blob ? await res.blob() : await res.json()) as T
    }
    const e = await res.json().then((b) => b?.error, () => null)
    const err = new ApiError(res.status, e?.code ?? 'server_error', e?.message ?? i18n.t('common.serverError'), e?.fields)
    if (err.code === 'branch_forbidden' && !retried && hooks.onBranchGone()) return send<T>(method, path, body, blob, true)
    if (isSessionOver(err)) hooks.onSessionOver(err)
    if (res.status === 402 && (err.code === 'renew_only' || err.code === 'subscription_ended')) hooks.onEnded(err)
    throw err
  }

  async function call<T>(method: Method, path: string, body?: unknown, blob = false): Promise<T> {
    try {
      return await send<T>(method, path, body, blob)
    } catch (e) {
      if (!(e instanceof ApiError) || e.code !== 'reauth_required') throw e
      // Several calls can hit this at once: one dialog answers them all.
      asking ??= hooks.reauth().finally(() => (asking = null))
      if (!(await asking)) throw new ApiError(403, 'cancelled', e.message)
      return send<T>(method, path, body, blob)
    }
  }

  return {
    hooks,
    get: <T>(path: string) => call<T>('GET', path),
    post: <T = void>(path: string, body?: unknown) => call<T>('POST', path, body),
    put: <T = void>(path: string, body?: unknown) => call<T>('PUT', path, body),
    patch: <T = void>(path: string, body?: unknown) => call<T>('PATCH', path, body),
    del: <T = void>(path: string) => call<T>('DELETE', path),
    /** A file the server sends, such as a CSV export. */
    file: (path: string) => call<Blob>('GET', path, undefined, true),
  }
}
