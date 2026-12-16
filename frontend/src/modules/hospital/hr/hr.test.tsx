import { cleanup, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, expect, test, vi } from 'vitest'
import { today } from '../../../lib/money.ts'
import { ADMIN_PERMS } from '../../../test/fixtures.ts'
import { fail, server } from '../../../test/server.ts'
import { setBranch } from '../branch.ts'
import HospitalApp from '../HospitalApp.tsx'
import { MENU, visible } from '../menu.ts'
import type { Me } from '../session.ts'
import { addDays, addMonths, hoursOf, mondayOf, showDay, weekday, type Correction, type Day, type Leave, type LeaveType, type Roster, type Row, type Shift, type Swap } from './hr.ts'

const main = { id: 'b1', name: 'Main', area: '', main: true, active: true }
const me = (over: Partial<Me> = {}): Me => ({ user: { id: 'u1', name: 'Asha Rao', email: 'asha@sun.example', admin: true }, perms: ADMIN_PERMS, branches: [main], branch: 'b1',
  modules: { attendance: 'on', shifts: 'on' }, terms: '', trustedUntil: null, subscription: null, contact: null, ...over } as Me)
const nurse = me({ user: { id: 'u2', name: 'Bablu', email: '', admin: false }, perms: [] })
const day = today(), week = mondayOf(day), month = day.slice(0, 7)
const blank: Day = { day, status: 'waiting', in: '', out: '', noOut: false, source: '', mark: '', corrected: false, leave: '', shift: null }
const morning: Shift = { id: 's1', code: 'M', name: 'Morning', starts: '07:00', ends: '15:00', tone: 'sky', active: true }
const night: Shift = { id: 's2', code: 'N', name: 'Night', starts: '23:00', ends: '07:00', tone: 'violet', active: true }
const bablu: Row = { ...blank, status: 'late', in: '09:20', source: 'app', userId: 'u2', code: 'EMP-2', name: 'Bablu', jobType: 'nurse', departmentId: null }
const mita: Row = { ...blank, userId: 'u3', code: 'EMP-3', name: 'Mita', jobType: 'nurse', departmentId: null }
const corr: Correction = { id: 'c1', userId: 'u3', name: 'Mita', day: addDays(day, -1), in: '09:00', out: '17:00', mark: '', wasIn: '', wasOut: '', reason: 'Forgot', status: 'pending', note: '', by: '', at: `${day}T05:00:00Z` }
const casual: LeaveType = { id: 't1', name: 'Casual', paid: true, yearlyDays: 12, carryDays: 0, maxDays: 3, noticeDays: 0, everyDay: false, note: '', active: true }
const leave: Leave = { id: 'l1', userId: 'u2', name: 'Bablu', code: 'EMP-2', jobType: 'nurse', typeId: 't1', type: 'Casual', paid: true, from: addDays(day, 3), to: addDays(day, 4), half: false, days: 2, reason: 'Wedding', status: 'pending', note: '', by: '', at: `${day}T05:00:00Z`, shifts: [], away: [] }
const swap: Swap = { id: 'w1', day: addDays(day, 2), from: 'Bablu', to: 'Mita', fromShift: 'Morning', toShift: 'Night', reason: 'Exam', status: 'agreed', mine: false }
const cells = (plan: string, told = plan) => Array.from({ length: 7 }, (_, i) => (i === 0 ? { plan, told, leave: '' } : { plan: '', told: '', leave: '' }))
const roster: Roster = { monday: week, shifts: [morning, night], holidays: [], changed: 1, canShifts: true, swaps: [swap],
  rows: [{ userId: 'u2', code: 'EMP-2', name: 'Bablu', jobType: 'nurse', cells: cells('s2', '') }, { userId: 'u3', code: 'EMP-3', name: 'Mita', jobType: 'nurse', cells: cells('off') }] }
const mine = { today: blank, open: false, since: null, days: [{ ...blank, day: `${month}-01`, status: 'present' as const, in: '09:00' }], corrections: [] as Correction[] }
const balance = { typeId: 't1', name: 'Casual', paid: true, limited: true, total: 12, carried: 0, adjusted: 0, taken: 2, waiting: 1, left: 9 }
const ok = { status: 204 }

