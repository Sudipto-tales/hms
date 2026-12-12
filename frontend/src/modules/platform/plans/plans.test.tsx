import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { fail, server } from '../../../test/server.ts'
import ConsoleApp from '../ConsoleApp.tsx'
import type { CatalogueModule, Plan, TenantModule, TenantPlan, Version } from './plans.ts'

const me = (...permissions: string[]) => ({ user: { id: 'u1', name: 'Test Owner', email: 'o@example.com', role: 'owner' }, permissions })
const owner = me('console:view', 'tenant:manage', 'plan:manage', 'module:view', 'module:pause')
const sun = { id: 't1', slug: 'sun', name: 'Sun Hospital', category: 'hospital' as const }

const module = (key: string, name: string, over: Partial<CatalogueModule> = {}): CatalogueModule =>
  ({ key, name, group: 'Clinical', core: false, built: false, needs: [], offers: { hospital: 'included', clinic: 'addon', shop: 'no' }, pauses: [], ...over })
const catalogue = [
  module('core', 'Dashboard', { core: true, group: 'Core' }),
  module('patients', 'Patients'),
  module('lab', 'Laboratory', { needs: ['patients'] }),
  module('labnet', 'Lab network', { needs: ['lab'] }),
  module('khata', 'Khata', { offers: { hospital: 'no', clinic: 'no', shop: 'addon' } }),
]
const version = (over: Partial<Version> = {}): Version =>
  ({ version: 1, rev: 1, priceMonth: 699900, priceYear: 6999000, limits: { branches: 2, users: 75, storageGb: null }, modules: ['patients'], publishedAt: '2026-12-11T10:00:00Z', ...over })
const plan = (over: Partial<Plan> = {}): Plan => ({ id: 'p1', category: 'hospital', name: 'Standard', popular: false, retired: false, hospitals: 3, current: version(), draft: null, ...over })
const pro = plan({ id: 'p2', name: 'Pro', popular: true, current: version({ version: 2, priceMonth: 999900, modules: ['patients', 'lab'] }) })
const drafted = plan({ draft: version({ version: 2, rev: 4, priceMonth: 799900, modules: ['lab'], publishedAt: null }) })

const tenantModule = (key: string, name: string, over: Partial<TenantModule> = {}): TenantModule => {
  const { pauses: _, ...m } = module(key, name)
  return { ...m, offer: 'included', inPlan: true, on: true, paused: false, override: null, ...over }
}
const tenantPlan: TenantPlan = { id: 'p1', name: 'Standard', version: 1, latest: 1, priceMonth: 699900, priceYear: 6999000, limits: { branches: 2, users: 75, storageGb: 100 } }
const tenantView = (over: object = {}) => ({ body: { tenant: sun, plan: tenantPlan, modules: [
  tenantModule('core', 'Dashboard', { core: true }),
  tenantModule('lab', 'Laboratory'),
  tenantModule('radiology', 'Radiology', { inPlan: false, on: false }),
  tenantModule('khata', 'Khata', { offer: 'no', inPlan: false, on: false }),
], ...over } })

function open(path: string, routes: Parameters<typeof server>[1] = {}, who: unknown = owner, plans = [plan(), pro]) {
  window.history.replaceState(null, '', path)
  const s = server('/api/v1/platform', {
    'GET /auth/me': { body: who },
    'GET /plans': { body: { categories: [{ code: 'hospital', name: 'Hospital' }], plans } },
    'GET /modules': { body: { modules: catalogue } },
    'GET /modules/hospitals': { body: { hospitals: [sun] } },
    'GET /tenants/t1/modules': tenantView(),
    'GET /tenants/t1': { body: { tenant: { ...sun, status: 'setup', slugFixed: false, createdAt: '2026-12-11T10:00:00Z', lastChange: null, city: '', state: '', gstin: '', address: '', branches: 1, history: [] } } },
    ...routes,
  })
  render(<ConsoleApp />)
  return s
}
const click = async (name: string | RegExp) => userEvent.click(await screen.findByRole('button', { name }))
const fill = async (label: string | RegExp, text: string) => {
  const el = await screen.findByLabelText(label)
  await userEvent.clear(el)
  if (text) await userEvent.type(el, text)
}
const field = (label: string | RegExp) => screen.getByLabelText<HTMLInputElement>(label)
const card = async (name: string) => within(await screen.findByRole('article', { name }))
const closed = () => waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
const body = (s: ReturnType<typeof server>, route: string) => s.calls.find((c) => c.route === route)?.body

