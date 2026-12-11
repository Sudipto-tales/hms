import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { fail, server } from '../../../test/server.ts'
import ConsoleApp from '../ConsoleApp.tsx'
import type { Tenant } from './tenants.ts'

const me = (...permissions: string[]) => ({ user: { id: 'u1', name: 'Test Owner', email: 'o@example.com', role: 'owner' }, permissions })
const owner = me('console:view', 'tenant:manage')
const tenant = (over: Partial<Tenant> = {}): Tenant => ({ id: 'a', slug: 'sun', name: 'Sun Hospital', category: 'hospital', status: 'setup', slugFixed: false, createdAt: '2026-12-11T10:00:00Z', lastChange: null, ...over })
const moon = tenant({ id: 'b', slug: 'moon', name: 'Moon Hospital', status: 'inactive', lastChange: { to: 'inactive', reason: 'non_payment', note: '', by: 'Ravi K.', at: '2026-12-10T10:00:00Z' } })

function open(routes: Parameters<typeof server>[1] = {}, who: unknown = owner, tenants = [tenant(), moon]) {
  window.history.replaceState(null, '', '/tenants')
  const s = server('/api/v1/platform', { 'GET /auth/me': { body: who }, 'GET /tenants': { body: { tenants } }, ...routes })
  render(<ConsoleApp />)
  return s
}
const click = async (name: string | RegExp) => userEvent.click(await screen.findByRole('button', { name }))
const type = async (label: string | RegExp, text: string) => userEvent.type(await screen.findByLabelText(label), text)
const dialog = () => screen.queryByRole('dialog')
const flip = async (name: string) => userEvent.click(await screen.findByRole('switch', { name: `${name} is active` }))
const body = (s: ReturnType<typeof server>, route: string) => s.calls.find((c) => c.route === route)?.body

beforeEach(() => { vi.spyOn(window, 'scrollTo').mockImplementation(() => {}) })
afterEach(() => { vi.unstubAllGlobals() })

test('lists hospitals with address, state and who switched one off', async () => {
  open()
  const sun = within(await screen.findByRole('article', { name: 'Sun Hospital' }))
  sun.getByText('sun.localhost:5173')
  sun.getByText('Setting up')
  expect(sun.getByRole('switch').getAttribute('aria-checked')).toBe('true')
  const off = within(screen.getByRole('article', { name: 'Moon Hospital' }))
  off.getByText(/Deactivated by Ravi K\. · 10 Dec 2026/)
  off.getByText('Non-payment')
  expect(off.getByRole('switch').getAttribute('aria-checked')).toBe('false')
})

test('search, status filter and list view', async () => {
  open()
  await type('Search tenants', 'MOON')
  expect(screen.getAllByRole('article')).toHaveLength(1)
  screen.getByText('1 of 2')
  await userEvent.selectOptions(screen.getByLabelText('Status'), 'active')
  screen.getByText('No tenants match these filters.')
  await userEvent.clear(screen.getByLabelText('Search tenants'))
  await click('List')
  within(screen.getByRole('table')).getByText('Sun Hospital')
  expect(screen.queryByText('Moon Hospital')).toBeNull()
})

test('no hospitals, and a list that fails then loads', async () => {
  open({ 'GET /tenants': [fail(500, 'server_error'), { body: { tenants: [] } }] })
  await screen.findByText('This could not be loaded.')
  await click('Try again')
  await screen.findByText('No hospitals yet')
})

test('without tenant:manage nothing can be changed; without console:view nothing is asked for', async () => {
  open({}, me('console:view'))
  await screen.findByRole('article', { name: 'Sun Hospital' })
  expect(screen.queryByRole('button', { name: 'Add tenant' })).toBeNull()
  expect(screen.queryByRole('button', { name: /^Edit/ })).toBeNull()
  for (const s of screen.getAllByRole<HTMLButtonElement>('switch')) expect(s.disabled).toBe(true)
})

test('no permission to see the list', async () => {
  const s = open({}, me('system:view'))
  await screen.findByText('No access')
  expect(s.count('GET /tenants')).toBe(0)
  expect(screen.queryByRole('link', { name: 'All Tenants' })).toBeNull()
})

test('add: saves once, closes, reloads the list', async () => {
  let done = () => {}
  const s = open({ 'POST /tenants': () => new Promise((r) => { done = () => r({ status: 201 }) }) })
  await click('Add tenant')
  await type(/Hospital name/, '  Star Hospital ')
  await type(/Subdomain/, 'STAR')
  screen.getByText('Its address: star.localhost:5173')
  await click('Save')
  expect(screen.getByRole<HTMLButtonElement>('button', { name: 'Save' }).disabled).toBe(true)
  await userEvent.keyboard('{Enter}')
  done()
  await waitFor(() => expect(dialog()).toBeNull())
  expect(s.count('POST /tenants')).toBe(1)
  expect(body(s, 'POST /tenants')).toEqual({ name: 'Star Hospital', slug: 'star' })
  await waitFor(() => expect(s.count('GET /tenants')).toBe(2))
})

