import { cleanup, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, expect, test, vi } from 'vitest'
import { niceMax } from '../../../lib/scale.ts'
import { today } from '../../../lib/money.ts'
import { ADMIN_PERMS } from '../../../test/fixtures.ts'
import { fail, server } from '../../../test/server.ts'
import type { Appt, Day } from '../appointments/appointments.ts'
import { setBranch } from '../branch.ts'
import HospitalApp from '../HospitalApp.tsx'
import type { Me } from '../session.ts'
import { isLate, kindOf, partOfDay, shows, type Kind } from './home.ts'

const main = { id: 'b1', name: 'Main', area: '', main: true, active: true }
const me = (over: Partial<Me>): Me => ({ user: { id: 'u1', name: 'Asha Rao', email: 'asha@sun.example', admin: false }, perms: [], branches: [main], branch: 'b1', modules: {}, terms: '', trustedUntil: null,
  subscription: null, contact: null, ...over })
const day = today()
const appt = (id: string, over: Partial<Appt> = {}): Appt => ({ id, patient: { id: `p${id}`, mrn: `MRN-${id}`, name: `Patient ${id}`, sex: 'M', age: 40, phone: '' }, doctorId: 'u1', doctor: 'Asha Rao', specialty: 'Cardiology', room: '1', branchId: 'b1',
  startsAt: `${day}T23:50:00+05:30`, endsAt: `${day}T23:59:00+05:30`, day, visit: 'opd', channel: 'desk', status: 'booked', token: null, notes: '', cancelReason: '', remind: false, ...over })
const board = (appointments: Appt[]): Day => ({ branch: { id: 'b1', name: 'Main' }, today: day, doctors: [{ id: 'u1', name: 'Asha Rao', specialty: 'Cardiology', room: '1', departmentId: null }], appointments, can: { book: true, cancel: true, run: true } })

function open(who: Me, routes: Record<string, any> = {}) {
  window.history.replaceState(null, '', '/')
  const s = server('/api/v1/app', { 'GET /tenant': { body: { name: 'Sun Hospital', slug: 'sun', status: 'live' } }, 'GET /auth/me': { body: who }, ...routes })
  render(<HospitalApp />)
  return s
}
const tile = async (label: string) => (await screen.findByText(label)).closest('button')!

const user = userEvent.setup()
beforeEach(() => { vi.spyOn(window, 'scrollTo').mockImplementation(() => {}); setBranch('b1') })

test('each role gets its own home', () => {
  const roles: [Kind, string[]][] = [
    ['overview', ['staff:read', 'report:finance', 'appointment:read', 'encounter:write']], ['doctor', ['appointment:read', 'encounter:write', 'bed:manage', 'emergency:manage']],
    ['pharmacy', ['pharmacy:manage', 'pos:sell', 'stock:view', 'stock:receive']], ['desk', ['appointment:create', 'payment:collect', 'invoice:create']],
    ['finance', ['invoice:create', 'payment:refund', 'report:finance', 'payroll:read']], ['hr', ['staff:read', 'staff:create', 'leave:approve']], ['lab', ['lab:read', 'lab:result', 'item:use']],
    ['imaging', ['rad:read', 'rad:work']], ['store', ['stock:view', 'stock:receive']], ['ward', ['encounter:read', 'bed:manage', 'emergency:manage']], ['mine', []],
  ]
  for (const [kind, perms] of roles) expect(kindOf(me({ perms }))).toBe(kind)
  expect(kindOf(me({ user: { id: 'u', name: '', email: '', admin: true }, perms: ADMIN_PERMS }))).toBe('overview')
})

test('a widget needs its module on and its permission', () => {
  const x = { module: 'lab', perm: 'lab:read' }
  expect(shows(x, me({ perms: ['lab:read'], modules: { lab: 'on' } }))).toBe(true)
  expect(shows(x, me({ perms: ['lab:read'], modules: { lab: 'paused' } }))).toBe(false)
  expect(shows(x, me({ perms: ['lab:read'] }))).toBe(false)
  expect(shows(x, me({ modules: { lab: 'on' } }))).toBe(false)
})

