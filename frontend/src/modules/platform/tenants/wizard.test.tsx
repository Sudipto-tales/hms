import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, expect, test, vi } from 'vitest'
import { fail, server } from '../../../test/server.ts'
import ConsoleApp from '../ConsoleApp.tsx'

const me = (...permissions: string[]) => ({ user: { id: 'u1', name: 'Test Owner', email: 'o@example.com', role: 'owner' }, permissions })
const owner = me('console:view', 'tenant:manage')
const version = { version: 1, rev: 1, priceMonth: 1499900, priceYear: 14999000, limits: { branches: 2, users: 75, storageGb: 100 }, modules: ['patients'], publishedAt: '2026-12-11T10:00:00Z' }
const plans = [
  { id: 'p1', category: 'hospital', name: 'Hospital Pro', popular: true, retired: false, hospitals: 0, current: version, draft: null },
  { id: 'p2', category: 'hospital', name: 'Old', popular: false, retired: true, hospitals: 0, current: version, draft: null },
  { id: 'p3', category: 'clinic', name: 'Clinic', popular: false, retired: false, hospitals: 0, current: version, draft: null },
]
const offers = { hospital: 'included', clinic: 'no', shop: 'no' }
const mod = (key: string, name: string, core = false) => ({ key, name, group: 'clinical', core, needs: [], offers, pauses: [] })
const catalogue = [mod('core', 'Dashboard', true), mod('patients', 'Patients'), mod('lab', 'Laboratory')]
const created = { status: 201, body: { tenant: { id: 'n1', slug: 'star', name: 'Star Hospital' } } }
const details = { body: { tenant: { id: 'n1', slug: 'star', name: 'Star Hospital', category: 'hospital', status: 'provisioning', slugFixed: false, createdAt: '2026-12-12T10:00:00Z', lastChange: null, city: 'Kolkata', state: 'West Bengal', gstin: '', address: '', branches: 0, history: [], theme: null } } }
const steps = (done: number, status = 'running', error = '') => ({ body: { status, error, steps: ['departments', 'plan', 'theme', 'admin', 'open'].map((key, i) => ({ key, done: i < done })) } })

function open(routes: Parameters<typeof server>[1] = {}, who: unknown = owner) {
  window.history.replaceState(null, '', '/tenants/new')
  const s = server('/api/v1/platform', {
    'GET /auth/me': { body: who }, 'GET /plans': { body: { categories: [], plans } }, 'GET /modules': { body: { modules: catalogue } },
    'POST /tenants/check': { status: 204 }, 'GET /tenants': { body: { tenants: [] } }, 'GET /tenants/n1': details, 'GET /tenants/n1/provisioning': steps(5, 'done'),
    'GET /tenants/n1/users': { body: { status: { invited: 1, active: 0, disabled: 0 }, roles: [] } }, 'GET /tenants/n1/modules': { body: { tenant: { id: 'n1', slug: 'star', name: 'Star Hospital', category: 'hospital' }, plan: null, modules: [] } },
    ...routes,
  })
  render(<ConsoleApp />)
  return s
}
const click = async (name: string | RegExp) => userEvent.click(await screen.findByRole('button', { name }))
const type = async (label: string | RegExp, text: string) => userEvent.type(await screen.findByLabelText(label), text)
const next = () => click('Continue')
const bodies = (s: ReturnType<typeof server>, route: string) => s.calls.filter((c) => c.route === route).map((c) => c.body).filter((b) => (b as { step?: string }).step !== 'slug')
const step = () => screen.getByRole('listitem', { current: 'step' }).textContent

async function basics() {
  await next()
  await type(/Hospital name/, 'Star Hospital')
  await type(/^City/, 'Kolkata')
  await userEvent.selectOptions(screen.getByLabelText(/^State/), 'West Bengal')
  await next()
}
async function toReview() {
  await basics()
  await click(/Hospital Pro/)
  await next()
  await next()
  await next()
  await type(/Full name/, 'Dr. Anita Sen')
  await type(/Mobile/, '98300 12345')
  await type(/Email/, 'anita@star.com')
  await next()
  await screen.findByRole('button', { name: 'Create tenant' })
}

beforeEach(() => { vi.spyOn(window, 'scrollTo').mockImplementation(() => {}) })

test('every step is checked by the server before going on, and only hospital plans on sale are offered', async () => {
  const s = open()
  await screen.findByText('Step 1 of 7')
  expect(screen.getByRole<HTMLButtonElement>('button', { name: /Clinic/ }).disabled).toBe(true)
  await basics()
  expect(bodies(s, 'POST /tenants/check')[0]).toMatchObject({ step: 'basics', name: 'Star Hospital', slug: 'star', displayName: 'Star Hospital', city: 'Kolkata' })
  expect(step()).toContain('Plan')
  expect(screen.queryByText('Old')).toBeNull()
  expect(screen.queryByText('Clinic', { selector: 'p' })).toBeNull()
  await next()
  screen.getByText('Choose a plan.')
  expect(bodies(s, 'POST /tenants/check')).toHaveLength(1)
})

test('a bad field sends you back to it, with what was typed kept', async () => {
  open({ 'POST /tenants/check': fail(422, 'invalid_input', 'x', { slug: 'Another hospital already uses this address.' }) })
  await basics()
  await screen.findAllByText('Another hospital already uses this address.')
  expect(step()).toContain('Basics')
  expect(screen.getByLabelText<HTMLInputElement>(/Subdomain/).value).toBe('star')
  expect(screen.getByLabelText<HTMLInputElement>(/Hospital name/).value).toBe('Star Hospital')
})

