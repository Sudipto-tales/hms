import { useQueryClient } from '@tanstack/react-query'
import { CircleX } from 'lucide-react'
import { useCallback, useEffect, useMemo, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from '../ui/toast.ts'
import { ApiError, isSessionOver, type createApi } from './api.ts'
import { SessionContext, type Person, type SessionState } from './session.ts'
import { store } from './store.ts'

// Shared by all tabs: they share the server's idle clock too.
const LAST_CALL = 'hms-last-call'

type Props = { api: ReturnType<typeof createApi>; idleMinutes: number; children: ReactNode }

export function SessionProvider({ api, idleMinutes: fallback, children }: Props) {
  const { t } = useTranslation()
  const queries = useQueryClient()
  const [state, setState] = useState<SessionState<Person>>({ status: 'loading' })

  const end = useCallback((notice?: string) => {
    queries.clear()
    setState({ status: 'out', notice })
  }, [queries])

  const signIn = useCallback((me: Person) => {
    queries.clear()
    setState({ status: 'in', me })
  }, [queries])

  const load = useCallback(async () => {
    try {
      const me = await api.get<Person>('/auth/me')
      setState((was) => {
        if (was.status === 'out') return was // signed out while this was on its way
        // Another tab may have signed in as someone else.
        if (was.status === 'in' && was.me.user.id !== me.user.id) queries.clear()
        return { status: 'in', me }
      })
    } catch (e) {
      if (!isSessionOver(e)) setState((was) => (was.status === 'loading' ? { status: 'failed' } : was))
    }
  }, [api, queries])

  useEffect(() => {
    const onCall = () => store.set(LAST_CALL, String(Date.now()))
    const onSessionOver = (e: ApiError) => {
      queries.clear()
      setState((was) => {
        if (was.status === 'out') return was // the first reason is the real one
        const firstVisit = was.status === 'loading' && e.code === 'not_signed_in'
        return { status: 'out', notice: firstVisit ? undefined : e.message }
      })
    }
    Object.assign(api.hooks, { onCall, onSessionOver })
    // oxlint-disable-next-line react/set-state-in-effect -- it sets state only once the server answers
    void load()
  }, [api, load, queries])

  const signedIn = state.status === 'in'
  const idleMinutes = (state.status === 'in' && state.me.idleMinutes) || fallback
  useEffect(() => {
    if (!signedIn) return
    // Asking the server on a timer would keep the session alive, so ask only once it must be over.
    const timer = setInterval(() => {
      const last = Number(store.get(LAST_CALL))
      if (!last || Date.now() - last < idleMinutes * 60_000 + 5_000) return
      void api.get('/auth/me').catch((e) => { if (!isSessionOver(e)) end(t('session.idle', { n: idleMinutes })) })
    }, 15_000)
    const focus = () => void load()
    window.addEventListener('focus', focus)
    return () => {
      clearInterval(timer)
      window.removeEventListener('focus', focus)
    }
  }, [api, idleMinutes, signedIn, load, end, t])

  const signOut = useCallback(async () => {
    try {
      await api.post('/auth/logout')
      end()
    } catch (e) {
      if (!isSessionOver(e)) toast((e as ApiError).message, '', 'rose', CircleX)
    }
  }, [api, end])

  const retry = useCallback(() => {
    setState({ status: 'loading' })
    void load()
  }, [load])

  const value = useMemo(() => ({ state, signIn, signOut, retry }), [state, signIn, signOut, retry])
  return <SessionContext value={value}>{children}</SessionContext>
}
