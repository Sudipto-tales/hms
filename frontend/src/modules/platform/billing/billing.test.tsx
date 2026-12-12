import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, expect, test, vi } from 'vitest'
import { fail, server, type Reply } from '../../../test/server.ts'
import ConsoleApp from '../ConsoleApp.tsx'

const me = (role: string, ...permissions: string[]) => ({ user: { id: 'u1', name: 'Test', email: 'o@example.com', role }, permissions })
const owner = me('owner', 'console:view', 'tenant:manage', 'subscription:manage', 'subscription:extend', 'settings:manage')
const finance = me('finance', 'console:view', 'subscription:manage')
const viewer = me('viewer', 'console:view')

const plan = { name: 'Hospital Pro', version: 2, cycle: 'yearly', pricePaise: 9999000, limits: { branches: 5, users: 150, storageGb: 200 } }
const invoice = { id: 'i1', number: 'HMS/26-27/00042', issuedAt: '2026-12-20T10:00:00Z', dueAt: '2027-01-04T00:00:00Z', periodStart: '2027-01-04', periodEnd: '2028-01-03', taxablePaise: 9999000, taxPaise: 1799820, totalPaise: 11798800, paidPaise: 0, status: 'issued', byName: 'HMS' }
const row = (over: object) => ({ tenantId: 'a', slug: 'sun', name: 'Sun Hospital', status: 'due', renewsAt: '2027-01-04T00:00:00Z', graceEndsAt: '2027-01-11T00:00:00Z', daysLeft: 9, plan, invoice, ...over })
const rows = [row({}), row({ tenantId: 'b', name: 'Moon Clinic', status: 'grace', daysLeft: -2, invoice: null }), row({ tenantId: 'c', name: 'Star Hospital', status: 'expired', daysLeft: -30, invoice: null }), row({ tenantId: 'd', name: 'Lake Hospital', status: 'trial', daysLeft: 40, invoice: null })]
const sun = { body: { tenant: { id: 'a', slug: 'sun', name: 'Sun Hospital', category: 'hospital', status: 'live', slugFixed: true, createdAt: '2026-12-11T10:00:00Z', lastChange: null, city: '', state: '', gstin: '', address: '', branches: 1, history: [], theme: null } } }
const one = { body: { subscription: { status: 'due', renewsAt: '2027-01-04T00:00:00Z', graceEndsAt: '2027-01-11T00:00:00Z', daysLeft: 9 }, startedAt: '2026-12-11T10:00:00Z', plan, invoices: [invoice], canArchive: false, payments: [], creditPaise: 0, makerChecker: { wanted: true, works: false, eligible: 1 },
  events: [{ from: 'active', to: 'due', event: 'invoiced', reason: 'HMS/26-27/00042', renewsAt: '2027-01-04T00:00:00Z', byName: 'HMS', at: '2026-12-20T10:00:00Z' }] } }
const states = ['Karnataka', 'West Bengal']
const saved = { legalName: 'HMS Cloud Pvt Ltd', gstin: '19AAACH1234M1Z5', state: 'West Bengal', address: '12 Camac Street', email: '', invoicePrefix: 'HMS', byName: 'Test', updatedAt: '2026-12-12T10:00:00Z' }

function open(path: string, routes: Parameters<typeof server>[1] = {}, who: unknown = owner) {
  window.history.replaceState(null, '', path)
  const s = server('/api/v1/platform', {
    'GET /auth/me': { body: who }, 'GET /tenants': { body: { tenants: [] } }, 'GET /subscriptions': { body: { subscriptions: rows } },
    'GET /tenants/a': sun, 'GET /tenants/a/subscription': one, 'GET /settings/invoicing': { body: { settings: saved, states, makerChecker: { wanted: true, works: false, eligible: 1 }, approvalAbovePaise: 5000000 } }, ...routes,
  })
  render(<ConsoleApp />)
  return s
}
const click = async (name: string | RegExp) => userEvent.click(await screen.findByRole('button', { name }))
const last = (s: ReturnType<typeof server>, route: string) => s.calls.findLast((c) => c.route === route)?.body