beforeEach(() => { vi.spyOn(window, 'scrollTo').mockImplementation(() => {}) })
afterEach(() => { vi.unstubAllGlobals() })

test('plans: price, limits and modules of each', async () => {
  open('/plans')
  const std = await card('Standard')
  std.getByText('₹6,999')
  std.getByText('v1 · 3 tenant(s)')
  std.getByText('75 staff logins')
  std.getByText('Unlimited storage')
  std.getByText('Patients')
  expect(std.queryByText('Laboratory')).toBeNull()
  ;(await card('Pro')).getByText('Most popular')
  within(screen.getByRole('table')).getByText('Laboratory')
})

test('a viewer changes nothing', async () => {
  open('/plans', {}, me('console:view', 'module:view'))
  await card('Standard')
  for (const name of [/Add plan/, /Edit/, /Pause/, /More actions/]) expect(screen.queryByRole('button', { name })).toBeNull()
})

test('a Developer gets the kill switch but no plans', async () => {
  const s = open('/plans', {}, me('module:view', 'module:pause'))
  await screen.findByRole('button', { name: 'Pause: Laboratory' })
  expect(s.count('GET /plans')).toBe(0)
  expect(screen.queryByRole('article')).toBeNull()
})

test('without module:view: no menu entry and no page', async () => {
  const s = open('/plans', {}, me('console:view'))
  await screen.findByText('No access')
  expect(screen.queryByRole('link', { name: 'Plans & Modules' })).toBeNull()
  expect(s.count('GET /modules')).toBe(0)
})

test('loading fails, then works', async () => {
  open('/plans', { 'GET /plans': [fail(500, 'server_error'), { body: { categories: [{ code: 'hospital', name: 'Hospital' }], plans: [plan()] } }] })
  await screen.findByText('This could not be loaded.')
  await click('Try again')
  await card('Standard')
})

test('add a plan: rupees become paise, blank limits mean unlimited, saved once', async () => {
  let done = () => {}
  const s = open('/plans', { 'POST /plans': () => new Promise((r) => { done = () => r({ status: 204 }) }) })
  await click('Add plan')
  expect(screen.queryByLabelText('Khata')).toBeNull() // not offered to hospitals
  expect(screen.queryByLabelText('Dashboard')).toBeNull() // core
  await fill(/Plan name/, '  Mini ')
  await fill(/per month/, '4999')
  await fill(/per year/, '49990')
  await fill('Branches', '1')
  await userEvent.click(field('Patients'))
  await click('Save draft')
  expect(screen.getByRole<HTMLButtonElement>('button', { name: 'Save draft' }).disabled).toBe(true)
  await userEvent.keyboard('{Enter}')
  done()
  await closed()
  expect(s.count('POST /plans')).toBe(1)
  expect(body(s, 'POST /plans')).toEqual({ category: 'hospital', name: 'Mini', priceMonth: 499900, priceYear: 4999000, branches: 1, users: null, storageGb: null, modules: ['patients'] })
  await waitFor(() => expect(s.count('GET /plans')).toBe(2))
})

test('add a plan: bad input never reaches the server', async () => {
  const s = open('/plans')
  await click('Add plan')
  await click('Save draft')
  expect(screen.getAllByText('This is required.')).toHaveLength(3)
  screen.getByText('Choose at least one module.')
  for (const bad of ['0', '-5', '49.50', 'abc', '1e3']) {
    await fill(/per month/, bad)
    await fill('Branches', bad)
    await click('Save draft')
    expect(field(/per month/).getAttribute('aria-invalid')).toBe('true')
    expect(field('Branches').getAttribute('aria-invalid')).toBe('true')
  }
  expect(s.count('POST /plans')).toBe(0)
})

test('add a plan: refusals show under their field and what was typed stays', async () => {
  open('/plans', { 'POST /plans': [fail(422, 'invalid_input', 'x', { name: 'Another plan already has this name.' }), fail(422, 'invalid_input', 'x', { modules: 'Billing needs Patients, which is off.' })] })
  await click('Add plan')
  await fill(/Plan name/, 'Pro')
  await userEvent.click(field(/Custom price/))
  await userEvent.click(field('Laboratory'))
  await click('Save draft')
  await screen.findByText('Another plan already has this name.')
  expect(field(/Plan name/).value).toBe('Pro')
  await click('Save draft')
  await screen.findByText('Billing needs Patients, which is off.')
  expect(field('Laboratory').checked).toBe(true)
})

