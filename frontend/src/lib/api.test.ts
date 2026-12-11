import { expect, test, vi } from 'vitest'
import { fail, server } from '../test/server.ts'
import { ApiError, createApi } from './api.ts'

const caught = (p: Promise<unknown>) => p.then(() => { throw new Error('should fail') }, (e: ApiError) => e)

test('sends JSON with the cookie and reads the answer', async () => {
  server('/x', { 'POST /a': (b) => ({ body: { got: b } }) })
  expect(await createApi('/x').post('/a', { n: 1 })).toEqual({ got: { n: 1 } })
  expect(vi.mocked(fetch).mock.calls[0][1]).toMatchObject({ credentials: 'include', headers: { 'Content-Type': 'application/json' } })
})

test('204 has no answer', async () => {
  server('/x', { 'DELETE /a': { status: 204 } })
  expect(await createApi('/x').del('/a')).toBeUndefined()
})

test('keeps the code, message and fields of a refusal', async () => {
  server('/x', { 'POST /a': fail(422, 'invalid_input', 'Fix it', { name: 'Bad' }) })
  expect(await caught(createApi('/x').post('/a', {}))).toMatchObject({ status: 422, code: 'invalid_input', message: 'Fix it', fields: { name: 'Bad' } })
})

test('a page that is not JSON, or no answer, becomes a readable error', async () => {
  vi.stubGlobal('fetch', async () => new Response('<h1>502</h1>', { status: 502 }))
  expect(await caught(createApi('/x').get('/a'))).toMatchObject({ code: 'server_error', message: 'Something went wrong. Please try again.' })
  vi.stubGlobal('fetch', async () => { throw new TypeError('refused') })
  expect(await caught(createApi('/x').get('/a'))).toMatchObject({ status: 0, code: 'offline' })
})

test.each([['idle_timeout', 1], ['signed_in_elsewhere', 1], ['not_signed_in', 1], ['session_expired', 1], ['bad_code', 0], ['bad_credentials', 0]])('401 %s ends the session: %i', async (code, times) => {
  server('/x', { 'GET /a': fail(401, code) })
  const api = createApi('/x')
  api.hooks.onSessionOver = vi.fn()
  await caught(api.get('/a'))
  expect(api.hooks.onSessionOver).toHaveBeenCalledTimes(times)
})

test('asks once for the password, then repeats every waiting call', async () => {
  const s = server('/x', { 'POST /a': [fail(403, 'reauth_required'), fail(403, 'reauth_required'), { body: { ok: 1 } }] })
  const api = createApi('/x')
  api.hooks.reauth = vi.fn(async () => true)
  expect(await Promise.all([api.post('/a', { n: 1 }), api.post('/a', { n: 2 })])).toEqual([{ ok: 1 }, { ok: 1 }])
  expect(api.hooks.reauth).toHaveBeenCalledTimes(1)
  expect(s.calls.map((c) => c.body.n)).toEqual([1, 2, 1, 2])
})

test('cancelling does not repeat the call', async () => {
  const s = server('/x', { 'POST /a': fail(403, 'reauth_required') })
  expect(await caught(createApi('/x').post('/a', {}))).toMatchObject({ code: 'cancelled' })
  expect(s.count('POST /a')).toBe(1)
})