beforeEach(() => { vi.spyOn(window, 'scrollTo').mockImplementation(() => {}) })

test('lists subscriptions with counts, amounts due and days, and filters them', async () => {
  open('/subscriptions')
  const sunRow = await screen.findByRole('row', { name: /Sun Hospital/ })
  within(sunRow).getByText('₹1,17,988')
  within(sunRow).getByText('9 days left')
  within(sunRow).getByText('Invoice due')
  within(screen.getByRole('row', { name: /Moon Clinic/ })).getByText('2 days overdue')
  screen.getByText('MRR (excl. GST)')
  await click('Grace')
  expect(screen.queryByText('Sun Hospital')).toBeNull()
  screen.getByText('Moon Clinic')
  await click('Renewing ≤ 15 days')
  screen.getByText('Sun Hospital')
  expect(screen.queryByText('Lake Hospital')).toBeNull()
})

test('switching off asks for a reason and is sent once', async () => {
  let done: (r: Reply) => void = () => {}
  const s = open('/subscriptions', { 'POST /tenants/a/subscription/off': () => new Promise<Reply>((r) => { done = r }) })
  await userEvent.click(await screen.findByRole('switch', { name: 'Subscription of Sun Hospital active' }))
  await click('Deactivate subscription')
  screen.getByText('Choose a reason.')
  await userEvent.click(screen.getByLabelText('Other'))
  await click('Deactivate subscription')
  screen.getByText('Say what the reason is.')
  await userEvent.click(screen.getByLabelText('Non-payment'))
  await click('Deactivate subscription')
  await click('Deactivate subscription')
  done({ status: 204 })
  await screen.findByText('Subscription deactivated')
  expect(s.count('POST /tenants/a/subscription/off')).toBe(1)
  expect(last(s, 'POST /tenants/a/subscription/off')).toEqual({ reason: 'Non-payment' })
})

test('switching on sends the date; refused dates show on the field', async () => {
  const s = open('/subscriptions', { 'POST /tenants/c/subscription/on': fail(422, 'invalid_input', 'Fix', { renewsOn: 'Choose a date after today and within 3 years.' }) })
  await userEvent.click(await screen.findByRole('switch', { name: 'Subscription of Star Hospital active' }))
  await userEvent.click(screen.getByLabelText('Payment received offline'))
  await click('Activate')
  await screen.findByText('Choose a date after today and within 3 years.')
  expect(last(s, 'POST /tenants/c/subscription/on')).toMatchObject({ reason: 'Payment received offline', renewsOn: expect.stringMatching(/^\d{4}-\d{2}-\d{2}$/) })
})

test('finance may switch off, not on; a viewer may do neither', async () => {
  open('/subscriptions', {}, finance)
  expect((await screen.findByRole('switch', { name: 'Subscription of Sun Hospital active' })).matches(':disabled')).toBe(false)
  expect(screen.getByRole('switch', { name: 'Subscription of Star Hospital active' }).matches(':disabled')).toBe(true)
})

test('a viewer sees the list but can change nothing', async () => {
  open('/subscriptions', {}, viewer)
  expect((await screen.findByRole('switch', { name: 'Subscription of Sun Hospital active' })).matches(':disabled')).toBe(true)
  expect(screen.queryByRole('button', { name: 'Send reminder' })).toBeNull()
})

test('reminder: sent, then refused within the hour', async () => {
  open('/subscriptions', { 'POST /tenants/a/subscription/remind': [{ status: 204 }, fail(429, 'reminded_lately', 'A reminder went to this hospital in the last hour.')] })
  const sunRow = await screen.findByRole('row', { name: /Sun Hospital/ })
  await userEvent.click(within(sunRow).getByRole('button', { name: 'Send reminder' }))
  await screen.findByText('Reminder sent')
  await userEvent.click(within(sunRow).getByRole('button', { name: 'Send reminder' }))
  await screen.findByText('A reminder went to this hospital in the last hour.')
})

