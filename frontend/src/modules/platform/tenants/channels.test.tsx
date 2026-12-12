import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, expect, test, vi } from 'vitest'
import { fail, server } from '../../../test/server.ts'
import ConsoleApp from '../ConsoleApp.tsx'

const me = (...permissions: string[]) => ({ user: { id: 'u1', name: 'Test Owner', email: 'o@example.com', role: 'owner' }, permissions })
const owner = me('console:view', 'tenant:manage', 'channels:manage')
const providers = [
  { key: 'smtp', channel: 'email', name: 'SMTP', fields: [{ key: 'host', label: 'Server', type: 'text', required: true }, { key: 'port', label: 'Port', type: 'number', required: true }, { key: 'password', label: 'Password', type: 'text', required: false, secret: true }, { key: 'from_email', label: 'From email', type: 'email', required: true }] },
  { key: 'meta_whatsapp', channel: 'whatsapp', name: 'Meta Cloud API', fields: [{ key: 'phone_number_id', label: 'Phone number ID', type: 'digits', required: true }, { key: 'access_token', label: 'Access token', type: 'text', required: true, secret: true }] },
]
const wa = { id: 'c1', channel: 'whatsapp', provider: 'meta_whatsapp', label: 'Transactional', settings: { phone_number_id: '123456' }, secrets: { access_token: '••••9876' }, status: 'failing', lastTestedAt: null, lastError: 'Invalid OAuth access token.' }
const mail = { id: 'c2', channel: 'email', provider: 'smtp', label: 'Main', settings: { host: 'smtp.x.com', port: '587', from_email: 'a@b.com' }, secrets: {}, status: 'verified', lastTestedAt: null, lastError: '' }
const setup = { body: { channels: [wa, mail], routes: [{ purpose: 'appointment', primary: 'c1', fallback: 'c2' }], templates: [{ id: 't1', key: 'appointment_booked', channel: 'whatsapp', subject: '', body: 'Hi {{name}}', ref: 'appt', language: 'en', approved: false }] } }
const sun = { body: { tenant: { id: 'a', slug: 'sun', name: 'Sun Hospital', category: 'hospital', status: 'live', slugFixed: true, createdAt: '2026-12-11T10:00:00Z', lastChange: null, city: '', state: '', gstin: '', address: '', branches: 1, history: [], theme: null } } }
const sent = { body: { messages: [{ at: '2026-12-11T10:00:00Z', purpose: 'appointment', template: 'appointment_booked', to: 'r•••@x.com', channel: 'email', label: 'Main', status: 'sent', attempts: 4, fallback: true, error: '' }] } }

function open(routes: Parameters<typeof server>[1] = {}, who: unknown = owner) {
  window.history.replaceState(null, '', '/tenants/a/channels')
  const s = server('/api/v1/platform', {
    'GET /auth/me': { body: who }, 'GET /tenants': { body: { tenants: [] } }, 'GET /tenants/a': sun, 'GET /channel-providers': { body: { providers } },
    'GET /tenants/a/channels': setup, 'GET /tenants/a/messages': sent, ...routes,
  })
  render(<ConsoleApp />)
  return s
}
const click = async (name: string | RegExp) => userEvent.click(await screen.findByRole('button', { name }))
const body = (s: ReturnType<typeof server>, route: string) => s.calls.filter((c) => c.route === route).map((c) => c.body)

beforeEach(() => { vi.spyOn(window, 'scrollTo').mockImplementation(() => {}) })

test('shows each channel, its state and only the end of its key; recent messages', async () => {
  open()
  const card = within(await screen.findByRole('article', { name: 'WhatsApp' }))
  card.getByText('Failing')
  card.getByText('••••9876')
  card.getByText('Invalid OAuth access token.')
  within(screen.getByRole('article', { name: 'SMS' })).getByText('Not set up.')
  await screen.findByText(/via fallback · 4 tries/)
  expect(screen.getByLabelText<HTMLSelectElement>('Primary: Appointments').value).toBe('c1')
  screen.getByText('Pending approval')
})

test('a new sender: the form comes from the provider, secrets are hidden, empty is refused', async () => {
  let done = () => {}
  const s = open({ 'POST /tenants/a/channels': () => new Promise((r) => { done = () => r({ status: 201, body: {} }) }) })
  await click('Add WhatsApp sender')
  await click('Save')
  expect(screen.getAllByText('This is required.')).toHaveLength(2)
  expect(s.count('POST /tenants/a/channels')).toBe(0)
  expect(screen.getByLabelText(/Access token/).getAttribute('type')).toBe('password')
  await userEvent.type(screen.getByLabelText(/Phone number ID/), '998877')
  await userEvent.type(screen.getByLabelText(/Access token/), 'tok-123')
  await click('Save')
  await userEvent.keyboard('{Enter}')
  done()
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  expect(body(s, 'POST /tenants/a/channels')).toEqual([{ channel: 'whatsapp', provider: 'meta_whatsapp', label: 'Transactional', fields: { phone_number_id: '998877', access_token: 'tok-123' } }])
})

