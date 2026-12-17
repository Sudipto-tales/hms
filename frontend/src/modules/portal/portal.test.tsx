import { cleanup, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, expect, test, vi } from 'vitest'
import { ADMIN_PERMS } from '../../test/fixtures.ts'
import { fail, server } from '../../test/server.ts'
import { setBranch } from '../hospital/branch.ts'
import HospitalApp from '../hospital/HospitalApp.tsx'
import * as leaving from './leave.ts'
import { dueOf, isoDay, mobileOf, mrnOf, splitVisits, type Me, type Person, type Visit } from './portal.ts'

const rahul: Person = { id: 'p1', mrn: 'SUN-001401', name: 'Rahul Sharma', sex: 'M', age: 36, blood: 'B+', phone: '3210', allergies: '', registered: '2026-01-02T00:00:00Z', payer: '', kin: '', branch: 'Main', relation: '', linkId: null }
const sunita: Person = { ...rahul, id: 'p2', mrn: 'SUN-001402', name: 'Sunita Sharma', sex: 'F', age: 62, relation: 'mother', linkId: 'l1' }
const me = (over: Partial<Me> = {}): Me => ({ user: { id: 's1' }, phone: '3210', people: [rahul, sunita], requests: [], branches: [{ id: 'b1', name: 'Main' }],
  modules: { appointments: 'on', prescriptions: 'on', lab: 'on', radiology: 'on', billing: 'on' }, readOnly: false, idleMinutes: 30, ...over })
const visit = (over: Partial<Visit> = {}): Visit => ({ id: 'v1', doctorId: 'd1', doctor: 'Dr. Rao', specialty: 'Cardiology', branch: 'Main', startsAt: new Date(Date.now() + 86_400_000).toISOString(), status: 'booked', token: null, canChange: true, ...over })
const bill = { id: 'i1', number: 'INV-1', createdAt: '2026-12-01T05:00:00Z', status: 'due', duePaise: 45000, totalPaise: 45000, lines: [{ description: 'Consultation' }] }
const paid = { ...bill, id: 'i2', number: 'INV-2', status: 'paid', duePaise: 0 }
const slot = `${isoDay(Date.now(), 1)}T04:30:00Z`
const ok = { status: 204 }

function open(path: string, who: Me | null = me(), routes: Record<string, any> = {}) {
  window.history.replaceState(null, '', `/portal${path}`)
  const tenant = { name: 'Sun Hospital', slug: 'sun', status: 'live' }
  const s = server('/api/v1/portal', {
    'GET /api/v1/app/tenant': { body: tenant },
    'GET /door': { body: { canSend: true, readOnly: false } }, 'GET /auth/me': who ? { body: who } : fail(401, 'not_signed_in'),
    'GET /p/p1/appointments': { body: { appointments: [visit()] } }, 'GET /p/p2/appointments': { body: { appointments: [] } },
    'GET /p/p1/bills': { body: { bills: [bill, paid], payOnline: true } }, 'GET /p/p2/bills': { body: { bills: [], payOnline: true } },
    'GET /p/p1/lab': { body: { orders: [{ id: 'o1', number: 'LAB-1', orderedBy: 'Dr. Rao', orderedAt: '2026-12-01T05:00:00Z', ready: ['CBC'], pending: ['ESR'] }, { id: 'o2', number: 'LAB-2', orderedBy: '', orderedAt: '2026-12-02T05:00:00Z', ready: [], pending: ['HbA1c'] }] } },
    'GET /p/p2/lab': { body: { orders: [] } }, 'GET /p/p1/scans': { body: { studies: [] } }, 'GET /p/p2/scans': { body: { studies: [] } },
    'GET /p/p1/prescriptions': { body: { prescriptions: [] } }, 'GET /p/p2/prescriptions': { body: { prescriptions: [] } },
    'GET /doctors': { body: { doctors: [{ id: 'd1', name: 'Dr. Rao', specialty: 'Cardiology', qualification: '', feePaise: 50000, branches: ['Main'] }], daysAhead: 60 } },
    [`GET /doctors/d1/slots?day=${isoDay(Date.now(), 1)}`]: { body: { slots: [{ start: slot, end: slot, branch: 'Main' }] } }, ...routes,
  })
  render(<HospitalApp />)
  return s
}
const bodyOf = (s: ReturnType<typeof server>, route: string) => s.calls.find((c) => c.route === route)?.body
const user = userEvent.setup()
const button = (name: string | RegExp) => screen.findByRole('button', { name })
const dialog = () => within(screen.getByRole('dialog'))
beforeEach(() => { vi.spyOn(window, 'scrollTo').mockImplementation(() => {}); localStorage.clear(); setBranch('b1') })

