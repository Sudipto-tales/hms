import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, expect, test, vi } from 'vitest'
import { ADMIN_PERMS } from '../../../test/fixtures.ts'
import { fail, server } from '../../../test/server.ts'
import HospitalApp from '../HospitalApp.tsx'
import { MENU, visible } from '../menu.ts'
import type { Me } from '../session.ts'
import { setBranch } from '../branch.ts'
import { sessionsOf, slotCount, weekOf, type Doctor, type Session } from './doctors.ts'

const main = { id: 'b1', name: 'Main', area: '', main: true, active: true }
const north = { id: 'b2', name: 'North', area: '', main: false, active: true }
const me = (over: Partial<Me> = {}): Me => ({ user: { id: 'u1', name: 'Asha Rao', email: 'asha@sun.example', admin: true }, perms: ADMIN_PERMS, branches: [main, north], branch: 'b1',
  modules: { doctors: 'on' }, terms: '', trustedUntil: null, subscription: null, contact: null, ...over } as Me)
const s = (weekday: number, starts: string, ends: string, branchId = 'b1'): Session => ({ branchId, weekday, starts, ends, slotMinutes: 15, maxPatients: null })
const arjun: Doctor = {
  id: 'd1', code: 'EMP-0004', name: 'Dr. Arjun Rao', branchId: 'b1', departmentId: null, hasLogin: true,
  profile: { specialty: 'Cardiology', regNo: 'WBMC12345', council: '', qualification: 'MBBS, MD', feePaise: 80000, followupPaise: 40000, followupDays: 7, room: 'OPD 4' },
  sessions: [0, 1, 2, 3, 4].map((d) => s(d, '10:00', '14:00')), today: { status: 'working', hours: ['10:00–14:00'] }, canEdit: true, canSchedule: ['b1', 'b2'], canLeave: true,
}
const meera: Doctor = { ...arjun, id: 'd2', code: 'EMP-0005', name: 'Dr. Meera Iyer', hasLogin: false, profile: null, sessions: [], today: { status: 'off', hours: [] } }
const list = { doctors: [arjun, meera], specialties: ['Cardiology', 'Pediatrics'], slotLengths: [10, 15, 20, 30], today: '2027-01-04' }
const one = (d: Doctor) => ({ doctor: d, leaves: [], exceptions: [], specialties: list.specialties, slotLengths: list.slotLengths, today: list.today })

function open(path: string, routes: Record<string, any> = {}, who = me()) {
  window.history.replaceState(null, '', path)
  const srv = server('/api/v1/app', {
    'GET /tenant': { body: { name: 'Sun Hospital', slug: 'sun', status: 'live' } }, 'GET /auth/me': { body: who },
    'GET /doctors': { body: list }, 'GET /doctors/d1': { body: one(arjun) }, 'GET /doctors/d2': { body: one(meera) },
    'GET /doctors/d1/slots?date=2027-01-04': { body: { slots: [{ branchId: 'b1', start: '10:00', end: '10:15' }], onLeave: false } },
    'GET /doctors/d2/slots?date=2027-01-04': { body: { slots: [], onLeave: false } }, ...routes,
  })
  render(<HospitalApp />)
  return srv
}

const user = userEvent.setup()
beforeEach(() => { vi.spyOn(window, 'scrollTo').mockImplementation(() => {}); setBranch('b1') })

test('the week editor reads and writes sessions', () => {
  const w = weekOf([s(0, '09:00', '13:00'), s(0, '17:00', '20:00'), s(2, '10:00', '12:00'), s(1, '08:00', '09:00', 'b2')], 'b1')
  expect(w.rows.filter((r) => r.on).map((r) => `${r.weekday} ${r.starts}`)).toEqual(['0 09:00', '0 17:00', '2 10:00'])
  expect(w.rows.length).toBe(8) // Monday twice, every other day once
  expect(sessionsOf(w).sessions).toHaveLength(3)
  expect(sessionsOf(w).errors).toEqual({})
  const bad = { ...w, maxPatients: '0', rows: w.rows.map((r, i) => (i === 1 ? { ...r, starts: '12:00' } : i === 3 ? { ...r, on: true, starts: '11:00', ends: '10:00' } : r)) }
  expect(sessionsOf(bad).errors).toEqual({ maxPatients: 'doctors.err.max', 'rows.1.starts': 'doctors.err.overlap', 'rows.3.ends': 'doctors.err.endAfter' })
  expect(sessionsOf({ ...w, slotMinutes: 30, rows: [{ weekday: 0, on: true, starts: '10:00', ends: '10:20' }] }).errors).toEqual({ 'rows.0.ends': 'doctors.err.oneSlot' })
  expect(slotCount('10:00', '14:00', 15, null)).toBe(16)
  expect(slotCount('10:00', '14:00', 15, 5)).toBe(5)
  expect(slotCount('10:00', '10:50', 15, null)).toBe(3)
})

test('the menu shows doctors only with the module and doctor:read', () => {
  const at = (perms: string[], modules: Me['modules']) => visible(MENU, { ...me(), user: { ...me().user, admin: false }, perms, modules }).map((e) => e.to)
  expect(at(['doctor:read'], { doctors: 'on' })).toEqual(['/', '/doctors', '/doctors/schedules'])
  expect(at(['doctor:read'], {})).toEqual(['/'])
  expect(at([], { doctors: 'on' })).toEqual(['/'])
})