test('add: empty and malformed input never reaches the server', async () => {
  const s = open()
  await click('Add tenant')
  await click('Save')
  expect(screen.getAllByText('This is required.')).toHaveLength(2)
  await type(/Hospital name/, 'X')
  const slug = screen.getByLabelText<HTMLInputElement>(/Subdomain/)
  for (const bad of ['ab', '1sun', 'su--n', 'sun-', 'su n', 'sún']) {
    await userEvent.clear(slug)
    await userEvent.type(slug, bad)
    await click('Save')
    expect(slug.getAttribute('aria-invalid')).toBe('true')
  }
  expect(s.count('POST /tenants')).toBe(0)
})

test('add: a taken address shows under the field and what was typed stays', async () => {
  open({ 'POST /tenants': fail(422, 'invalid_input', 'x', { slug: 'Another hospital already uses this address.' }) })
  await click('Add tenant')
  await type(/Hospital name/, 'Sun Two')
  await type(/Subdomain/, 'sun')
  await click('Save')
  await screen.findByText('Another hospital already uses this address.')
  expect((screen.getByLabelText(/Hospital name/) as HTMLInputElement).value).toBe('Sun Two')
  expect(screen.getByLabelText(/Subdomain/).getAttribute('aria-invalid')).toBe('true')
})

test('edit: starts filled in; a live hospital keeps its address', async () => {
  const s = open({ 'PATCH /tenants/a': { body: {} } }, owner, [tenant({ status: 'live', slugFixed: true })])
  await click('Edit: Sun Hospital')
  expect(screen.getByLabelText<HTMLInputElement>(/Subdomain/).disabled).toBe(true)
  await type(/Hospital name/, ' East')
  await click('Save')
  await waitFor(() => expect(dialog()).toBeNull())
  expect(body(s, 'PATCH /tenants/a')).toEqual({ name: 'Sun Hospital East', slug: 'sun' })
})

test('switch off: needs a reason, a note for some reasons, and the subdomain typed', async () => {
  const s = open({ 'POST /tenants/a/status': { body: {} } })
  await flip('Sun Hospital')
  await click('Deactivate now')
  screen.getByText('Choose a reason')
  screen.getByText('Type sun exactly.')
  await userEvent.click(screen.getByLabelText('Security incident'))
  await type(/to confirm/, 'sum')
  await click('Deactivate now')
  screen.getByText('Add a short note for this reason.')
  screen.getByText('Type sun exactly.')
  expect(s.count('POST /tenants/a/status')).toBe(0)

  await type('Note', 'Stolen laptop')
  await userEvent.clear(screen.getByLabelText(/to confirm/))
  await type(/to confirm/, 'sun')
  await click('Deactivate now')
  await waitFor(() => expect(dialog()).toBeNull())
  expect(body(s, 'POST /tenants/a/status')).toEqual({ status: 'inactive', reason: 'security', note: 'Stolen laptop', confirm: 'sun' })
  await waitFor(() => expect(s.count('GET /tenants')).toBe(2))
})

test('switch on: a reason only; cancelling changes nothing', async () => {
  const s = open({ 'POST /tenants/b/status': { body: {} } })
  await flip('Moon Hospital')
  await click('Cancel')
  expect(screen.getByRole('switch', { name: 'Moon Hospital is active' }).getAttribute('aria-checked')).toBe('false')
  await flip('Moon Hospital')
  expect(screen.queryByLabelText(/to confirm/)).toBeNull()
  await userEvent.click(screen.getByLabelText('Payment received'))
  await click('Reactivate')
  await waitFor(() => expect(dialog()).toBeNull())
  expect(body(s, 'POST /tenants/b/status')).toEqual({ status: 'active', reason: 'payment_received', note: '', confirm: '' })
})

test('switch: someone else was faster', async () => {
  const s = open({ 'POST /tenants/b/status': fail(409, 'already_done', 'Someone already changed this. Please reload the page.') })
  await flip('Moon Hospital')
  await userEvent.click(screen.getByLabelText('Payment received'))
  await click('Reactivate')
  await screen.findByText(/Someone already changed this/)
  await waitFor(() => expect(s.count('GET /tenants')).toBe(2))
})

test('switch: confirming the password carries on where it stopped', async () => {
  const s = open({ 'POST /tenants/b/status': [fail(403, 'reauth_required'), { body: {} }], 'POST /auth/reauth': { status: 204 } })
  await flip('Moon Hospital')
  await userEvent.click(screen.getByLabelText('Payment received'))
  await click('Reactivate')
  await type('Password', 'pw')
  await type('Code', '123456')
  await click('Confirm')
  await waitFor(() => expect(dialog()).toBeNull())
  expect(s.count('POST /tenants/b/status')).toBe(2)
})