test('late, greeting and axis', () => {
  const now = new Date('2026-12-14T05:00:00Z').getTime()
  expect(isLate({ status: 'booked', startsAt: '2026-12-14T04:44:00Z' }, now)).toBe(true)
  expect(isLate({ status: 'booked', startsAt: '2026-12-14T04:46:00Z' }, now)).toBe(false)
  expect(isLate({ status: 'checked_in', startsAt: '2026-12-14T04:00:00Z' }, now)).toBe(false)
  expect(['03:00', '09:00', '13:00'].map((h) => partOfDay(new Date(`2026-12-14T${h}:00Z`)))).toEqual(['morning', 'afternoon', 'evening'])
  expect([0, 1, 3, 7, 10, 12, 260].map(niceMax)).toEqual([1, 1, 4, 10, 10, 20, 400])
})

test('doctor: own patients only, calls the next one in', async () => {
  const mine = appt('1', { status: 'checked_in', token: 4 }), done = appt('2', { status: 'completed', token: 3 }), other = appt('3', { doctorId: 'u9', doctor: 'Dr Else', status: 'checked_in', token: 1 })
  const s = open(me({ perms: ['appointment:read', 'queue:run', 'encounter:write'], modules: { appointments: 'on' } }), {
    'GET /appointments?days=1': [{ body: board([mine, done, other]) }, { body: board([{ ...mine, status: 'with_doctor' }, done, other]) }], 'POST /appointments/1/call': { body: { id: '1', token: 4 } } })
  await screen.findByRole('heading', { level: 1, name: 'My Day' })
  await within(await tile('Patients today')).findByText('2')
  await within(await tile('Seen')).findByText('50%')
  expect(screen.queryByText(/Patient 3/)).toBeNull()
  const next = await screen.findByRole('region', { name: 'Next patient' })
  within(next).getByText('Patient 1')
  await user.dblClick(within(next).getByRole('button', { name: 'Call in' }))
  await screen.findByRole('region', { name: 'With you now' })
  expect(s.count('POST /appointments/1/call')).toBe(1)
  expect(screen.getByRole('link', { name: 'Continue consultation' }).getAttribute('href')).toBe('/consult?appt=1')
})

test('front desk: finds a patient, checks one in, and says why when it can’t', async () => {
  const s = open(me({ perms: ['patient:read', 'patient:create', 'appointment:read', 'appointment:create'], modules: { patients: 'on', appointments: 'on' } }), {
    'GET /appointments?days=1': { body: board([appt('1')]) }, 'POST /appointments/1/check-in': [fail(409, 'too_late', 'This booking was cancelled.'), { body: { id: '1', token: 1 } }],
    'GET /patients?q=rah&filter=all': { body: { patients: [{ id: 'p7', mrn: 'MRN-7', name: 'Rahul Das', phone: '98' }], canRegister: true } },
    'GET /patients?q=zzz&filter=all': { body: { patients: [], canRegister: true } } })
  await screen.findByRole('heading', { level: 1, name: 'Front Desk' })
  const check = await screen.findByRole('button', { name: 'Check in Patient 1' })
  await user.click(check)
  await screen.findByText('This booking was cancelled.')
  await user.click(check)
  await waitFor(() => expect(s.count('POST /appointments/1/check-in')).toBe(2))
  const box = await screen.findByRole('searchbox', { name: 'Find a patient' })
  await user.type(box, 'rah')
  await screen.findByText('Rahul Das')
  expect(screen.getAllByRole('link', { name: 'Open' })[0]!.getAttribute('href')).toBe('/patients?open=p7')
  await user.clear(box)
  await user.type(box, 'zzz')
  await screen.findByText(/No patient found for “zzz”/)
})

const trend = { days: Array.from({ length: 14 }, (_, i) => ({ day: `2026-12-${String(i + 1).padStart(2, '0')}`, billedPaise: 10000 * i, collectedPaise: i === 2 ? -500 : 5000 * i })), modes: { upi: 30000, cash: 10000, card: 0, other: -100 },
  duePaise: 42000, dueBills: 1, owed: [{ id: 'bl1', number: 'INV-1', patient: 'Rahul Das', patientId: 'p7', at: '2026-12-14T05:00:00Z', duePaise: 42000, part: true }] }
