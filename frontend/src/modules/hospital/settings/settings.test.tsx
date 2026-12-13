import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { beforeEach, expect, test, vi } from 'vitest'
import { fail, server } from '../../../test/server.ts'
import HospitalApp from '../HospitalApp.tsx'
import type { Me } from '../session.ts'
import { bpToPercent } from './settings.ts'
import { ADMIN_PERMS } from '../../../test/fixtures.ts'

const me = (over: Partial<Me> = {}): Me => ({ user: { id: 'u1', name: 'Asha Rao', email: 'asha@sun.example', admin: true }, perms: ADMIN_PERMS, modules: {}, terms: '', trustedUntil: null, subscription: null, contact: null, ...over })
const profile = { profile: { legalName: 'Sun Hospitals Pvt Ltd', regNo: 'WB/1', phone: '033 2456 7890', email: 'desk@sun.in', address: '12 Park Street' }, name: 'Sun', slug: 'sun', gstin: '19AAACS1234F1Z5', state: 'West Bengal' }
const branches = { branches: [{ id: 'b1', name: 'Main', area: 'Park Street', main: true, active: true }, { id: 'b2', name: 'Salt Lake', area: 'Sector V', main: false, active: true }], limit: 2 }
const tax = { rules: [{ id: 't1', service: 'Consultation', code: '9993', exempt: true, rateBp: 0 }, { id: 't2', service: 'Medicines', code: '3004', exempt: false, rateBp: 500 }], invoicePrefix: 'INV-', rounding: 'rupee', fyStart: 4, reviewed: false }
const span = (opens: string, closes: string) => ({ opens, closes })
const hours = { hours: { opd: span('09:00', '19:00'), lab: span('07:00', '21:00'), pharmacy: span('09:00', '21:00') }, holidays: [{ id: 'h1', name: 'Holi', day: '2027-03-22' }], saved: false }

function open(path: string, routes: Record<string, any> = {}, who = me()) {
  window.history.replaceState(null, '', path)
  const s = server('/api/v1/app', {
    'GET /tenant': { body: { name: 'Sun Hospital', slug: 'sun', status: 'live' } }, 'GET /auth/me': { body: who },
    'GET /setup': { body: { steps: [] } }, ...routes,
  })
  render(<HospitalApp />)
  return s
}

beforeEach(() => { vi.spyOn(window, 'scrollTo').mockImplementation(() => {}) })

test('rates move between basis points and percent', () => {
  expect(bpToPercent(500)).toBe('5')
  expect(bpToPercent(25)).toBe('0.25')
  expect(bpToPercent(1800)).toBe('18')
})

test('the profile saves, and field errors land on their fields', async () => {
  const s = open('/settings', {
    'GET /settings/profile': { body: profile },
    'PUT /settings/profile': [fail(422, 'invalid_input', 'Please correct the marked fields.', { regNo: 'Use letters, digits, spaces and / . - only.' }), (b: any) => ({ body: { profile: b } })],
  })
  const reg = await screen.findByLabelText(/Clinical establishment reg. no./)
  expect(screen.getByLabelText('GSTIN')).toHaveProperty('readOnly', true)
  fireEvent.change(reg, { target: { value: 'WB#1' } })
  fireEvent.click(screen.getByRole('button', { name: 'Save profile' }))
  await screen.findByText('Use letters, digits, spaces and / . - only.')
  fireEvent.change(reg, { target: { value: 'WB/2' } })
  fireEvent.click(screen.getByRole('button', { name: 'Save profile' }))
  await screen.findByText('Profile saved')
  expect(s.calls.filter((c) => c.route === 'PUT /settings/profile')[1].body.regNo).toBe('WB/2')
})

test('a double click saves once', async () => {
  let release = () => {}
  const s = open('/settings', {
    'GET /settings/profile': { body: profile },
    'PUT /settings/profile': () => new Promise((done) => { release = () => done({ body: { profile: profile.profile } }) }),
  })
  const save = await screen.findByRole('button', { name: 'Save profile' })
  fireEvent.click(save)
  fireEvent.click(save)
  release()
  await screen.findByText('Profile saved')
  expect(s.count('PUT /settings/profile')).toBe(1)
})