test('numbers, visits and dues', () => {
  expect(['98765 43210', '+91 98765-43210', '09876543210', '12345', '1234567890'].map(mobileOf)).toEqual(['9876543210', '9876543210', '9876543210', '', ''])
  expect([mrnOf(' sun-001402 '), mrnOf('1402')]).toEqual(['SUN-001402', ''])
  const now = Date.parse('2026-12-10T06:00:00Z')
  const at = (id: string, startsAt: string, status: Visit['status'] = 'booked') => visit({ id, startsAt, status })
  const s = splitVisits([at('c', '2026-12-12T06:00:00Z'), at('a', '2026-12-11T06:00:00Z'), at('q', '2026-12-10T05:00:00Z', 'checked_in'), at('x', '2026-12-11T06:00:00Z', 'cancelled'), at('old', '2026-12-09T06:00:00Z')], now)
  expect([s.upcoming.map((v) => v.id), s.past.map((v) => v.id)]).toEqual([['q', 'a', 'c'], ['x', 'old']])
  expect(dueOf([bill, paid, { ...bill, status: 'credited' }] as any)).toBe(45000)
  expect(isoDay('2026-12-10T20:00:00Z')).toBe('2026-12-11') // already tomorrow in India
})

test('sign-in: number, code, then the records', async () => {
  const s = open('/', null, {
    'GET /auth/me': [fail(401, 'not_signed_in'), { body: me() }],
    'POST /auth/code': [fail(429, 'too_soon', 'Please wait a minute.'), { body: { ticket: 'T1', wait: 60 } }],
    'POST /auth/verify': [fail(422, 'invalid', 'Please check the code.', { code: 'This code isn’t right.' }), ok],
  })
  const phone = await screen.findByLabelText('Mobile number')
  await user.type(phone, '12345')
  await user.click(await button('Send code'))
  await screen.findByText('Enter a 10-digit mobile number.')
  expect(s.count('POST /auth/code')).toBe(0)
  await user.clear(phone)
  await user.type(phone, '98765 43210')
  await user.click(await button('Send code'))
  await screen.findByText('Please wait a minute.')
  expect(phone).toHaveProperty('value', '98765 43210')
  await user.click(await button('Send code'))
  await user.type(await screen.findByLabelText('Digit 1'), '111111')
  await screen.findByText('This code isn’t right.')
  await user.type(screen.getByLabelText('Digit 1'), '222222')
  await screen.findByText('Hello, Rahul')
  expect(bodyOf(s, 'POST /auth/code')).toEqual({ phone: '9876543210' })
  expect(s.calls.filter((c) => c.route === 'POST /auth/verify').at(-1)?.body).toEqual({ ticket: 'T1', code: '222222' })
})

test('sign-in closed while the hospital can’t send codes', async () => {
  open('/login', null, { 'GET /door': { body: { canSend: false, readOnly: true } } })
  await screen.findByText(/can’t send sign-in codes/)
  expect(await button('Send code')).toHaveProperty('disabled', true)
})

test('home, then the family switcher shows her records, not his', async () => {
  const s = open('/')
  await screen.findByText('₹450 to pay')
  await screen.findByText('1 ready · 1 in progress')
  await user.click(await button('Switch to Sunita Sharma'))
  await screen.findByText('Hello, Sunita')
  await screen.findByText('All paid')
  expect(s.count('GET /p/p2/bills')).toBe(1)
  cleanup()
  open('/')
  await screen.findByText('Hello, Sunita') // remembered
  cleanup()
  open('/', me({ people: [rahul] }))
  await screen.findByText('Hello, Rahul') // her link is gone
})

