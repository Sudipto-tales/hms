import { cleanup, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, expect, test, vi } from 'vitest'
import { today } from '../../../lib/money.ts'
import { ADMIN_PERMS } from '../../../test/fixtures.ts'
import { fail, server } from '../../../test/server.ts'
import { setBranch } from '../branch.ts'
import HospitalApp from '../HospitalApp.tsx'
import { addMonths } from '../hr/hr.ts'
import { MENU, visible } from '../menu.ts'
import type { Me } from '../session.ts'
import { firstMonth, limits, startMonths, tableError, wholeRupees, type Detail, type Line, type Month, type Person, type Rates } from './payroll.ts'

const main = { id: 'b1', name: 'Main', area: '', main: true, active: true }
const me = (over: Partial<Me> = {}): Me => ({ user: { id: 'u1', name: 'Asha Rao', email: 'asha@sun.example', admin: true }, perms: ADMIN_PERMS, branches: [main], branch: 'b1',
  modules: { payroll: 'on' }, terms: '', trustedUntil: null, subscription: null, contact: null, ...over } as Me)
const hr = me({ user: { id: 'u9', name: 'Meera', email: '', admin: false } })
const nurse = me({ user: { id: 'u2', name: 'Bablu', email: '', admin: false }, perms: [] })
const now = today().slice(0, 7)
const bablu: Line = { userId: 'u2', code: 'EMP-2', name: 'Bablu', jobType: 'nurse', days: 30, lopHalves: 4, absentHalves: 2, countedHalves: 4, reason: '', basic: 800000, hra: 200000, special: 150000, gross: 1150000,
  lop: 76600, earned: 1073400, pf: 89600, esi: 8100, pt: 11000, tds: 0, net: 964700, employerPf: 89600, employerEsi: 34900, pan: 'ABCPK1234F', uan: '', esiNo: '', bankName: 'SBI', last4: '5678' }
const mita: Line = { ...bablu, userId: 'u3', code: 'EMP-3', name: 'Mita', lopHalves: 0, lop: 0, net: 1035300, last4: '', bankName: '' }
const month: Month = { month: '2026-06', status: 'draft', runs: [{ month: '2026-05', status: 'published' }], next: ['2026-06'], processed: null, approved: null, published: null, sameBy: false,
  everywhere: ['payroll:process', 'payroll:approve', 'payslip:publish'], attendance: true, reviewedBy: '', lines: [bablu, mita], skipped: [{ userId: 'u4', code: 'EMP-4', name: 'Ravi', why: 'no_salary' }] }
const person: Person = { userId: 'u2', code: 'EMP-2', name: 'Bablu', jobType: 'nurse', employed: true, salary: { from: '2026-04', basic: 800000, hra: 200000, special: 150000, pf: true, esi: true, updatedAt: '' }, hasPan: true, last4: '5678', lastDay: '' }
const detail: Detail = { code: 'EMP-2', name: 'Bablu', joined: '2024-01-10', employed: true, from: '', year: 2026, history: [person.salary!],
  profile: { pan: 'ABCPK1234F', uan: '', esiNo: '', bankName: 'SBI', ifsc: 'SBIN0001234', last4: '5678', lastDay: '', openingGross: 0, openingTds: 0 } }
const rates: Rates = { pfOn: true, pfEmployee: 1200, pfEmployer: 1200, pfCap: 1500000, esiOn: true, esiEmployee: 75, esiEmployer: 325, esiCap: 2100000, ptOn: true, pt: [{ upTo: 1000000, amount: 0 }, { upTo: 0, amount: 20000 }],
  tdsOn: true, tds: [{ upTo: 40000000, rate: 0 }, { upTo: 0, rate: 3000 }], stdDeduction: 7500000, rebateUpTo: 120000000, surcharge: [{ upTo: 0, rate: 0 }], cess: 400 }
const ok = { status: 204 }

function open(path: string, who = me(), routes: Record<string, any> = {}) {
  window.history.replaceState(null, '', path)
  const s = server('/api/v1/app', {
    'GET /tenant': { body: { name: 'Sun Hospital', slug: 'sun', status: 'live' } }, 'GET /auth/me': { body: who },
    'GET /payroll': { body: month }, 'GET /salaries': { body: { people: [person, { ...person, userId: 'u4', code: 'EMP-4', name: 'Ravi', salary: null, last4: '', hasPan: false }] } },
    'GET /salaries/u2': { body: detail }, 'GET /payroll/settings': { body: { rates, reviewedBy: '', reviewedOn: '', canEdit: true } },
    'GET /me/payslips': { body: { slips: [{ ...bablu, month: '2026-06' }, { ...bablu, month: '2026-05', net: 100000 }] } }, ...routes,
  })
  render(<HospitalApp />)
  return s
}
const bodyOf = (s: ReturnType<typeof server>, route: string) => s.calls.find((c) => c.route === route)?.body
const user = userEvent.setup()
const button = (name: string | RegExp) => screen.findByRole('button', { name })
const dialog = () => within(screen.getByRole('dialog'))
beforeEach(() => { vi.spyOn(window, 'scrollTo').mockImplementation(() => {}); setBranch('b1') })