test('edit: starts from the published version and saves a draft', async () => {
  const s = open('/plans', { 'PUT /plans/p1/draft': { status: 204 } })
  await userEvent.click((await card('Standard')).getByRole('button', { name: 'Edit (new version)' }))
  expect(field(/per month/).value).toBe('6999')
  expect(field('Storage (GB)').value).toBe('')
  expect(field('Patients').checked).toBe(true)
  await fill(/per month/, '7999')
  await userEvent.click(field('Laboratory'))
  await click('Save draft')
  await closed()
  expect(body(s, 'PUT /plans/p1/draft')).toEqual({ priceMonth: 799900, priceYear: 6999000, branches: 2, users: 75, storageGb: null, modules: ['patients', 'lab'] })
})

test('edit: a custom price sends no prices', async () => {
  const s = open('/plans', { 'PUT /plans/p1/draft': { status: 204 } })
  await userEvent.click((await card('Standard')).getByRole('button', { name: 'Edit (new version)' }))
  await userEvent.click(field(/Custom price/))
  await click('Save draft')
  await closed()
  expect(body(s, 'PUT /plans/p1/draft')).toMatchObject({ priceMonth: null, priceYear: null })
})

test('publish: shows what changes, asks for the password, sends the save that was seen', async () => {
  const s = open('/plans', { 'POST /plans/p1/publish': [fail(403, 'reauth_required'), { status: 204 }], 'POST /auth/reauth': { status: 204 } }, owner, [drafted])
  const c = await card('Standard')
  c.getByText('Draft v2')
  await userEvent.click(c.getByRole('button', { name: 'Publish v2' }))
  const dialog = within(screen.getByRole('dialog'))
  dialog.getByText('₹7,999')
  dialog.getByText('Laboratory')
  dialog.getByText('Patients')
  await userEvent.click(dialog.getByRole('button', { name: 'Publish' }))
  await fill('Password', 'pw')
  await fill('Code', '123456')
  await click('Confirm')
  await closed()
  expect(s.count('POST /plans/p1/publish')).toBe(2)
  expect(body(s, 'POST /plans/p1/publish')).toEqual({ rev: 4 })
})

test('publish: someone saved it again meanwhile', async () => {
  const s = open('/plans', { 'POST /plans/p1/publish': fail(409, 'already_done', 'Someone already changed this. Please reload the page.') }, owner, [drafted])
  await click('Publish v2')
  await click('Publish')
  await screen.findByText(/Someone already changed this/)
  await waitFor(() => expect(s.count('GET /plans')).toBe(2))
})

test('discard a draft; rename and retire a plan', async () => {
  const s = open('/plans', { 'DELETE /plans/p1/draft': { status: 204 }, 'PATCH /plans/p1': [fail(422, 'invalid_input', 'x', { name: 'Another plan already has this name.' }), { status: 204 }] }, owner, [drafted])
  await click('More actions: Standard')
  await userEvent.click(screen.getByRole('menuitem', { name: 'Discard draft' }))
  await click('Discard')
  await closed()
  expect(s.count('DELETE /plans/p1/draft')).toBe(1)
  await click('More actions: Standard')
  await userEvent.click(screen.getByRole('menuitem', { name: 'Name & settings' }))
  await fill(/Plan name/, '')
  await click('Save')
  screen.getByText('This is required.')
  await fill(/Plan name/, 'Old')
  await userEvent.click(field(/Retired/))
  await click('Save')
  await screen.findByText('Another plan already has this name.')
  await click('Save')
  await closed()
  expect(body(s, 'PATCH /plans/p1')).toEqual({ name: 'Old', popular: false, retired: true })
})