test('someone without doctor:read sees no access', async () => {
  open('/doctors', {}, me({ user: { id: 'u2', name: 'Ravi', email: '', admin: false }, perms: [] }))
  await screen.findByText('No access')
})

test('list, empty and failed states', async () => {
  const srv = open('/doctors', { 'GET /doctors': [fail(500, 'server_error'), { body: list }] })
  await screen.findByText('Try again')
  await user.click(screen.getByText('Try again'))
  await screen.findByText('Dr. Arjun Rao')
  expect(screen.getByText('WBMC12345')).toBeTruthy()
  expect(screen.getByText('10:00–14:00')).toBeTruthy()
  expect(screen.getAllByText('Add details').length).toBeGreaterThan(0)
  fireEvent.change(screen.getByLabelText('Specialty'), { target: { value: 'Pediatrics' } })
  expect(screen.queryByText('Dr. Arjun Rao')).toBeNull()
  expect(screen.getByText('No doctors match these filters.')).toBeTruthy()
  expect(srv.count('GET /doctors')).toBe(2)
})

test('profile form: errors under the field, typed data kept, saved once', async () => {
  let release = () => {}
  const srv = open('/doctors', {
    'PUT /doctors/d2/profile': [fail(409, 'reg_taken', 'Another doctor here has this registration number.'),
      () => new Promise((r) => { release = () => r({ status: 201, body: { saved: true } }) })],
  })
  await user.click(await screen.findByText('Dr. Meera Iyer'))
  const dialog = await screen.findByRole('dialog')
  await user.click(within(dialog).getByRole('button', { name: /Add details/ }))
  const form = await screen.findByRole('dialog', { name: /Clinical details/ })
  await user.click(within(form).getByRole('button', { name: 'Save details' }))
  expect(within(form).getByText('Choose a specialty.')).toBeTruthy()
  expect(within(form).getByText('Registration number is required for doctors.')).toBeTruthy()
  expect(srv.count('PUT /doctors/d2/profile')).toBe(0)
  fireEvent.change(within(form).getByLabelText(/Specialty/), { target: { value: 'Pediatrics' } })
  await user.type(within(form).getByLabelText(/registration no/), 'WBMC12345')
  await user.type(within(form).getByLabelText(/Consultation fee/), '500')
  await user.click(within(form).getByRole('button', { name: 'Save details' }))
  await within(form).findByText('Another doctor here has this registration number.')
  expect((within(form).getByLabelText(/registration no/) as HTMLInputElement).value).toBe('WBMC12345')
  const save = within(form).getByRole('button', { name: 'Save details' })
  await user.click(save)
  await waitFor(() => expect((save as HTMLButtonElement).disabled).toBe(true))
  await user.click(save)
  release()
  await waitFor(() => expect(srv.count('PUT /doctors/d2/profile')).toBe(2))
  expect(srv.calls.find((c) => c.route === 'PUT /doctors/d2/profile')?.body).toMatchObject({ specialty: 'Pediatrics', regNo: 'WBMC12345', feePaise: 50000, followupPaise: 0, followupDays: 0 })
})

test('schedule editor sends the week and shows a server clash', async () => {
  const srv = open('/doctors/schedules', {
    'PUT /doctors/d1/schedule/b1': [fail(409, 'overlap', 'These hours overlap the doctor’s 09:00–13:00 session.'), { body: { saved: true } }],
  })
  expect(await screen.findByText('Weekly availability')).toBeTruthy()
  expect(screen.getAllByText('10:00–14:00')).toHaveLength(5)
  await user.click(screen.getByRole('button', { name: /Edit/ }))
  const form = await screen.findByRole('dialog', { name: /Schedule · Dr. Arjun Rao/ })
  expect(within(form).getAllByText('16 slots')).toHaveLength(5)
  await user.click(within(form).getByRole('button', { name: 'Save schedule' }))
  await within(form).findByText(/overlap the doctor’s 09:00–13:00/)
  fireEvent.click(within(form).getByRole('checkbox', { name: 'Mon' }))
  await user.click(within(form).getByRole('button', { name: 'Save schedule' }))
  await waitFor(() => expect(srv.count('PUT /doctors/d1/schedule/b1')).toBe(2))
  expect(srv.calls.filter((c) => c.route === 'PUT /doctors/d1/schedule/b1')[1].body.sessions.map((x: Session) => x.weekday)).toEqual([1, 2, 3, 4])
})

test('leave dialog checks the dates and shows an overlap under From', async () => {
  const srv = open('/doctors', { 'POST /doctors/d1/leaves': fail(409, 'leave_overlap', 'The doctor already has leave on some of these days.') })
  await user.click(await screen.findByText('Dr. Arjun Rao'))
  await user.click(await screen.findByRole('button', { name: 'Add leave' }))
  const form = await screen.findByRole('dialog', { name: /Add leave/ })
  await user.click(within(form).getByRole('button', { name: 'Add leave' }))
  expect(within(form).getAllByText('This is required.').length).toBe(2)
  fireEvent.change(within(form).getByLabelText(/From/), { target: { value: '2027-01-06' } })
  await user.click(within(form).getByRole('button', { name: 'Add leave' }))
  await within(form).findByText('The doctor already has leave on some of these days.')
  expect(srv.calls.find((c) => c.route === 'POST /doctors/d1/leaves')?.body).toEqual({ from: '2027-01-06', to: '2027-01-06', reason: '' })
})