test('months, money and tables', () => {
  expect(startMonths('2026-06', '2026-07')[0]).toBe('2026-07')
  expect(startMonths('2026-06', '')).toHaveLength(25)
  expect(firstMonth('2026-06', { from: '', history: [] })).toBe('2026-04')
  expect(firstMonth('2026-06', { from: '2026-07', history: [person.salary!] })).toBe('2026-07')
  expect(firstMonth('2026-06', { from: '2026-05', history: [person.salary!] })).toBe('2026-06')
  expect([wholeRupees('1,500'), wholeRupees(''), wholeRupees('1.5'), wholeRupees('-1')]).toEqual([150000, 0, Number.NaN, Number.NaN])
  const rows = (...r: [string, string][]) => r.map(([upTo, value]) => ({ upTo, value }))
  expect(tableError(rows(['100', '0'], ['', '5']), wholeRupees, 1000)).toBe('')
  expect(tableError(rows(['200', '0'], ['100', '1'], ['', '5']), wholeRupees, 1000)).toBe('rising')
  expect(tableError(rows(['', '0'], ['', '5']), wholeRupees, 1000)).toBe('rising')
  expect(tableError(rows(['100', 'x'], ['', '5']), wholeRupees, 1000)).toBe('value')
  expect(tableError(rows(['', '11']), wholeRupees, 1000)).toBe('value')
  expect(limits(rows(['100', '0'], ['999', '5']))).toEqual([10000, 0])
})

test('menu: payslips for everyone, payroll by permission', () => {
  const at = (perms: string[], modules: Me['modules']) => visible(MENU, { ...nurse, perms, modules }).map((e) => e.to)
  expect(at([], { payroll: 'on' })).toEqual(['/', '/me/payslips'])
  expect(at(['payroll:read'], { payroll: 'on' })).toEqual(['/', '/payroll', '/salaries', '/me/payslips'])
  expect(at(['payroll:read'], {})).toEqual(['/'])
})

test('no access, and failed then loaded', async () => {
  for (const path of ['/payroll', '/salaries', '/payroll/settings']) {
    open(path, nurse)
    await screen.findByText('No access')
    cleanup()
  }
  open('/payroll', me(), { 'GET /payroll': [fail(500, 'server'), { body: month }] })
  await user.click(await screen.findByRole('button', { name: /try again/i }))
  await screen.findByText('Mita')
})

test('review: figures, who is left out, and processing what was shown, once', async () => {
  const s = open('/payroll', me(), { 'POST /payroll/2026-06/process': [fail(409, 'pay_changed', 'The figures changed.'), ok] })
  await screen.findByText('June 2026 · 2 employees')
  expect(screen.getByText('₹23,000')).toBeTruthy()
  expect(screen.getByText('28/30')).toBeTruthy()
  expect(screen.getByText(/not in this run: Ravi/)).toBeTruthy()
  expect(screen.getByText(/not in the bank file: Mita/)).toBeTruthy()
  expect(screen.getByText(/haven’t been checked by your accountant/)).toBeTruthy()
  await user.click(await button('Process payroll'))
  expect(dialog().getByText(/2 employees, ₹20,000 to pay/)).toBeTruthy()
  await user.dblClick(dialog().getByRole('button', { name: 'Process payroll' }))
  await dialog().findByText('The figures changed.')
  expect(s.count('POST /payroll/2026-06/process')).toBe(1)
  expect(bodyOf(s, 'POST /payroll/2026-06/process')).toEqual({ people: 2, net: 2000000 })
  await waitFor(() => expect(s.count('GET /payroll')).toBe(2)) // the page catches up after a refusal
  await user.click(dialog().getByRole('button', { name: 'Process payroll' }))
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
})