const billDay = { date: day, bills: 2, billedPaise: 80000, creditedPaise: 0, inPaise: { upi: 30000, cash: 10000, card: 0, other: 0 }, outPaise: { upi: 0, cash: 1000, card: 0, other: 0 }, netPaise: 39000, cashPaise: 9000, duePaise: 42000,
  unbilled: { patients: 1, paise: 7000 }, closed: null, rows: [] }

test('finance: money tiles, the chart also as a table, dues; one broken part leaves the rest', async () => {
  open(me({ perms: ['report:finance', 'payroll:read', 'payment:refund'], modules: { billing: 'on', payroll: 'on' } }), {
    'GET /billing/trend': { body: trend }, 'GET /billing/day': { body: billDay }, 'GET /payroll': fail(500, 'server_error') })
  await screen.findByRole('heading', { level: 1, name: 'Finance Desk' })
  await within(await tile('Collected today')).findByText('₹390')
  await within(await tile('Outstanding dues')).findByText('₹420')
  const chart = await screen.findByRole('figure', { name: 'Billed and collected' })
  expect(within(chart).getAllByRole('listitem')).toHaveLength(14)
  await user.click(within(chart).getByRole('button', { name: 'Show as a table' }))
  expect(within(chart).getAllByRole('row')).toHaveLength(15)
  within(chart).getByText('-₹5')
  await within(screen.getByRole('region', { name: 'Dues to collect' })).findByText('Rahul Das')
  expect(screen.queryByRole('button', { name: /Collect from/ })).toBeNull() // no payment:collect
  await within(await screen.findByRole('region', { name: 'Payroll' })).findByText('This could not be loaded.')
})

test('HR: the day without people who are off; a leave that clashes goes to the leave page', async () => {
  const row = (userId: string, status: string) => ({ userId, name: userId, code: '', jobType: 'nurse', departmentId: null, day, status, in: '', out: '', noOut: false, source: '', mark: '', corrected: false, leave: '', shift: null })
  const leave = (id: string, shifts: unknown[]) => ({ id, userId: id, name: `Staff ${id}`, code: '', jobType: 'nurse', typeId: 't', type: 'Casual', paid: true, from: day, to: day, half: false, days: 1, reason: 'Wedding', status: 'pending', note: '', by: '', at: day, shifts, away: [] })
  const s = open(me({ perms: ['staff:create', 'attendance:read', 'leave:approve'], modules: { attendance: 'on' } }), {
    [`GET /attendance?day=${day}`]: { body: { day, rows: [row('a', 'present'), row('b', 'late'), row('c', 'leave'), row('d', 'absent'), row('e', 'off')] } },
    'GET /leave': [{ body: { requests: [leave('1', []), leave('2', [{ day, name: 'Night' }])] } }, { body: { requests: [leave('2', [{ day, name: 'Night' }])] } }], 'POST /leave/1/decide': { body: { schedule: '' } } })
  const inToday = await tile('In today')
  await waitFor(() => expect(inToday.textContent).toContain('2 / 4'))
  expect(screen.getByRole('img', { name: 'Present 1, Late 1, On leave 1, Absent 1' })).toBeTruthy()
  expect(screen.queryByRole('button', { name: 'Approve Staff 2' })).toBeNull()
  await user.click(screen.getByRole('button', { name: 'Approve Staff 1' }))
  await waitFor(() => expect(screen.queryByRole('button', { name: 'Approve Staff 1' })).toBeNull())
  expect(s.count('POST /leave/1/decide')).toBe(1)
})

test('modules off: nothing is asked, and everyone’s own widgets or a hint stay', async () => {
  const s = open(me({ perms: ['appointment:read', 'appointment:create', 'patient:read'] }))
  await screen.findByText('Nothing here yet')
  expect(s.calls.map((c) => c.route).filter((r) => !/tenant|auth/.test(r) && !['GET /me/notifications', 'GET /me/preferences'].includes(r))).toEqual([]) // those two are the top bar's
  cleanup()
  open(me({ modules: { payroll: 'on' } }), { 'GET /me/payslips': { body: { slips: [] } } })
  await screen.findByRole('heading', { level: 1, name: 'My Work' })
  await screen.findByRole('region', { name: 'Latest payslip' })
})
