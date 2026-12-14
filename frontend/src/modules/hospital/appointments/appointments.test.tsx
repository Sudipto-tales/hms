import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, expect, test, vi } from 'vitest'
import { ADMIN_PERMS } from '../../../test/fixtures.ts'
import { fail, server } from '../../../test/server.ts'
import { setBranch } from '../branch.ts'
import HospitalApp from '../HospitalApp.tsx'
import { MENU, visible } from '../menu.ts'
import type { Me } from '../session.ts'
import { addDays, mondayOf, pad, timeOf, type Appt, type Day } from './appointments.ts'

const main = { id: 'b1', name: 'Main', area: '', main: true, active: true }
const me = (over: Partial<Me> = {}): Me => ({ user: { id: 'u1', name: 'Asha Rao', email: 'asha@sun.example', admin: true }, perms: ADMIN_PERMS, branches: [main], branch: 'b1',
  modules: { patients: 'on', appointments: 'on', doctors: 'on' }, terms: '', trustedUntil: null, subscription: null, contact: null, ...over } as Me)

// Wednesday 16 Dec 2026; 04:30 UTC is 10:00 in India.
const appt = (over: Partial<Appt> = {}): Appt => ({
  id: 'a1', patient: { id: 'p1', mrn: 'SUN-000001', name: 'Test Rahul', sex: 'M', age: 34, phone: '3210' }, doctorId: 'd1', doctor: 'Test Doctor Rao', specialty: 'Cardiology',
  room: 'OPD 3', branchId: 'b1', startsAt: '2026-12-16T04:30:00Z', endsAt: '2026-12-16T04:45:00Z', day: '2026-12-16', visit: 'opd', channel: 'desk', status: 'booked', token: null,
  notes: '', cancelReason: '', remind: true, ...over,
})
const day = (appointments: Appt[] = [appt()], over: Partial<Day> = {}): Day => ({
  branch: { id: 'b1', name: 'Main' }, today: '2026-12-16', doctors: [{ id: 'd1', name: 'Test Doctor Rao', specialty: 'Cardiology', room: 'OPD 3', departmentId: null }],
  appointments, can: { book: true, cancel: true, run: true }, ...over,
})
const slots = { slots: [
  { start: '2026-12-16T04:30:00Z', end: '2026-12-16T04:45:00Z', branchId: 'b1', taken: true },
  { start: '2026-12-16T04:45:00Z', end: '2026-12-16T05:00:00Z', branchId: 'b1', taken: false },
] }

const TODAY = 'GET /appointments?days=1'
const WEEK = 'GET /appointments?from=2026-12-14&days=6'
function open(path: string, routes: Record<string, any> = {}, who = me()) {
  window.history.replaceState(null, '', path)
  const s = server('/api/v1/app', {
    'GET /tenant': { body: { name: 'Sun Hospital', slug: 'sun', status: 'live' } }, 'GET /auth/me': { body: who },
    [TODAY]: { body: day() }, [WEEK]: { body: day() }, ...routes,
  })
  render(<HospitalApp />)
  return s
}

const user = userEvent.setup()
beforeEach(() => { vi.spyOn(window, 'scrollTo').mockImplementation(() => {}); setBranch('b1') })

test('dates and times', () => {
  expect(mondayOf('2026-12-16')).toBe('2026-12-14')
  expect(mondayOf('2026-12-14')).toBe('2026-12-14')
  expect(mondayOf('2026-12-20')).toBe('2026-12-14')
  expect(addDays('2026-12-31', 1)).toBe('2027-01-01')
  expect(addDays('2026-03-01', -1)).toBe('2026-02-28')
  expect(timeOf('2026-12-16T04:30:00Z')).toBe('10:00')
  expect(timeOf('2026-12-16T18:45:00Z')).toBe('00:15')
  expect(pad(7)).toBe('07')
  expect(pad(null)).toBe('—')
})

test('menu: appointments need appointment:read and the module', () => {
  const at = (perms: string[], modules: Me['modules'] = { appointments: 'on' }) => visible(MENU, { ...me(), user: { ...me().user, admin: false }, perms, modules }).map((e) => e.to)
  expect(at(['appointment:read'])).toEqual(['/', '/appointments', '/appointments/queue'])
  expect(at(['appointment:create'])).toEqual(['/'])
  expect(at(['appointment:read'], {})).toEqual(['/'])
})