function open(path: string, who = me(), routes: Record<string, any> = {}) {
  window.history.replaceState(null, '', path)
  const s = server('/api/v1/app', {
    'GET /tenant': { body: { name: 'Sun Hospital', slug: 'sun', status: 'live' } }, 'GET /auth/me': { body: who },
    [`GET /attendance?day=${day}`]: { body: { day, rows: [bablu, mita] } }, 'GET /attendance/corrections': { body: { corrections: [corr] } },
    'GET /attendance/rules': { body: { graceMinutes: 15, halfDayMinutes: 270, starts: '09:00', ends: '17:00', weekOff: [0], exemptJobs: [], startsOn: '2026-06-01', canEdit: true } },
    'GET /leave': { body: { requests: [leave] } }, 'GET /leave/types': { body: { types: [casual], canEdit: true } }, 'GET /leave/balances/u2': { body: { year: 2026, balances: [balance] } },
    [`GET /roster?week=${week}`]: { body: roster }, [`GET /me/attendance?month=${month}`]: { body: mine },
    'GET /me/shifts': { body: { days: [{ day: addDays(day, 2), shift: morning, leave: '' }], swaps: [] } }, 'GET /me/leave': { body: { year: 2026, balances: [balance], requests: [leave] } },
    ...routes,
  })
  render(<HospitalApp />)
  return s
}
const bodyOf = (s: ReturnType<typeof server>, route: string) => s.calls.find((c) => c.route === route)?.body

const user = userEvent.setup()
beforeEach(() => { vi.spyOn(window, 'scrollTo').mockImplementation(() => {}); setBranch('b1') })

test('days, weeks, months and shift hours', () => {
  expect(addDays('2026-02-28', 1)).toBe('2026-03-01')
  expect(addMonths('2026-12', 1)).toBe('2027-01')
  expect([weekday('2026-06-15'), weekday('2026-06-14')]).toEqual([0, 6])
  expect(mondayOf('2026-06-14')).toBe('2026-06-08')
  expect([hoursOf(morning), hoursOf(night)]).toEqual([8, 8])
})

test('menu: self-service for everyone, the rest by permission and module', () => {
  const at = (perms: string[], modules: Me['modules']) => visible(MENU, { ...nurse, perms, modules }).map((e) => e.to)
  expect(at([], { attendance: 'on', shifts: 'on' })).toEqual(['/', '/me/attendance', '/me/leave'])
  expect(at(['attendance:read', 'leave:approve', 'shift:manage'], { attendance: 'on' })).toEqual(['/', '/attendance', '/leave', '/me/attendance', '/me/leave'])
  expect(at([], {})).toEqual(['/'])
})

test('no access, and failed then loaded', async () => {
  for (const path of ['/attendance', '/leave', '/shifts']) {
    open(path, nurse)
    await screen.findByText('No access')
    cleanup()
  }
  open('/leave', me(), { 'GET /leave': [fail(500, 'server'), { body: { requests: [leave] } }] })
  await user.click(await screen.findByRole('button', { name: /try again/i }))
  await screen.findByText('Wedding')
})

test('register: filter, then correct a day; the reason is needed', async () => {
  const s = open('/attendance', me(), { 'PUT /attendance/day': [fail(422, 'invalid_input', 'x', { out: 'Too late.' }), ok] })
  await screen.findByText('EMP-3 · Nurse')
  await user.click(screen.getByRole('button', { name: /^1\s*Late/ }))
  expect(screen.queryByText('EMP-3 · Nurse')).toBeNull()
  await user.click(screen.getByRole('button', { name: 'Correct Bablu' }))
  const d = within(await screen.findByRole('dialog'))
  await user.click(d.getByRole('button', { name: 'Save correction' }))
  d.getByText('Say why, in at least 3 characters.')
  expect(s.count('PUT /attendance/day')).toBe(0)
  await user.type(d.getByLabelText(/Reason/), 'Camera')
  await user.click(d.getByRole('button', { name: 'Save correction' }))
  await d.findByText('Too late.')
  await user.dblClick(d.getByRole('button', { name: 'Save correction' }))
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  expect(s.count('PUT /attendance/day')).toBe(2)
  expect(bodyOf(s, 'PUT /attendance/day')).toEqual({ userId: 'u2', day, status: 'auto', in: '09:20', out: '', reason: 'Camera' })
})