test('a hospital’s billing tab: invoices, history, a refusal to issue says why', async () => {
  const s = open('/tenants/a/billing', {
    'GET /tenants/a/subscription': { body: { ...one.body, invoices: [{ ...invoice, status: 'paid', paidPaise: 11798800 }] } },
    'POST /tenants/a/invoices': fail(409, 'settings_missing', 'Fill in Settings → Invoicing first.'),
    'GET /tenants/a/invoices/i1/pdf': { body: { url: 'https://files.example/x.pdf' } },
  })
  await screen.findByText('HMS/26-27/00042')
  screen.getByText('Paid')
  screen.getByText('Renewal invoice issued')
  await click('Issue invoice now')
  await screen.findByText('Fill in Settings → Invoicing first.')
  const tab = { opener: {}, location: { href: '' }, close: vi.fn() }
  vi.spyOn(window, 'open').mockReturnValue(tab as unknown as Window)
  await click('Download invoice HMS/26-27/00042')
  await waitFor(() => expect(tab.location.href).toBe('https://files.example/x.pdf'))
  expect(tab.opener).toBeNull()
  expect(s.count('GET /tenants/a/invoices/i1/pdf')).toBe(1)
})

test('a hospital without a plan has no subscription yet', async () => {
  open('/tenants/a/billing', { 'GET /tenants/a/subscription': fail(404, 'no_subscription', 'x') })
  await screen.findByText('No subscription yet')
})

test('settings: empty at first, saved once, errors on their fields', async () => {
  let done: (r: Reply) => void = () => {}
  const s = open('/settings', {
    'GET /settings/invoicing': { body: { settings: null, states, makerChecker: { wanted: true, works: false, eligible: 1 }, approvalAbovePaise: 5000000 } },
    'PUT /settings/invoicing': [fail(422, 'invalid_input', 'Fix', { gstin: 'This GSTIN is registered in another state.' }), () => new Promise<Reply>((r) => { done = r })],
  })
  await screen.findByText(/No invoice can be issued until this is filled in/)
  await userEvent.type(screen.getByLabelText(/Legal name/), 'HMS Cloud Pvt Ltd')
  await userEvent.type(screen.getByLabelText(/GSTIN/), '29AAACH1234M1Z5')
  await userEvent.selectOptions(screen.getByLabelText(/State/), 'West Bengal')
  await userEvent.type(screen.getByLabelText(/Registered address/), '12 Camac Street')
  await userEvent.clear(screen.getByLabelText(/Invoice prefix/))
  await userEvent.type(screen.getByLabelText(/Invoice prefix/), 'abc')
  screen.getByText(/ABC\/\d{2}-\d{2}\/00001/)
  await click('Save')
  await screen.findByText('This GSTIN is registered in another state.')
  await click('Save')
  await click('Save')
  done({ body: { settings: { ...saved, invoicePrefix: 'ABC' } } })
  await screen.findByText('New invoices use these details.')
  expect(s.count('PUT /settings/invoicing')).toBe(2)
  expect(last(s, 'PUT /settings/invoicing')).toEqual({ legalName: 'HMS Cloud Pvt Ltd', gstin: '29AAACH1234M1Z5', state: 'West Bengal', address: '12 Camac Street', email: '', invoicePrefix: 'abc' })
})

test('settings: only an Owner may change them', async () => {
  open('/settings', {}, finance)
  expect((await screen.findByLabelText(/Legal name/)).matches(':disabled')).toBe(true)
  screen.getByText('Only an Owner can change this.')
  expect(screen.queryByRole('button', { name: 'Save' })).toBeNull()
})

test('the menu shows Subscriptions and Settings', async () => {
  open('/subscriptions')
  const nav = await screen.findByRole('navigation', { name: 'Main' })
  within(nav).getByRole('link', { name: 'Subscriptions' })
  within(nav).getByRole('link', { name: 'Settings' })
})