test('no access without appointment:read', async () => {
  open('/appointments/queue', {}, me({ user: { id: 'u2', name: 'Ravi', email: '', admin: false }, perms: ['patient:read'] }))
  await screen.findByText('No access')
})

test('calendar: failed, then the week with a booking; details show its history', async () => {
  open('/appointments', {
    [WEEK]: [fail(500, 'server_error'), { body: day([appt(), appt({ id: 'a2', status: 'cancelled', patient: { ...appt().patient, name: 'Test Gone' } })]) }],
    'GET /appointments/a1': { body: { appointment: appt(), events: [{ status: 'booked', startsAt: appt().startsAt, reason: '', by: 'Asha Rao', at: '2026-12-15T05:00:00Z' }] } },
  })
  await user.click(await screen.findByText('Try again'))
  const booking = await screen.findByRole('button', { name: /10:00 Test Rahul/ })
  expect(screen.getByText('14 Dec – 19 Dec 2026')).toBeTruthy()
  expect(screen.getByText('1 booked')).toBeTruthy() // the cancelled one isn't counted
  expect(screen.getByRole('button', { name: /Test Gone/ }).className).toContain('line-through')
  await user.click(booking)
  const dialog = await screen.findByRole('dialog')
  expect(within(dialog).getByText('by Asha Rao')).toBeTruthy()
  expect(within(dialog).getByRole('button', { name: 'Check in' })).toBeTruthy()
})

test('booking: checks, then sends the slot; a taken slot asks for another', async () => {
  const s = open('/appointments', {
    'GET /patients?q=Te&filter=all': { body: { patients: [{ id: 'p1', mrn: 'SUN-000001', name: 'Test Rahul', sex: 'M', age: 34, phone: '3210', homeBranchId: 'b1', registered: '', insurance: '', consent: true }], canRegister: true } },
    'GET /appointments/slots?doctor=d1&date=2026-12-16': { body: slots },
    'POST /appointments': [fail(409, 'slot_taken', 'Someone just booked this slot. Pick another one.'), { status: 201, body: { id: 'a9', token: null, notified: true } }],
  })
  await user.click(await screen.findByRole('button', { name: 'New' }))
  const dialog = await screen.findByRole('dialog')
  await user.click(within(dialog).getByRole('button', { name: 'Book appointment' }))
  expect(within(dialog).getByText('Choose the patient.')).toBeTruthy()
  expect(within(dialog).getByText('Pick a time slot.')).toBeTruthy()
  expect(s.count('POST /appointments')).toBe(0)

  await user.type(within(dialog).getByPlaceholderText('Search by name, mobile or MRN'), 'Te')
  await user.click(await within(dialog).findByRole('button', { name: /Test Rahul/ }))
  await user.selectOptions(within(dialog).getByLabelText(/Doctor/), 'd1')
  const taken = await within(dialog).findByRole('button', { name: '10:00' })
  expect((taken as HTMLButtonElement).disabled).toBe(true)
  await user.click(within(dialog).getByRole('button', { name: '10:15' }))
  await user.click(within(dialog).getByRole('button', { name: 'Book appointment' }))
  await within(dialog).findByText('Someone just booked this slot. Pick another one.')
  expect(s.count('GET /appointments/slots?doctor=d1&date=2026-12-16')).toBeGreaterThan(1)

  await user.click(within(dialog).getByRole('button', { name: '10:15' }))
  await user.click(within(dialog).getByRole('button', { name: 'Book appointment' }))
  await screen.findByText('Appointment booked')
  const sent = s.calls.filter((c) => c.route === 'POST /appointments')
  expect(sent[1].body).toMatchObject({ patientId: 'p1', doctorId: 'd1', startsAt: '2026-12-16T04:45:00Z', visit: 'opd', channel: 'desk', notify: true })
  expect(sent[1].body.key).toBe(sent[0].body.key) // the same booking, sent again
  await screen.findByText('Confirmation sent')
})