test('mark: only people not in yet, and at least one', async () => {
  const s = open('/attendance', me(), { 'POST /attendance/mark': { body: { marked: 1 } } })
  await screen.findByText('EMP-3 · Nurse')
  await user.click(screen.getByRole('button', { name: 'Mark attendance' }))
  const d = within(await screen.findByRole('dialog'))
  expect(d.getAllByRole('checkbox')).toHaveLength(1)
  await user.click(d.getByRole('button', { name: 'Mark present' }))
  d.getByText('Choose at least one person.')
  await user.click(d.getByRole('checkbox', { name: /Mita/ }))
  await user.click(d.getByRole('button', { name: 'Mark present' }))
  await screen.findByText('1 person marked')
  expect(bodyOf(s, 'POST /attendance/mark')).toMatchObject({ day, people: ['u3'] })
})

test('corrections: approve once, and a refusal shows', async () => {
  const s = open('/attendance', me(), { 'POST /attendance/corrections/c1/decide': fail(409, 'month_locked', 'Pay for this month is worked out.') })
  await user.click(await screen.findByRole('button', { name: /Corrections/ }))
  await user.dblClick(await screen.findByRole('button', { name: 'Approve Mita' }))
  await screen.findByText('Pay for this month is worked out.')
  expect(s.count('POST /attendance/corrections/c1/decide')).toBe(1)
  expect(bodyOf(s, 'POST /attendance/corrections/c1/decide')).toEqual({ approve: true, note: '' })
})

test('rules: checked, saved whole, and read-only for HR of one branch', async () => {
  const s = open('/attendance', me(), { 'PUT /attendance/rules': ok })
  await user.click(await screen.findByRole('button', { name: 'Rules' }))
  const grace = await screen.findByLabelText(/Late after/)
  await user.clear(grace)
  await user.type(grace, '1x')
  await user.click(screen.getByRole('button', { name: 'Save' }))
  await screen.findByText('Enter whole minutes.')
  await user.clear(grace)
  await user.type(grace, '30')
  await user.click(screen.getByRole('checkbox', { name: 'Sat' }))
  await user.click(screen.getByRole('checkbox', { name: 'Doctor' }))
  await user.click(screen.getByRole('button', { name: 'Save' }))
  await screen.findByText('Rules saved')
  expect(bodyOf(s, 'PUT /attendance/rules')).toEqual({ graceMinutes: 30, halfDayMinutes: 270, starts: '09:00', ends: '17:00', weekOff: [0, 6], exemptJobs: ['doctor'], startsOn: '2026-06-01' })
  cleanup()
  open('/attendance', me(), { 'GET /attendance/rules': { body: { graceMinutes: 15, halfDayMinutes: 270, starts: '09:00', ends: '17:00', weekOff: [0], exemptJobs: [], startsOn: '2026-06-01', canEdit: false } } })
  await user.click(await screen.findByRole('button', { name: 'Rules' }))
  await screen.findByText('Only HR of every branch can change this.')
  expect(screen.queryByRole('button', { name: 'Save' })).toBeNull()
})

test('leave: a clash asks first; a reject carries its note', async () => {
  const clash = { ...leave, shifts: [{ day: leave.from, name: 'Morning' }] }
  const s = open('/leave', me(), { 'GET /leave': { body: { requests: [clash] } }, 'POST /leave/l1/decide': { body: { schedule: '' } } })
  await screen.findByText(`On the roster: Morning (${showDay(leave.from)})`)
  await user.click(screen.getByRole('button', { name: 'Approve Bablu' }))
  const d = within(await screen.findByRole('dialog'))
  expect(s.count('POST /leave/l1/decide')).toBe(0)
  await user.click(d.getByRole('button', { name: 'Approve' }))
  await waitFor(() => expect(bodyOf(s, 'POST /leave/l1/decide')).toEqual({ approve: true, note: '' }))
  cleanup()
  const r = open('/leave', me(), { 'POST /leave/l1/decide': { body: { schedule: '' } } })
  await user.click(await screen.findByRole('button', { name: 'Reject Bablu' }))
  await user.type(await screen.findByLabelText(/Note to the employee/), 'Too many away')
  await user.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Reject' }))
  await waitFor(() => expect(bodyOf(r, 'POST /leave/l1/decide')).toEqual({ approve: false, note: 'Too many away' }))
})