test('asking for a family member', async () => {
  const asked = me({ requests: [{ id: 'r1', mrn: 'SUN-002010', relation: 'son', status: 'pending', at: '' }] })
  const s = open('/', me(), { 'GET /auth/me': [{ body: me() }, { body: asked }, { body: me() }], 'POST /links': [fail(409, 'already_asked', 'You have already asked for this.'), { status: 201, body: {} }], 'DELETE /links/r1': ok })
  await user.click(await button('Add a family member'))
  await user.click(dialog().getByRole('button', { name: 'Send request' }))
  await screen.findByText('Choose how you are related.')
  expect(s.count('POST /links')).toBe(0)
  await user.type(dialog().getByLabelText(/Their MRN/), 'sun-002010')
  await user.selectOptions(dialog().getByLabelText(/They are my/), 'son')
  await user.click(dialog().getByRole('button', { name: 'Send request' }))
  await screen.findByText('You have already asked for this.')
  expect(dialog().getByLabelText(/Their MRN/)).toHaveProperty('value', 'sun-002010')
  await user.click(dialog().getByRole('button', { name: 'Send request' }))
  await screen.findByText('Waiting for the hospital')
  expect(bodyOf(s, 'POST /links')).toEqual({ mrn: 'SUN-002010', relation: 'son' })
  await user.click(await button('Withdraw the request for SUN-002010'))
  await waitFor(() => expect(screen.queryByText('Waiting for the hospital')).toBeNull())
})

test('booking: errors, a slot someone else took, one request while saving', async () => {
  let finish = () => {}
  const s = open('/appointments', me(), { 'POST /p/p1/appointments': [fail(409, 'slot_taken', 'Someone just booked this slot.'), () => new Promise((done) => { finish = () => done({ status: 201, body: { id: 'v2' } }) })] })
  await user.click(await button('Book appointment'))
  await dialog().findByLabelText(/Doctor/)
  await user.click(dialog().getByRole('button', { name: 'Confirm booking' }))
  await screen.findByText('Choose a doctor.')
  await user.selectOptions(dialog().getByLabelText(/Doctor/), 'd1')
  await dialog().findByRole('option', { name: /10:00/ })
  await user.selectOptions(dialog().getByLabelText(/Time/), slot)
  await user.type(dialog().getByLabelText('Reason'), 'Follow-up')
  await user.click(dialog().getByRole('button', { name: 'Confirm booking' }))
  await screen.findByText('Someone just booked this slot.')
  expect(dialog().getByLabelText('Reason')).toHaveProperty('value', 'Follow-up')
  await dialog().findByRole('option', { name: /10:00/ })
  await user.selectOptions(dialog().getByLabelText(/Time/), slot)
  const go = dialog().getByRole('button', { name: 'Confirm booking' })
  await user.click(go)
  expect(go).toHaveProperty('disabled', true)
  await user.click(go)
  finish()
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  const sent = s.calls.filter((c) => c.route === 'POST /p/p1/appointments')
  expect(sent).toHaveLength(2)
  expect(sent[1].body).toEqual({ key: sent[0].body.key, doctorId: 'd1', startsAt: slot, notes: 'Follow-up' })
})

test('rescheduling and cancelling', async () => {
  const s = open('/appointments', me(), { 'POST /p/p1/appointments/v1/move': ok, 'POST /p/p1/appointments/v1/cancel': ok,
    [`GET /doctors/d1/slots?day=${isoDay(visit().startsAt)}`]: { body: { slots: [{ start: slot, end: slot, branch: 'Main' }] } } })
  await user.click(await button('Reschedule the visit to Dr. Rao'))
  await dialog().findByRole('option', { name: /10:00/ })
  await user.selectOptions(dialog().getByLabelText(/Time/), slot)
  await user.click(dialog().getByRole('button', { name: 'Change time' }))
  await waitFor(() => expect(bodyOf(s, 'POST /p/p1/appointments/v1/move')).toEqual({ startsAt: slot }))
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  await user.click(await button('Cancel the visit to Dr. Rao'))
  await user.click(dialog().getByRole('button', { name: 'Cancel appointment' }))
  await waitFor(() => expect(s.count('POST /p/p1/appointments/v1/cancel')).toBe(1))
})

test('paying goes to the gateway; only the ledger says paid', async () => {
  const go = vi.spyOn(leaving, 'leave').mockImplementation(() => {})
  const s = open('/bills?back=1', me(), { 'POST /p/p1/bills/i1/pay': [fail(409, 'no_gateway', 'Pay at the desk.'), { body: { url: 'https://pay.example/1' } }] })
  await screen.findByText('₹450 due')
  await screen.findByText(/Just paid/)
  expect(screen.queryByRole('button', { name: /Pay .* for INV-2/ })).toBeNull()
  await user.click(await button('Pay ₹450 for INV-1'))
  await screen.findByText('Pay at the desk.')
  expect(go).not.toHaveBeenCalled()
  await user.click(await button('Pay ₹450 for INV-1'))
  await waitFor(() => expect(go).toHaveBeenCalledWith('https://pay.example/1'))
  await user.click(await button('Refresh'))
  await waitFor(() => expect(s.count('GET /p/p1/bills')).toBe(2))
})

