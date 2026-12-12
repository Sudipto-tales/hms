import { vi } from 'vitest'

export type Reply = { status?: number; body?: unknown }
type Handler = Reply | ((body: any) => Reply | Promise<Reply>)

export const fail = (status: number, code: string, message = code, fields?: Record<string, string>): Reply => ({ status, body: { error: { code, message, fields } } })

/** Stands in for the API: 'POST /auth/login' → reply. A list gives its replies in turn, then repeats the last. */
export function server(prefix: string, routes: Record<string, Handler | Handler[]>) {
  const calls: { route: string; body: any }[] = []
  vi.stubGlobal('fetch', vi.fn(async (url: string, init: RequestInit = {}) => {
    const route = `${init.method ?? 'GET'} ${url.replace(prefix, '')}`
    const body = typeof init.body === 'string' ? JSON.parse(init.body) : init.body ?? undefined
    const nth = calls.filter((c) => c.route === route).length
    calls.push({ route, body })
    const found = routes[route]
    const h = Array.isArray(found) ? found[Math.min(nth, found.length - 1)] : found
    if (!h) throw new Error(`no reply for ${route}`)
    const { status = 200, body: out = {} } = typeof h === 'function' ? await h(body) : h
    return new Response(status === 204 ? null : JSON.stringify(out), { status })
  }))
  return { calls, count: (route: string) => calls.filter((c) => c.route === route).length, set: (route: string, h: Handler | Handler[]) => { routes[route] = h } }
}
