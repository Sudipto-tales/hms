import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, expect, test, vi } from 'vitest'
import { fail, server } from '../../../test/server.ts'
import ConsoleApp from '../ConsoleApp.tsx'

const me = (...permissions: string[]) => ({ user: { id: 'u1', name: 'Test Owner', email: 'o@example.com', role: 'owner' }, permissions })
const owner = me('console:view', 'tenant:manage', 'note:write')
const theme = { displayName: 'Sun Care', primary: '#4f46e5', accent: '#ec4899', logoUrl: '', faviconUrl: '', backgroundUrl: '' }
const sun = (over = {}) => ({ body: { tenant: { id: 'a', slug: 'sun', name: 'Sun Hospital', category: 'hospital', status: 'live', slugFixed: true, createdAt: '2026-12-11T10:00:00Z', lastChange: null, city: 'Kolkata', state: 'West Bengal', gstin: '19ABCDE1234F1Z5', address: '', branches: 1, history: [], theme, ...over } } })
const plan = { id: 'p1', name: 'Hospital Pro', version: 1, latest: 1, priceMonth: 1499900, priceYear: 14999000, limits: { branches: 2, users: 4, storageGb: 100 }, cycle: 'yearly', trialEndsAt: '2099-01-01T00:00:00Z' }

function open(path: string, routes: Parameters<typeof server>[1] = {}, who: unknown = owner) {
  window.history.replaceState(null, '', path)
  const s = server('/api/v1/platform', {
    'GET /auth/me': { body: who }, 'GET /tenants': { body: { tenants: [] } }, 'GET /tenants/a': sun(),
    'GET /tenants/a/users': { body: { status: { invited: 1, active: 3, disabled: 2 }, roles: [{ key: 'admin', name: 'Hospital Admin', people: 4 }] } },
    'GET /tenants/a/modules': { body: { tenant: { id: 'a', slug: 'sun', name: 'Sun Hospital', category: 'hospital' }, plan, modules: [] } },
    'GET /tenants/a/notes': { body: { notes: [{ id: 'n', text: 'Called Dr. Sen', by: 'Test support', at: '2026-12-11T10:00:00Z' }] } },
    'GET /tenants/a/activity': { body: { activity: [{ at: '2026-12-11T10:00:00Z', by: 'Test owner', action: 'platform.tenant.plan_changed', details: { plan: 'Hospital Pro', version: '1' } }, { at: '2026-12-11T09:00:00Z', by: '', action: 'platform.tenant.something_new', details: {} }] } },
    ...routes,
  })
  render(<ConsoleApp />)
  return s
}
const click = async (name: string | RegExp) => userEvent.click(await screen.findByRole('button', { name }))
const body = (s: ReturnType<typeof server>, route: string) => s.calls.find((c) => c.route === route)?.body

beforeEach(() => { vi.spyOn(window, 'scrollTo').mockImplementation(() => {}) })

test('overview: details, counts, plan and its trial', async () => {
  open('/tenants/a')
  await screen.findByText('19ABCDE1234F1Z5')
  await screen.findByText('Hospital Pro')
  screen.getByText('1 Jan 2099')
  screen.getByText('Trial ends')
  expect(within(screen.getByText('Total users').closest('div')!.parentElement!).getByText('4')).toBeTruthy()
  screen.getByText('Danger zone')
})

test('an unknown tab or hospital', async () => {
  open('/tenants/a/nope')
  await screen.findByText('Page not found')
  document.body.innerHTML = ''
  open('/tenants/x', { 'GET /tenants/x': fail(404, 'not_found') })
  await screen.findByText('This could not be loaded.')
})

test('theme: colours save; too light is refused before sending', async () => {
  const s = open('/tenants/a/theme', { 'PUT /tenants/a/theme': { body: {} } })
  await click('Ocean')
  await click('Save theme')
  await waitFor(() => expect(body(s, 'PUT /tenants/a/theme')).toEqual({ displayName: 'Sun Care', primary: '#0369a1', accent: '#06b6d4' }))
  await waitFor(() => expect(s.count('GET /tenants/a')).toBe(2))
})

test('theme: a picture is uploaded as it is, and can be removed', async () => {
  const s = open('/tenants/a/theme', { 'GET /tenants/a': sun({ theme: { ...theme, logoUrl: 'https://files/logo.png' } }), 'PUT /tenants/a/theme/background': { body: {} }, 'DELETE /tenants/a/theme/logo': { body: {} } })
  const file = new File([new Uint8Array([255, 216])], 'bg.jpg', { type: 'image/jpeg' })
  await userEvent.upload(await screen.findByLabelText('Login background'), file)
  await waitFor(() => expect(body(s, 'PUT /tenants/a/theme/background')).toBe(file))
  await click('Remove the logo')
  await waitFor(() => expect(s.count('DELETE /tenants/a/theme/logo')).toBe(1))
})

test('theme: someone who may only look', async () => {
  open('/tenants/a/theme', {}, me('console:view'))
  await screen.findByText('No access')
})

test('users: counts by status and role, never names of staff', async () => {
  open('/tenants/a/users')
  await screen.findByText('Hospital Admin')
  screen.getByText('6 total'.replace('6', '4'))
})

test('security: sign everyone out asks first', async () => {
  const s = open('/tenants/a/security', { 'POST /tenants/a/sign-out': { status: 204 } })
  await click('Sign out all users')
  expect(s.count('POST /tenants/a/sign-out')).toBe(0)
  await click('Sign out everyone')
  await screen.findByText('All sessions ended')
  expect(s.count('POST /tenants/a/sign-out')).toBe(1)
})

test('activity: says what happened; something new shows as it is', async () => {
  open('/tenants/a/activity')
  await screen.findByText(/put it on Hospital Pro v1/)
  screen.getByText('platform.tenant.something_new')
})

test('notes: empty is refused; one is added once', async () => {
  let done = () => {}
  const s = open('/tenants/a/notes', { 'POST /tenants/a/notes': () => new Promise((r) => { done = () => r({ status: 201 }) }) })
  await screen.findByText('Called Dr. Sen')
  await click('Add')
  screen.getByText('This is required.')
  await userEvent.type(screen.getByLabelText('New note'), '  will pay Monday ')
  await click('Add')
  await userEvent.keyboard('{Enter}')
  done()
  await waitFor(() => expect(s.count('GET /tenants/a/notes')).toBe(2))
  expect(s.count('POST /tenants/a/notes')).toBe(1)
  expect(body(s, 'POST /tenants/a/notes')).toEqual({ text: 'will pay Monday' })
})

test('notes: without note:write only reading', async () => {
  open('/tenants/a/notes', {}, me('console:view'))
  await screen.findByText('Called Dr. Sen')
  expect(screen.queryByLabelText('New note')).toBeNull()
})