test('leave policy: a type is checked and saved', async () => {
  const s = open('/leave', me(), { 'PUT /leave/types/t1': [fail(409, 'name_taken', 'That name is used.'), ok] })
  await user.click(await screen.findByRole('button', { name: 'Leave policy' }))
  await user.click(await screen.findByRole('button', { name: 'Edit Casual' }))
  const yearly = screen.getByLabelText(/Days a year/)
  await user.clear(yearly)
  await user.type(yearly, '1.2')
  await user.click(screen.getByRole('button', { name: 'Save' }))
  await screen.findByText('Enter days in steps of a half.')
  await user.clear(yearly)
  await user.click(screen.getByRole('button', { name: 'Save' }))
  await screen.findByText('That name is used.')
  await user.click(screen.getByRole('button', { name: 'Save' }))
  await screen.findByText('Leave type saved')
  expect(bodyOf(s, 'PUT /leave/types/t1')).toEqual({ name: 'Casual', paid: true, yearlyDays: null, carryDays: 0, maxDays: 3, noticeDays: 0, everyDay: false, note: '', active: true })
})

test('balance: pick a person, then adjust a type', async () => {
  const s = open('/leave', me(), { 'PUT /leave/balances/u2': ok })
  await user.click(await screen.findByRole('button', { name: 'Balances' }))
  await user.click(await screen.findByRole('button', { name: 'Save adjustment' }))
  await screen.findByText('Choose a person.')
  await user.selectOptions(screen.getByLabelText(/Employee/), 'u2')
  await screen.findByText('9 of 12 left')
  await user.selectOptions(screen.getByLabelText(/Leave type/), 't1')
  const days = screen.getByLabelText(/Adjustment/)
  await user.clear(days)
  await user.type(days, '-2.5')
  await user.type(screen.getByLabelText(/Reason/), 'Old register')
  await user.click(screen.getByRole('button', { name: 'Save adjustment' }))
  await waitFor(() => expect(bodyOf(s, 'PUT /leave/balances/u2')).toEqual({ typeId: 't1', days: -2.5, reason: 'Old register' }))
})

test('roster: change a cell, decide a swap, publish', async () => {
  const s = open('/shifts', me(), { 'PUT /roster/cell': ok, 'POST /roster/swaps/w1/decide': ok, 'POST /roster/publish': { body: { people: 2 } } })
  const cell = await screen.findByLabelText(`Mita, ${showDay(week)}`)
  screen.getByText('1 change not published')
  expect(screen.getByRole('row', { name: /^Bablu/ }).textContent).toContain('8h')
  await user.selectOptions(cell, 's1')
  await waitFor(() => expect(bodyOf(s, 'PUT /roster/cell')).toEqual({ userId: 'u3', day: week, plan: 's1' }))
  const approve = screen.getByRole('button', { name: 'Approve Bablu' })
  await waitFor(() => expect(approve).toHaveProperty('disabled', false))
  await user.click(approve)
  await screen.findByText('Swap approved')
  const publish = screen.getByRole('button', { name: 'Publish roster' })
  await waitFor(() => expect(publish).toHaveProperty('disabled', false))
  await user.dblClick(publish)
  await screen.findByText('2 people have new shifts')
  expect(s.count('POST /roster/publish')).toBe(1)
})

test('shift types: end and start must differ', async () => {
  const s = open('/shifts', me(), { 'POST /shifts': { status: 201, body: { id: 's9' } } })
  await user.click(await screen.findByRole('button', { name: 'Shift types' }))
  await user.click(await screen.findByRole('button', { name: 'Add shift' }))
  await user.type(screen.getByLabelText(/Short code/), 'lm')
  await user.type(screen.getByLabelText(/^Name/), 'Late morning')
  await user.type(screen.getByLabelText(/Starts/), '11:00')
  await user.type(screen.getByLabelText(/Ends/), '11:00')
  await user.click(screen.getByRole('button', { name: 'Save' }))
  await screen.findByText('Enter a time; start and end must differ.')
  await user.clear(screen.getByLabelText(/Ends/))
  await user.type(screen.getByLabelText(/Ends/), '19:00')
  await user.click(screen.getByRole('button', { name: 'Save' }))
  await waitFor(() => expect(bodyOf(s, 'POST /shifts')).toEqual({ code: 'LM', name: 'Late morning', starts: '11:00', ends: '19:00', tone: 'sky', active: true }))
})