test('each step shows only to who may take it', async () => {
  const at = async (who: Me, over: Partial<Month>) => {
    open('/payroll', who, { 'GET /payroll': { body: { ...month, ...over } } })
    await screen.findByText('June 2026 · 2 employees')
    const seen = ['Process payroll', 'Approve', 'Publish payslips', 'Send back', 'Bank file'].filter((name) => screen.queryByRole('button', { name }))
    const told = ['Waiting for approval', 'Someone else must approve', 'Published to My Payslips'].filter((x) => screen.queryByText(x))
    cleanup()
    return [...seen, ...told]
  }
  expect(await at(hr, {})).toEqual(['Process payroll'])
  expect(await at(hr, { everywhere: [] })).toEqual([])
  expect(await at(hr, { status: 'processed', sameBy: true })).toEqual(['Send back', 'Someone else must approve'])
  expect(await at(me(), { status: 'processed', sameBy: true })).toEqual(['Approve', 'Send back'])
  expect(await at({ ...hr, perms: ['payroll:read', 'payroll:process'] }, { status: 'processed' })).toEqual(['Send back', 'Waiting for approval'])
  expect(await at(hr, { status: 'approved' })).toEqual(['Publish payslips', 'Send back', 'Bank file'])
  expect(await at(hr, { status: 'published' })).toEqual(['Bank file', 'Published to My Payslips'])
  expect(await at({ ...hr, perms: ['payroll:read'] }, { status: 'published' })).toEqual(['Published to My Payslips'])
})

test('publish, send back with a reason, and the bank file', async () => {
  const saved = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})
  Object.assign(URL, { createObjectURL: () => 'blob:x', revokeObjectURL: () => {} })
  const s = open('/payroll', me(), { 'GET /payroll': { body: { ...month, status: 'approved' } }, 'POST /payroll/2026-06/publish': ok, 'POST /payroll/2026-06/back': ok, 'GET /payroll/2026-06/bank': { body: {} } })
  await user.click(await button('Publish payslips'))
  await user.dblClick(dialog().getByRole('button', { name: 'Publish payslips' }))
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  expect(s.count('POST /payroll/2026-06/publish')).toBe(1)
  await user.click(await button('Send back'))
  await user.click(dialog().getByRole('button', { name: 'Send back' }))
  expect(s.count('POST /payroll/2026-06/back')).toBe(0)
  await user.type(dialog().getByLabelText(/Reason/), 'Wrong leave')
  await user.click(dialog().getByRole('button', { name: 'Send back' }))
  await waitFor(() => expect(bodyOf(s, 'POST /payroll/2026-06/back')).toEqual({ reason: 'Wrong leave' }))
  await user.click(await button('Bank file'))
  await waitFor(() => expect(saved).toHaveBeenCalledTimes(1))
})

test('unpaid days: checked, saved, and back to attendance', async () => {
  const s = open('/payroll', me(), { 'GET /payroll': { body: { ...month, lines: [{ ...bablu, reason: 'Camp' }] } }, 'PUT /payroll/lop': ok })
  await user.click(await button('Change the unpaid days of Bablu'))
  const days = dialog().getByLabelText(/Unpaid days/)
  for (const bad of ['31', '1.3', 'x', '-1']) {
    await user.clear(days)
    await user.type(days, bad)
    await user.click(dialog().getByRole('button', { name: 'Save' }))
    dialog().getByText('Enter 0 to 30 days, in halves.')
  }
  expect(s.count('PUT /payroll/lop')).toBe(0)
  await user.clear(days)
  await user.type(days, '1.5')
  await user.click(dialog().getByRole('button', { name: 'Save' }))
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  expect(bodyOf(s, 'PUT /payroll/lop')).toEqual({ month: '2026-06', userId: 'u2', halves: 3, reason: 'Camp' })
  await user.click(await button('Change the unpaid days of Bablu'))
  await user.click(dialog().getByRole('button', { name: 'Use the count from attendance' }))
  await waitFor(() => expect(s.calls.filter((c) => c.route === 'PUT /payroll/lop').at(-1)?.body).toEqual({ month: '2026-06', userId: 'u2', halves: null, reason: '' }))
})

test('a salary: missing first, checked, saved as paise', async () => {
  const s = open('/salaries', me(), { 'PUT /salaries/u2': [fail(409, 'month_paid', 'Already worked out.'), ok] })
  await user.click(await button(/^No salary/))
  expect(screen.queryByRole('button', { name: 'Salary of Bablu' })).toBeNull()
  await user.click(await button(/^All/))
  await user.click(await button('Salary of Bablu'))
  const basic = await screen.findByLabelText(/^Basic/)
  expect((screen.getByLabelText('From') as HTMLSelectElement).value).toBe(now)
  await user.clear(basic)
  await user.click(dialog().getByRole('button', { name: 'Save' }))
  dialog().getByText('Enter whole rupees, above zero.')
  await user.type(basic, '9,000')
  dialog().getByText('₹12,500')
  await user.click(dialog().getByRole('button', { name: 'Save' }))
  await dialog().findByText('Already worked out.')
  expect(bodyOf(s, 'PUT /salaries/u2')).toEqual({ from: now, basic: 900000, hra: 200000, special: 150000, pf: true, esi: true })
  await user.selectOptions(screen.getByLabelText('From'), addMonths(now, 1))
  await user.dblClick(dialog().getByRole('button', { name: 'Save' }))
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  expect(s.count('PUT /salaries/u2')).toBe(2)
})