test('branches: main is marked, the plan limit stops a third, editing the main one can’t close it', async () => {
  const s = open('/settings?tab=branches', { 'GET /settings/branches': { body: branches } })
  await screen.findByText('Salt Lake')
  screen.getByText('Main', { selector: 'span' })
  screen.getByText(/Your plan allows 2 branches/)
  fireEvent.click(screen.getByRole('button', { name: 'Add branch' }))
  await screen.findByText('Plan limit')
  expect(screen.queryByRole('dialog')).toBeNull()
  fireEvent.click(screen.getAllByRole('button', { name: 'Edit' })[0])
  const dialog = await screen.findByRole('dialog')
  expect(within(dialog).getByRole('switch', { name: 'Open' })).toHaveProperty('disabled', true)
  expect(s.count('POST /settings/branches')).toBe(0)
})

test('adding a branch checks the fields first, then sends', async () => {
  const s = open('/settings?tab=branches', {
    'GET /settings/branches': { body: { ...branches, branches: [branches.branches[0]] } },
    'POST /settings/branches': { status: 201, body: { branch: { id: 'b3' } } },
  })
  fireEvent.click(await screen.findByRole('button', { name: 'Add branch' }))
  const dialog = await screen.findByRole('dialog')
  fireEvent.click(within(dialog).getByRole('button', { name: 'Add branch' }))
  expect(within(dialog).getAllByText('This is required.')).toHaveLength(2)
  fireEvent.change(within(dialog).getByLabelText(/Branch name/), { target: { value: 'Howrah' } })
  fireEvent.change(within(dialog).getByLabelText(/Area/), { target: { value: 'Shibpur' } })
  fireEvent.click(within(dialog).getByRole('button', { name: 'Add branch' }))
  await screen.findByText('Branch added')
  expect(s.calls.find((c) => c.route === 'POST /settings/branches')?.body).toEqual({ name: 'Howrah', area: 'Shibpur' })
})

test('tax: defaults carry a warning, rates go as typed, an exempt line sends no rate, errors show per row', async () => {
  const s = open('/settings?tab=billing', {
    'GET /settings/tax': { body: tax },
    'PUT /settings/tax': [fail(422, 'invalid_input', 'x', { 'rules.1.rate': 'Enter a rate from 0 to 40%, like 5 or 0.25.' }), (b: any) => ({ body: { ...tax, ...b, reviewed: true, rules: tax.rules } })],
  })
  await screen.findByText(/Check them with your accountant/)
  const rate = screen.getByLabelText('Rate: Medicines')
  expect(rate).toHaveProperty('value', '5')
  fireEvent.change(rate, { target: { value: '41' } })
  fireEvent.click(screen.getByRole('button', { name: 'Save tax & billing' }))
  await screen.findByText('Enter a rate from 0 to 40%, like 5 or 0.25.')
  fireEvent.change(rate, { target: { value: '12' } })
  fireEvent.click(screen.getByRole('button', { name: 'Save tax & billing' }))
  await screen.findByText('Tax & billing saved')
  const sent = s.calls.filter((c) => c.route === 'PUT /settings/tax')[1].body
  expect(sent.rules).toEqual([{ id: 't1', service: 'Consultation', code: '9993', exempt: true, rate: '' }, { id: 't2', service: 'Medicines', code: '3004', exempt: false, rate: '12' }])
  expect(sent.fyStart).toBe(4)
})

test('hours: closing before opening is caught here; holidays add and remove', async () => {
  const s = open('/settings?tab=hours', {
    'GET /settings/branches': { body: branches },
    'GET /settings/hours/b1': { body: hours },
    'PUT /settings/hours/b1': { body: {} },
    'DELETE /settings/holidays/h1': { status: 204 },
  })
  const closes = await screen.findByLabelText('Lab closes')
  fireEvent.change(closes, { target: { value: '06:00' } })
  fireEvent.click(screen.getByRole('button', { name: 'Save hours' }))
  await screen.findByText('Closing must be after opening.')
  expect(s.count('PUT /settings/hours/b1')).toBe(0)
  fireEvent.change(closes, { target: { value: '22:00' } })
  fireEvent.click(screen.getByRole('button', { name: 'Save hours' }))
  await screen.findByText('Hours saved')
  expect(s.calls.find((c) => c.route === 'PUT /settings/hours/b1')?.body.hours.lab).toEqual(span('07:00', '22:00'))
  fireEvent.click(screen.getByRole('button', { name: 'Remove Holi' }))
  await screen.findByText('Holiday removed')
  screen.getByLabelText('Branch')
})