test('a theme with unreadable white text cannot go on', async () => {
  const s = open()
  await basics()
  await click(/Hospital Pro/)
  await next()
  await next()
  const color = screen.getAllByDisplayValue('#0f766e')[0]
  // A colour input accepts only a full colour, so it is set as the picker would.
  await userEvent.click(color)
  Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(color, '#fde68a')
  color.dispatchEvent(new Event('input', { bubbles: true }))
  await screen.findByText(/too light/)
  await next()
  expect(step()).toContain('Theme')
  expect(bodies(s, 'POST /tenants/check').map((b) => (b as { step: string }).step)).toEqual(['basics', 'plan', 'modules'])
})

test('pictures: wrong type and too large are refused before upload', async () => {
  open()
  await basics()
  await click(/Hospital Pro/)
  await next()
  await next()
  const input = screen.getByLabelText('Upload logo')
  await userEvent.upload(input, new File(['<svg/>'], 'x.svg', { type: 'image/svg+xml' }), { applyAccept: false })
  screen.getByText('Choose a PNG or JPEG picture.')
  await userEvent.upload(input, new File([new Uint8Array(1024 * 1024 + 1)], 'x.png', { type: 'image/png' }))
  screen.getByText('This picture is too large: at most 1024 KB.')
})

test('creates once, uploads the chosen logo, then shows the setup to the end', async () => {
  let done = () => {}
  const URL_ = vi.spyOn(URL, 'createObjectURL').mockReturnValue('blob:logo')
  const s = open({
    'POST /tenants': () => new Promise((r) => { done = () => r(created) }), 'PUT /tenants/n1/theme/logo': { body: {} },
    'GET /tenants/n1/provisioning': [steps(2), steps(5, 'done')],
  })
  await basics()
  await click(/Hospital Pro/)
  await userEvent.selectOptions(screen.getByLabelText('Free trial'), '30')
  await next()
  await userEvent.click(await screen.findByRole('switch', { name: 'Laboratory' }))
  await next()
  const logo = new File([new Uint8Array([137, 80])], 'logo.png', { type: 'image/png' })
  await userEvent.upload(screen.getByLabelText('Upload logo'), logo)
  await next()
  await type(/Full name/, 'Dr. Anita Sen')
  await type(/Mobile/, '98300 12345')
  await type(/Email/, 'anita@star.com')
  await next()
  screen.getByText('Start a 30-day trial')
  await click('Create tenant')
  expect(screen.getByRole<HTMLButtonElement>('button', { name: 'Create tenant' }).disabled).toBe(true)
  await userEvent.keyboard('{Enter}')
  done()
  await screen.findByText('Setting up the hospital')
  expect(s.count('POST /tenants')).toBe(1)
  expect(bodies(s, 'POST /tenants')[0]).toEqual({
    name: 'Star Hospital', slug: 'star', city: 'Kolkata', state: 'West Bengal', gstin: '', address: '', planId: 'p1', cycle: 'yearly', trialDays: 30,
    modules: { lab: true }, displayName: 'Star Hospital', primary: '#0f766e', accent: '#f59e0b', adminName: 'Dr. Anita Sen', adminEmail: 'anita@star.com', adminPhone: '98300 12345',
  })
  expect(bodies(s, 'PUT /tenants/n1/theme/logo')[0]).toBe(logo)
  await waitFor(() => expect(screen.getAllByText('Done')).toHaveLength(5), { timeout: 5000 })
  expect(screen.queryByText('Setting up the hospital')).toBeTruthy()
  URL_.mockRestore()
})

test('a refusal at create goes back to the step with that field', async () => {
  open({ 'POST /tenants': fail(422, 'invalid_input', 'x', { adminEmail: 'Enter a valid email.' }) })
  await toReview()
  await click('Create tenant')
  await screen.findByText('Enter a valid email.')
  expect(step()).toContain('Tenant Admin')
})

test('a failed setup can be tried again', async () => {
  const s = open({ 'POST /tenants': created, 'GET /tenants/n1/provisioning': [steps(3, 'failed', 'The invite email could not be sent.'), steps(5, 'done')], 'POST /tenants/n1/provisioning/retry': { status: 204 } })
  await toReview()
  await click('Create tenant')
  await screen.findByText('The invite email could not be sent.')
  screen.getByText('The setup stopped')
  await click('Try again')
  await waitFor(() => expect(screen.getAllByText('Done')).toHaveLength(5), { timeout: 5000 })
  expect(s.count('POST /tenants/n1/provisioning/retry')).toBe(1)
})

test('without tenant:manage the wizard is closed', async () => {
  const s = open({}, me('console:view'))
  await screen.findByText('No access')
  expect(s.count('GET /plans')).toBe(0)
})

test('says while typing whether the address is free', async () => {
  const s = open({ 'POST /tenants/check': (b: { slug: string }) => (b.slug === 'sun' ? fail(422, 'invalid_input', 'x', { slug: 'Another hospital already uses this address.' }) : { status: 204 }) })
  await next()
  await type(/Hospital name/, 'Sun')
  await screen.findByText('Another hospital already uses this address.', {}, { timeout: 5000 })
  await type(/Subdomain/, 'rise')
  await screen.findByText('This address is free.', {}, { timeout: 5000 })
  expect(s.calls.filter((c) => c.route === 'POST /tenants/check').map((c) => c.body)).toEqual([{ step: 'slug', slug: 'sun' }, { step: 'slug', slug: 'sunrise' }])
})