test('pause: for whom and why are needed, and it says what else stops', async () => {
  const s = open('/plans', { 'POST /modules/patients/pause': { status: 204 } })
  await screen.findByRole('table')
  expect(screen.queryByRole('button', { name: 'Pause: Dashboard' })).toBeNull() // sign-in and settings
  await click('Pause: Patients')
  screen.getByText(/Laboratory, Lab network/)
  await click('Pause')
  screen.getByText('Choose for whom.')
  screen.getByText('This is required.')
  await userEvent.selectOptions(field(/For whom/), 'hospital')
  await fill(/Reason/, ' wrong results ')
  await click('Pause')
  screen.getByText('Choose a hospital.')
  expect(s.count('POST /modules/patients/pause')).toBe(0)
  await userEvent.selectOptions(field(/^Hospital/), 't1')
  await click('Pause')
  await closed()
  expect(body(s, 'POST /modules/patients/pause')).toEqual({ scope: 'hospital', tenantId: 't1', reason: 'wrong results' })
})

test('pause: changing back to everyone forgets the hospital', async () => {
  const s = open('/plans', { 'POST /modules/lab/pause': { status: 204 } })
  await click('Pause: Laboratory')
  await userEvent.selectOptions(field(/For whom/), 'hospital')
  await userEvent.selectOptions(await screen.findByLabelText(/^Hospital/), 't1')
  await userEvent.selectOptions(field(/For whom/), 'everyone')
  await fill(/Reason/, 'bug')
  await click('Pause')
  await closed()
  expect(body(s, 'POST /modules/lab/pause')).toEqual({ scope: 'everyone', tenantId: '', reason: 'bug' })
})

test('resume', async () => {
  const pauses = [{ hospital: null, reason: 'bug', by: 'Ravi K.', at: '2026-12-11T10:00:00Z' }, { hospital: sun, reason: 'slow', by: 'Ravi K.', at: '2026-12-11T10:00:00Z' }]
  const s = open('/plans', { 'GET /modules': { body: { modules: [module('lab', 'Laboratory', { pauses })] } }, 'POST /modules/lab/resume': { status: 204 } })
  await screen.findByText('Paused: Everyone')
  await click('Resume: Laboratory, Sun Hospital')
  screen.getByText('Paused by Ravi K.: slow')
  await click('Resume')
  screen.getByText('This is required.')
  await fill(/What was fixed/, 'faster now')
  await click('Resume')
  await closed()
  expect(body(s, 'POST /modules/lab/resume')).toEqual({ scope: 'hospital', tenantId: 't1', reason: 'faster now' })
})

test('a hospital: plan, limits, and only what its category offers', async () => {
  open('/tenants/t1/modules', { 'GET /tenants/t1/modules': tenantView({ plan: { ...tenantPlan, latest: 2 } }) })
  await screen.findByRole('heading', { name: 'Sun Hospital' })
  await screen.findByText('₹6,999/mo')
  screen.getByText(/v2 of this plan is out/)
  expect(screen.queryByText('Khata')).toBeNull()
  const s = (name: string) => screen.getByRole<HTMLButtonElement>('switch', { name })
  expect(s('Dashboard').disabled).toBe(true)
  expect(s('Laboratory').getAttribute('aria-checked')).toBe('true')
  expect(s('Radiology').getAttribute('aria-checked')).toBe('false')
})

test('a hospital: switch an extra on, billed unless unticked', async () => {
  const s = open('/tenants/t1/modules', { 'PUT /tenants/t1/modules/radiology': { status: 204 } })
  await userEvent.click(await screen.findByRole('switch', { name: 'Radiology' }))
  await click('Turn on')
  screen.getByText('This is required.')
  await fill(/Reason/, 'beta')
  expect(field(/Bill it/).checked).toBe(true)
  await userEvent.click(field(/Bill it/))
  await click('Turn on')
  await closed()
  expect(s.count('PUT /tenants/t1/modules/radiology')).toBe(1)
  expect(body(s, 'PUT /tenants/t1/modules/radiology')).toEqual({ enabled: true, billed: false, reason: 'beta' })
  await waitFor(() => expect(s.count('GET /tenants/t1/modules')).toBe(2))
})

test('a hospital: switching off is never billed, and a refusal says why', async () => {
  const s = open('/tenants/t1/modules', { 'PUT /tenants/t1/modules/lab': fail(422, 'invalid_input', 'x', { enabled: 'Lab network needs Laboratory, which is off.' }) })
  await userEvent.click(await screen.findByRole('switch', { name: 'Laboratory' }))
  expect(screen.queryByLabelText(/Bill it/)).toBeNull()
  await fill(/Reason/, 'not needed')
  await click('Turn off')
  await screen.findByText('Lab network needs Laboratory, which is off.')
  expect(field(/Reason/).value).toBe('not needed')
  expect(body(s, 'PUT /tenants/t1/modules/lab')).toEqual({ enabled: false, billed: false, reason: 'not needed' })
})