test('changing a sender keeps the saved key when left blank; a field the server refuses shows under it', async () => {
  const s = open({ 'PUT /tenants/a/channels/c1': [fail(422, 'invalid_input', 'x', { phone_number_id: 'Digits only, as shown by the provider.' }), { body: {} }] })
  const card = within(await screen.findByRole('article', { name: 'WhatsApp' }))
  await userEvent.click(card.getByRole('button', { name: 'Configure' }))
  expect(screen.getByLabelText<HTMLInputElement>(/Access token/).placeholder).toBe('Leave blank to keep ••••9876')
  await click('Save')
  await screen.findByText('Digits only, as shown by the provider.')
  await click('Save')
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  expect(body(s, 'PUT /tenants/a/channels/c1')[0]).toEqual({ channel: 'whatsapp', provider: 'meta_whatsapp', label: 'Transactional', fields: { phone_number_id: '123456', access_token: '' } })
})

test('send test shows what the provider said', async () => {
  const s = open({ 'POST /tenants/a/channels/c1/test': { body: { ok: false, error: 'the provider answered 401: bad token' } } })
  const card = within(await screen.findByRole('article', { name: 'WhatsApp' }))
  await userEvent.click(card.getByRole('button', { name: 'Send test' }))
  await userEvent.type(screen.getByLabelText(/Mobile number/), '9830012345')
  await userEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Send test' }))
  await screen.findByText('the provider answered 401: bad token')
  expect(body(s, 'POST /tenants/a/channels/c1/test')).toEqual([{ to: '9830012345', template: 'hello_world', language: 'en_US' }])
})

test('routing: saved as chosen; a refusal shows on its row', async () => {
  const s = open({ 'PUT /tenants/a/routing': [fail(422, 'invalid_input', 'x', { marketing: 'Marketing needs a sender of its own, not the one used for OTP.' }), { status: 204 }] })
  await userEvent.selectOptions(await screen.findByLabelText('Primary: OTP / sign-in'), 'c1')
  await userEvent.selectOptions(screen.getByLabelText('Primary: Marketing'), 'c1')
  await click('Save routing')
  await screen.findByText('Marketing needs a sender of its own, not the one used for OTP.')
  await userEvent.selectOptions(screen.getByLabelText('Primary: Marketing'), 'c2')
  await click('Save routing')
  await waitFor(() => expect(s.count('PUT /tenants/a/routing')).toBe(2))
  expect(body(s, 'PUT /tenants/a/routing')[1]).toEqual({ routes: [
    { purpose: 'otp', primary: 'c1', fallback: '' }, { purpose: 'appointment', primary: 'c1', fallback: 'c2' }, { purpose: 'marketing', primary: 'c2', fallback: '' },
  ] })
})

test('a template: name rule, SMS needs its DLT ID; the variables are listed', async () => {
  const s = open({ 'POST /tenants/a/templates': { status: 201, body: {} } })
  await click('New template')
  await userEvent.type(screen.getByLabelText(/Template name/), 'Bad Name')
  await userEvent.selectOptions(screen.getByLabelText('Channel'), 'sms')
  await click('Save')
  screen.getByText('Lower-case letters, digits and _, such as appointment_booked.')
  expect(screen.getAllByText('This is required.')).toHaveLength(2)
  await userEvent.clear(screen.getByLabelText(/Template name/))
  await userEvent.type(screen.getByLabelText(/Template name/), 'login_code')
  await userEvent.type(screen.getByLabelText(/Approved template name/), 'flow-1')
  await userEvent.type(screen.getByLabelText(/Message/), 'Your code is {{{{code}}')
  screen.getByText(/In this text: code/)
  await click('Save')
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  expect(body(s, 'POST /tenants/a/templates')).toEqual([{ key: 'login_code', channel: 'sms', subject: '', body: 'Your code is {{code}}', ref: 'flow-1', language: 'en', approved: false }])
})

test('a routed sender can’t be removed: the reason shows', async () => {
  open({ 'DELETE /tenants/a/channels/c1': fail(409, 'in_use', 'Messages are routed to this channel. Change the routing first.') })
  await click('Remove Transactional')
  await screen.findByText('Messages are routed to this channel. Change the routing first.')
})

test('someone who may only look', async () => {
  open({}, me('console:view'))
  await screen.findByRole('article', { name: 'WhatsApp' })
  expect(screen.queryByRole('button', { name: /Configure|Send test|Save routing|New template|Add .* sender|Send a sample/ })).toBeNull()
  expect(screen.getByLabelText<HTMLSelectElement>('Primary: Appointments').disabled).toBe(true)
})

test('it could not be loaded', async () => {
  open({ 'GET /tenants/a/channels': [fail(500, 'server_error'), setup] })
  await screen.findByText('This could not be loaded.')
  await click('Try again')
  await screen.findByRole('article', { name: 'WhatsApp' })
})