test('view-only: everything readable, nothing to press', async () => {
  for (const [path, seen] of [['/', 'Hello, Rahul'], ['/appointments', 'Upcoming'], ['/bills', '₹450 due']]) {
    open(path, me({ readOnly: true }))
    await screen.findByText(seen)
    await screen.findByText(/view-only right now/)
    expect(screen.queryByRole('button', { name: /Book|Reschedule|Cancel|^Pay|Add a family/ })).toBeNull()
    cleanup()
  }
})

test('reports: ready ones open; a lab that is paused doesn’t hide the rest; failed, then loaded', async () => {
  open('/reports')
  await screen.findByText('CBC')
  await screen.findByText('ESR still in progress')
  expect(screen.getAllByRole('button', { name: /^View/ })).toHaveLength(1)
  cleanup()
  open('/reports', me(), { 'GET /p/p1/lab': fail(503, 'module_paused'), 'GET /p/p1/scans': { body: { studies: [{ id: 's1', number: 'RAD-1', modality: 'xray', study: 'Chest PA', orderedBy: '', orderedAt: '2026-12-01T05:00:00Z', ready: true }] } } })
  await screen.findByText(/Chest PA/)
  await screen.findByText('Not available right now')
  cleanup()
  open('/reports', me(), { 'GET /p/p1/lab': [fail(500, 'server_error'), { body: { orders: [] } }] })
  await user.click(await button('Try again'))
  await screen.findByText('No reports yet')
})

test('a module the hospital doesn’t have isn’t in the menu', async () => {
  const s = open('/', me({ modules: { appointments: '', prescriptions: '', lab: '', radiology: '', billing: 'on' } }))
  await screen.findByText('Hello, Rahul')
  expect(screen.queryByRole('link', { name: 'Lab Reports' })).toBeNull()
  expect(screen.getByRole('link', { name: 'Bills & Payments' })).toBeTruthy()
  expect(s.calls.some((c) => /appointments|lab|scans|prescriptions/.test(c.route))).toBe(false)
})

const main = { id: 'b1', name: 'Main', area: '', main: true, active: true }
const staff = (perms: string[]) => ({ user: { id: 'u1', name: 'Asha Rao', email: '', admin: false }, perms, branches: [main], branch: 'b1', modules: { portal: 'on' }, terms: '', trustedUntil: null, subscription: null, contact: null })
const request = { id: 'r1', mrn: 'SUN-001402', relation: 'mother', status: 'pending', reason: '', phone: '3210', askers: [{ name: 'Rahul Sharma', mrn: 'SUN-001401', age: 36, sex: 'M', phone: '3210' }],
  patient: { name: 'Sunita Sharma', mrn: 'SUN-001402', age: 62, sex: 'F', phone: '9999' }, at: '2026-12-01T05:00:00Z', decidedBy: '', decidedAt: null }

function desk(perms: string[], routes: Record<string, any> = {}) {
  window.history.replaceState(null, '', '/patient-portal')
  const s = server('/api/v1/app', { 'GET /tenant': { body: { name: 'Sun Hospital', slug: 'sun', status: 'live' } }, 'GET /auth/me': { body: staff(perms) }, ...routes })
  render(<HospitalApp />)
  return s
}

test('the desk approves and rejects requests', async () => {
  desk([])
  await screen.findByText('No access')
  cleanup()
  const s = desk(ADMIN_PERMS, { 'GET /portal/requests?status=pending': [{ body: { requests: [request, { ...request, id: 'r2', mrn: 'ZZZ-000001', patient: null }] } }, { body: { requests: [] } }],
    'POST /portal/requests/r1/approve': ok, 'POST /portal/requests/r2/reject': ok })
  await screen.findByText('No patient has MRN ZZZ-000001')
  expect(await button('Approve ZZZ-000001')).toHaveProperty('disabled', true)
  await user.click(await button('Reject ZZZ-000001'))
  await user.click(dialog().getByRole('button', { name: 'Reject' }))
  await screen.findByText('This is required.')
  expect(s.count('POST /portal/requests/r2/reject')).toBe(0)
  await user.click(dialog().getByRole('button', { name: 'Cancel' }))
  await user.click(await button('Approve Sunita Sharma'))
  await dialog().findByText(/will see every report/)
  await user.click(dialog().getByRole('button', { name: 'Approve' }))
  await screen.findByText('Nobody is waiting for approval.')
})