test('a hospital: change plan', async () => {
  const s = open('/tenants/t1/modules', { 'POST /tenants/t1/plan': [fail(422, 'invalid_input', 'x', { planId: 'Nursing needs IPD, which is off.' }), { status: 204 }],
    'GET /tenants/t1/plan-change?planId=p2&cycle=yearly': { body: upgradeQuote } }, owner,
    [plan(), pro, plan({ id: 'p3', name: 'Gone', retired: true }), plan({ id: 'p4', name: 'Unfinished', current: null, draft: version() })])
  await click('Change plan')
  const radios = await screen.findAllByRole<HTMLInputElement>('radio')
  expect(radios.map((r) => [r.value, r.disabled])).toEqual([['p1', true], ['p2', false]]) // p1 is what it has
  await click('Apply')
  screen.getByText('Choose a plan.')
  expect(s.count('POST /tenants/t1/plan')).toBe(0)
  await userEvent.click(radios[1]!)
  await screen.findByText('Difference for 100 of 365 days') // the server's quote, before anything is confirmed
  screen.getByText('₹9,684')
  await click('Apply')
  await screen.findByText('Nursing needs IPD, which is off.')
  await click('Apply')
  await closed()
  expect(body(s, 'POST /tenants/t1/plan')).toEqual({ planId: 'p2', cycle: 'yearly' })
})

const upgradeQuote = { kind: 'upgrade', from: { name: 'Hospital Standard', version: 1, cycle: 'yearly', pricePaise: 6999000 }, to: { name: 'Hospital Pro', version: 1, cycle: 'yearly', pricePaise: 9999000 },
  days: 100, periodDays: 365, taxablePaise: 821918, taxPaise: 146482, totalPaise: 968400 }

test('a hospital: an upgrade waits for its invoice; a downgrade for the renewal', async () => {
  const s = open('/tenants/t1/modules', {
    'GET /tenants/t1/plan-change?planId=p2&cycle=yearly': { body: upgradeQuote },
    'GET /tenants/t1/plan-change?planId=p2&cycle=monthly': { body: { ...upgradeQuote, kind: 'renewal', appliesAt: '2027-03-22T10:00:00Z', taxablePaise: 0, taxPaise: 0, totalPaise: 0 } },
    'POST /tenants/t1/plan': [{ status: 202, body: { ...upgradeQuote, applied: false, invoiceId: 'i9' } }, { status: 202, body: { ...upgradeQuote, kind: 'renewal', appliesAt: '2027-03-22T10:00:00Z', applied: false } }],
  }, owner, [plan(), pro])
  await click('Change plan')
  await userEvent.click((await screen.findAllByRole('radio'))[1]!)
  await screen.findByText('Charged today')
  await click('Apply')
  await screen.findByText('Upgrade invoice issued')
  await click('Change plan')
  await userEvent.click((await screen.findAllByRole('radio'))[1]!)
  await userEvent.selectOptions(screen.getByLabelText('Billing cycle'), 'monthly')
  await screen.findByText(/It starts at renewal on 22 Mar 2027/)
  await click('Apply')
  await screen.findByText('Plan change scheduled')
  expect(s.calls.filter((c) => c.route === 'POST /tenants/t1/plan').at(-1)?.body).toEqual({ planId: 'p2', cycle: 'monthly' })
})

test('a hospital: no plan yet; and someone who may only look', async () => {
  open('/tenants/t1/modules', { 'GET /tenants/t1/modules': tenantView({ plan: null }) }, me('console:view'))
  await screen.findByText('No plan yet')
  expect(screen.queryByRole('button', { name: 'Choose plan' })).toBeNull()
  expect(screen.queryByRole('switch', { name: 'Laboratory' })).toBeNull()
})

test('a hospital that does not exist', async () => {
  open('/tenants/t1/modules', { 'GET /tenants/t1/modules': fail(404, 'not_found') })
  await screen.findByText('This could not be loaded.')
})