test('nobody edits their own pay, except an admin', async () => {
  open('/salaries', { ...hr, user: { ...hr.user, id: 'u2' } })
  await button('Salary of Ravi')
  expect(screen.queryByRole('button', { name: 'Salary of Bablu' })).toBeNull()
})

test('tax and bank details: every field checked, the saved account kept', async () => {
  const s = open('/salaries', me(), { 'PUT /salaries/u2/profile': ok })
  await user.click(await button('Tax and bank details of Bablu'))
  const fill = async (label: string | RegExp, value: string) => { const x = await screen.findByLabelText(label); await user.clear(x); if (value) await user.type(x, value) }
  await fill('PAN', 'ABC'); await fill('UAN', '12'); await fill('ESI number', '1'); await fill('Bank', ''); await fill('IFSC', 'SBI'); await fill('Account number', '12')
  await fill(/Already paid this year/, '1.5'); await fill(/Income tax already cut/, 'x')
  await user.click(dialog().getByRole('button', { name: 'Save' }))
  expect(dialog().getAllByRole('textbox').filter((x) => x.getAttribute('aria-invalid') === 'true')).toHaveLength(8)
  await fill('PAN', 'abcpk1234f'); await fill('UAN', ''); await fill('ESI number', ''); await fill('Bank', 'HDFC'); await fill('IFSC', 'HDFC0001234'); await fill('Account number', '30012345678')
  await fill(/Already paid this year/, '100'); await fill(/Income tax already cut/, '200')
  await user.click(dialog().getByRole('button', { name: 'Save' }))
  dialog().getByText('The two account numbers differ.')
  dialog().getByText('Tax can’t be more than the pay.')
  expect(s.count('PUT /salaries/u2/profile')).toBe(0)
  await fill('Account number', ''); await fill(/Income tax already cut/, '10')
  await user.click(dialog().getByRole('button', { name: 'Save' }))
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  expect(bodyOf(s, 'PUT /salaries/u2/profile')).toEqual({ pan: 'abcpk1234f', uan: '', esiNo: '', bankName: 'HDFC', ifsc: 'HDFC0001234', account: '', lastDay: '', openingGross: 10000, openingTds: 1000 })
})

test('rates: what was loaded goes back unchanged, once', async () => {
  const s = open('/payroll/settings', me(), { 'PUT /payroll/settings': ok })
  const save = await button('Save')
  expect(save).toHaveProperty('disabled', true)
  await user.click(screen.getByRole('switch', { name: 'ESI' }))
  await user.dblClick(save)
  await waitFor(() => expect(bodyOf(s, 'PUT /payroll/settings')).toEqual({ rates: { ...rates, esiOn: false }, reviewedBy: '', reviewedOn: '' }))
  expect(s.count('PUT /payroll/settings')).toBe(1)
})

test('rates: bad rows are refused', async () => {
  const s = open('/payroll/settings', me(), { 'PUT /payroll/settings': ok })
  const save = await button('Save')
  await user.click(await button('Add a row to Monthly pay and tax'))
  await user.type(screen.getByLabelText('Checked by'), 'R. Sen')
  await user.click(save)
  screen.getByText('Each limit must be whole rupees and above the one before it.')
  screen.getByText('Enter when it was checked.')
  await user.click(await button('Remove row 2 of Monthly pay and tax'))
  await user.type(screen.getByLabelText('Checked on'), '2026-06-01')
  await user.click(save)
  await waitFor(() => expect(s.calls.filter((c) => c.route === 'PUT /payroll/settings').at(-1)?.body).toEqual({ rates, reviewedBy: 'R. Sen', reviewedOn: '2026-06-01' }))
})

test('rates are read-only without the permission everywhere', async () => {
  open('/payroll/settings', hr, { 'GET /payroll/settings': { body: { rates, reviewedBy: 'R. Sen', reviewedOn: '2026-06-01', canEdit: false } } })
  await screen.findByText(/Only someone who runs payroll for every branch/)
  expect(screen.queryByRole('button', { name: 'Save' })).toBeNull()
})

test('my payslips: newest first, pick another, print', async () => {
  const print = vi.spyOn(window, 'print').mockImplementation(() => {})
  open('/me/payslips', nurse)
  await screen.findByText('Nine Thousand Six Hundred Forty Seven Rupees only')
  await user.click(await button(/May 2026/))
  screen.getByText('One Thousand Rupees only')
  await user.click(await button('Print or save as PDF'))
  expect(print).toHaveBeenCalledTimes(1)
  cleanup()
  open('/me/payslips', nurse, { 'GET /me/payslips': { body: { slips: [] } } })
  await screen.findByText('No payslips')
})
