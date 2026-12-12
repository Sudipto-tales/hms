import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { fail, server } from '../../../test/server.ts'
import ConsoleApp from '../ConsoleApp.tsx'

const asha = { id: 'x', name: 'Asha Rao', email: 'asha@sun.example', status: 'invited', locked: false, lastLoginAt: null }
const ravi = { id: 'y', name: 'Ravi Sen', email: 'ravi@sun.example', status: 'active', locked: true, lastLoginAt: '2026-12-10T10:00:00Z' }
const path = '/tenants/a/admins'

async function open(routes: Parameters<typeof server>[1] = {}, permissions = ['console:view', 'tenant:manage']) {
  window.history.replaceState(null, '', '/tenants')
  const s = server('/api/v1/platform', {
    'GET /auth/me': { body: { user: { id: 'u1', name: 'Test Owner', email: 'o@example.com', role: 'owner' }, permissions } },
    'GET /tenants': { body: { tenants: [{ id: 'a', slug: 'sun', name: 'Sun Hospital', category: 'hospital', status: 'setup', slugFixed: false, createdAt: '2026-12-11T10:00:00Z', lastChange: null }] } },
    [`GET ${path}`]: { body: { admins: [asha, ravi] } },
    ...routes,
  })
  render(<ConsoleApp />)
  await click('Hospital admins: Sun Hospital')
  return s
}
const click = async (name: string | RegExp) => userEvent.click(await screen.findByRole('button', { name }))
const type = async (label: RegExp, text: string) => userEvent.type(await screen.findByLabelText(label), text)
const body = (s: ReturnType<typeof server>, route: string) => s.calls.find((c) => c.route === route)?.body

beforeEach(() => { vi.spyOn(window, 'scrollTo').mockImplementation(() => {}) })
afterEach(() => { vi.unstubAllGlobals() })

test('lists admins; only an invited one can be corrected or invited again', async () => {
  await open()
  const row = within((await screen.findByText('Ravi Sen')).closest('li')!)
  row.getByText('Active')
  row.getByText('Locked')
  row.getByText('Last sign-in 10 Dec 2026')
  expect(row.queryByRole('button')).toBeNull()
  screen.getByRole('button', { name: 'Send the invite again: Asha Rao' })
})

test('someone who may only look gets no buttons', async () => {
  await open({}, ['console:view'])
  await screen.findByText('Asha Rao')
  expect(screen.queryByRole('button', { name: /Invite admin|Send the invite|Correct/ })).toBeNull()
})

test('invites: empty, refused, then sent once', async () => {
  const s = await open({ [`POST ${path}`]: [fail(422, 'invalid_input', 'Check', { email: 'Already used here.' }), { status: 201, body: { admin: asha, emailSent: true } }] })
  await click('Invite admin')
  await click('Send invite')
  expect(await screen.findAllByText('This is required.')).toHaveLength(2)
  expect(s.count(`POST ${path}`)).toBe(0)
  await type(/Name/, ' Asha Rao ')
  await type(/Email/, 'asha@sun.example')
  await click('Send invite')
  await screen.findByText('Already used here.')
  await userEvent.dblClick(screen.getByRole('button', { name: 'Send invite' }))
  await screen.findByText('Invite sent')
  expect(s.count(`POST ${path}`)).toBe(2)
  expect(body(s, `POST ${path}`)).toEqual({ name: 'Asha Rao', email: 'asha@sun.example' })
  await screen.findByText('Ravi Sen')
})

test('no plan: says so', async () => {
  await open({ [`POST ${path}`]: fail(402, 'no_plan', 'Choose a plan first.') })
  await click('Invite admin')
  await type(/Name/, 'New')
  await type(/Email/, 'new@sun.example')
  await click('Send invite')
  await screen.findByText('Choose a plan first.')
})

test('corrects an email', async () => {
  const s = await open({ [`PATCH ${path}/x`]: { body: { admin: asha, emailSent: true } } })
  await click('Correct name or email: Asha Rao')
  const email = await screen.findByLabelText(/Email/)
  await userEvent.clear(email)
  await userEvent.type(email, 'asha.rao@sun.example')
  await click('Send invite')
  await screen.findByText('Ravi Sen') // back to the list
  expect(body(s, `PATCH ${path}/x`)).toEqual({ name: 'Asha Rao', email: 'asha.rao@sun.example' })
})

test('sending again: warns when the email did not go out, and shows a refusal', async () => {
  const s = await open({ [`POST ${path}/x/invite`]: [{ body: { admin: asha, emailSent: false } }, fail(409, 'already_active', 'Already active.')] })
  await click('Send the invite again: Asha Rao')
  await screen.findByText(/the email could not be sent/)
  await click('Send the invite again: Asha Rao')
  await screen.findByText('Already active.')
  await waitFor(() => expect(s.count(`POST ${path}/x/invite`)).toBe(2))
})