test('security: idle range checked here, support never explained, a support session can’t save', async () => {
  const s = open('/settings?tab=security', {
    'GET /settings/security': { body: { idleMinutes: 30, staffSecondCheck: false, supportAccess: 'approval', passwordDays: 90 } },
    'PUT /settings/security': (b: any) => ({ body: b }),
  })
  const idle = await screen.findByLabelText('Auto sign-out after (min)')
  fireEvent.change(idle, { target: { value: '45' } })
  fireEvent.click(screen.getByRole('button', { name: 'Save security' }))
  await screen.findByText('Choose 5 to 30 minutes.')
  fireEvent.change(idle, { target: { value: '10' } })
  fireEvent.click(screen.getByRole('switch', { name: 'Second check for all staff' }))
  fireEvent.change(screen.getByLabelText('Platform support access'), { target: { value: 'never' } })
  screen.getByText(/can’t open any account in your hospital/)
  fireEvent.click(screen.getByRole('button', { name: 'Save security' }))
  await screen.findByText('Security saved')
  expect(s.calls.find((c) => c.route === 'PUT /settings/security')?.body).toEqual({ idleMinutes: 10, staffSecondCheck: true, supportAccess: 'never', passwordDays: 90 })
})

test('a support session sees security but has no save button', async () => {
  open('/settings?tab=security', { 'GET /settings/security': { body: { idleMinutes: 30, staffSecondCheck: false, supportAccess: 'approval' } } },
    me({ persona: { by: 'Riya', write: true, ends: new Date(Date.now() + 600_000).toISOString() } }))
  await screen.findByLabelText('Auto sign-out after (min)')
  expect(screen.queryByRole('button', { name: 'Save security' })).toBeNull()
})

test('plan tab lists modules, and a load failure offers retry', async () => {
  open('/settings?tab=plan', {
    'GET /settings/plan': [fail(500, 'server_error'), { body: { plan: 'Hospital Standard', limits: { branches: 2, users: 75, storageGb: 100 }, modules: [{ key: 'core', name: 'Dashboard', status: 'on' }, { key: 'lab', name: 'Lab', status: 'paused' }, { key: 'ot', name: 'OT', status: 'off' }] } }],
  })
  fireEvent.click(await screen.findByRole('button', { name: 'Try again' }))
  await screen.findByText('Hospital Standard')
  screen.getByText('2 of 3 modules enabled')
  screen.getByText('Paused')
})

test('staff have no settings', async () => {
  open('/settings', {}, me({ user: { id: 'u2', name: 'Ravi', email: 'r@sun.example', admin: false }, perms: [] }))
  await screen.findByText('No access')
  expect(screen.queryByRole('link', { name: 'Settings' })).toBeNull()
})

test('the dashboard checklist marks the next step and links to it; done, it goes away', async () => {
  const steps = [
    { key: 'profile', title: 'Hospital profile', sub: 'Legal name', icon: 'building-2', nav: '/settings?tab=profile', required: true, done: true },
    { key: 'tax', title: 'Tax & GST', sub: 'Check rates', icon: 'receipt', nav: '/settings?tab=billing', required: true, done: false },
    { key: 'branches', title: 'Branches', sub: 'Areas', icon: 'git-branch', nav: '/settings?tab=branches', required: false, done: false },
  ]
  open('/', { 'GET /setup': { body: { steps } } })
  await screen.findByText('Set up Sun Hospital')
  screen.getByText('1 required step left before go-live')
  screen.getByText('1 of 3 done')
  const next = screen.getByRole('link', { name: /Next up.*Tax & GST/ })
  expect(next.getAttribute('href')).toBe('/settings?tab=billing')
  fireEvent.click(screen.getByRole('button', { name: 'Show or hide checklist' }))
  await waitFor(() => expect(screen.queryByRole('link', { name: /Tax & GST/ })).toBeNull())
})