test('my attendance: in, then out, each said and never guessed', async () => {
  const s = open('/me/attendance', nurse, { 'POST /me/attendance': ok,
    [`GET /me/attendance?month=${month}`]: [{ body: mine }, { body: { ...mine, open: true, today: { ...blank, status: 'present', in: '09:00' } } }, { body: { ...mine, today: { ...blank, status: 'present', in: '09:00', out: '17:00' } } }] })
  await user.dblClick(await screen.findByRole('button', { name: 'Check in' }))
  const out = await screen.findByRole('button', { name: 'Check out' })
  expect(s.count('POST /me/attendance')).toBe(1) // the second click didn't check the person out
  await waitFor(() => expect(out).toHaveProperty('disabled', false))
  await user.click(out)
  expect(await screen.findByRole('button', { name: 'Done' })).toHaveProperty('disabled', true)
  expect(s.calls.filter((c) => c.route === 'POST /me/attendance').map((c) => c.body.action)).toEqual(['in', 'out'])
})

test('my attendance: ask for a correction, and a swap', async () => {
  const s = open('/me/attendance', nurse, { 'POST /me/corrections': { status: 201, body: { id: 'c9' } }, 'POST /me/swaps': { status: 201, body: { id: 'w9' } },
    [`GET /me/swaps/options?day=${addDays(day, 2)}`]: { body: { people: [{ id: 'u3', name: 'Mita', shift: 'Night' }] } } })
  await user.click(await screen.findByRole('button', { name: 'Request correction' }))
  await user.click(screen.getByRole('button', { name: 'Send to HR' }))
  screen.getByText('Enter the check-in time.')
  await user.type(screen.getByLabelText(/Actual check-in/), '09:00')
  await user.type(screen.getByLabelText(/Reason/), 'Forgot')
  await user.click(screen.getByRole('button', { name: 'Send to HR' }))
  await waitFor(() => expect(bodyOf(s, 'POST /me/corrections')).toEqual({ day: addDays(day, -1), in: '09:00', out: '', reason: 'Forgot' }))
  await user.click(await screen.findByRole('button', { name: `Swap ${showDay(addDays(day, 2))}` }))
  const ask = await screen.findByRole('button', { name: 'Ask to swap' })
  await user.click(ask)
  screen.getByText('Choose a person.')
  await user.selectOptions(screen.getByLabelText(/Swap with/), 'u3')
  await user.click(ask)
  await waitFor(() => expect(bodyOf(s, 'POST /me/swaps')).toMatchObject({ day: addDays(day, 2), with: 'u3', reason: '' }))
  expect(bodyOf(s, 'POST /me/swaps').key).toMatch(/^[0-9a-f-]{36}$/)
})

test('my attendance without the shifts module doesn’t ask for shifts', async () => {
  const s = open('/me/attendance', { ...nurse, modules: { attendance: 'on' } })
  await screen.findByRole('button', { name: 'Check in' })
  expect(s.count('GET /me/shifts')).toBe(0)
})

test('my leave: a retry keeps its key, and a half day is one day', async () => {
  const s = open('/me/leave', nurse, { 'POST /me/leave': [fail(409, 'leave_overlap', 'You already have leave then.'), { status: 201, body: { id: 'l9', days: 0.5 } }] })
  await screen.findByText('9')
  await user.click(screen.getByRole('button', { name: 'Apply for leave' }))
  const send = await screen.findByRole('button', { name: 'Submit request' })
  await user.click(send)
  screen.getByText('Choose a leave type.')
  await user.selectOptions(screen.getByLabelText(/Leave type/), 't1')
  await user.type(screen.getByLabelText(/^From/), leave.from)
  await user.click(screen.getByRole('switch', { name: 'Half day only' }))
  await user.type(screen.getByLabelText(/Reason/), 'Dentist')
  await user.click(send)
  await screen.findByText('You already have leave then.')
  await user.click(send)
  await waitFor(() => expect(s.count('POST /me/leave')).toBe(2))
  const [a, b] = s.calls.filter((c) => c.route === 'POST /me/leave').map((c) => c.body)
  expect(a).toMatchObject({ typeId: 't1', from: leave.from, to: leave.from, half: true, reason: 'Dentist' })
  expect(b.key).toBe(a.key)
})