test('a patient opened for booking comes in chosen', async () => {
  open('/appointments?book=p1', { 'GET /patients/p1': { body: { id: 'p1', mrn: 'SUN-000001', name: 'Test Rahul', consents: [] } } })
  const dialog = await screen.findByRole('dialog')
  expect(await within(dialog).findByText('SUN-000001')).toBeTruthy()
  expect(within(dialog).getByRole('button', { name: 'Change' })).toBeTruthy()
})

test('cancel needs a reason', async () => {
  const s = open('/appointments', {
    'GET /appointments/a1': { body: { appointment: appt(), events: [] } },
    'POST /appointments/a1/cancel': { body: { id: 'a1', notified: false } },
  })
  await user.click(await screen.findByRole('button', { name: /10:00 Test Rahul/ }))
  await user.click(await screen.findByRole('button', { name: 'Cancel appointment' }))
  const dialog = await screen.findByRole('dialog')
  await user.click(within(dialog).getByRole('button', { name: 'Cancel appointment' }))
  expect(s.count('POST /appointments/a1/cancel')).toBe(0)
  await user.type(within(dialog).getByLabelText(/Reason/), 'Patient is travelling')
  await user.click(within(dialog).getByRole('button', { name: 'Cancel appointment' }))
  await screen.findByText('Appointment cancelled')
  expect(s.calls.find((c) => c.route === 'POST /appointments/a1/cancel')!.body).toEqual({ reason: 'Patient is travelling' })
})

test('queue: columns, check in, call next, and an empty queue', async () => {
  const list = day([appt(), appt({ id: 'a2', status: 'checked_in', token: 2, patient: { ...appt().patient, name: 'Test Meera' } }), appt({ id: 'a3', status: 'with_doctor', token: 1, patient: { ...appt().patient, name: 'Test Inside' } })])
  const s = open('/appointments/queue', {
    [TODAY]: { body: list },
    'POST /appointments/a1/check-in': { body: { id: 'a1', status: 'checked_in', token: 3 } },
    'POST /appointments/call-next': [{ body: { id: 'a2', status: 'with_doctor', token: 2 } }, fail(409, 'queue_empty')],
  })
  const waiting = await screen.findByRole('region', { name: 'Waiting (checked in)' })
  expect(within(waiting).getByText('Test Meera')).toBeTruthy()
  expect(screen.getByText('Test Inside → Test Doctor Rao')).toBeTruthy()
  await user.click(screen.getByRole('button', { name: 'Check in' }))
  await screen.findByText('Test Rahul · token 03')
  await user.click(screen.getByRole('button', { name: 'Call next' }))
  await screen.findByText('Token 02 called')
  expect(s.calls.find((c) => c.route === 'POST /appointments/call-next')!.body).toEqual({ doctorId: 'd1', branchId: 'b1' })
  await user.click(screen.getByRole('button', { name: 'Call next' }))
  await screen.findByText('No checked-in patients waiting.')
})

test('queue: without queue:run there is no calling', async () => {
  open('/appointments/queue', { [TODAY]: { body: day([appt({ status: 'checked_in', token: 1 })], { can: { book: true, cancel: false, run: false } }) } })
  await screen.findByText('Test Rahul')
  expect(screen.queryByRole('button', { name: 'Call next' })).toBeNull()
  expect(screen.queryByRole('button', { name: 'Call in' })).toBeNull()
  expect(screen.queryByRole('button', { name: 'TV display' })).toBeNull()
})

test('display: tokens and doctors, no patients', async () => {
  open('/display/tok', { 'GET /display/tok': { body: { hospital: 'Sun Hospital', branch: 'Main', serving: [{ token: 3, doctor: 'Test Doctor Rao', specialty: 'Cardiology', room: 'OPD 3' }], waiting: [{ token: 4, doctor: 'Test Doctor Rao' }, { token: 5, doctor: 'Test Doctor Rao' }] } } })
  expect(await screen.findByText('03')).toBeTruthy()
  expect(screen.getByText('04 · 05')).toBeTruthy()
  expect(screen.getByText('Test Doctor Rao · Cardiology · OPD 3')).toBeTruthy()
  await waitFor(() => expect(document.title).toContain('Waiting-room display'))
})

test('display: bad link', async () => {
  open('/display/bad', { 'GET /display/bad': fail(404, 'not_found') })
  await screen.findByText('This display link isn’t valid')
})
