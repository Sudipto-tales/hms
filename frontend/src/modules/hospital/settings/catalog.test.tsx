import { fireEvent, render, screen, within } from '@testing-library/react'
import { beforeEach, expect, test, vi } from 'vitest'
import { fail, server } from '../../../test/server.ts'
import HospitalApp from '../HospitalApp.tsx'
import type { Me } from '../session.ts'
import { importProblems } from './settings.ts'
import { ADMIN_PERMS } from '../../../test/fixtures.ts'

const me = (over: Partial<Me> = {}): Me => ({ user: { id: 'u1', name: 'Asha Rao', email: 'asha@sun.example', admin: true }, perms: ADMIN_PERMS, modules: {}, terms: '', trustedUntil: null, subscription: null, contact: null, ...over })
const branches = { branches: [{ id: 'b1', name: 'Main', area: 'Park Street', main: true, active: true }, { id: 'b2', name: 'Salt Lake', area: 'Sector V', main: false, active: true }], limit: 2 }
const cardio = { id: 'd1', branchId: 'b1', name: 'Cardiology', location: 'OPD 2', clinical: true, headId: 'u1', active: true, services: ['ECG', 'Echo'] }
const stores = { id: 'd2', branchId: 'b1', name: 'Stores', location: '', clinical: false, headId: null, active: false, services: [] }
const deps = { departments: [cardio, stores, { ...cardio, id: 'd3', branchId: 'b2', name: 'Pediatrics', services: [] }], people: [{ id: 'u1', name: 'Asha Rao' }] }
const tax = { rules: [{ id: 't1', service: 'Consultation', code: '9993', exempt: true, rateBp: 0 }], invoicePrefix: 'INV-', rounding: 'rupee', fyStart: 4, reviewed: true }
const ecg = { id: 'p1', code: 'ECG', name: 'ECG', departmentId: 'd1', taxRuleId: 't1', pricePaise: 125050, branchPaise: null, active: true }

function open(path: string, routes: Record<string, any> = {}, who = me()) {
  window.history.replaceState(null, '', path)
  const s = server('/api/v1/app', {
    'GET /tenant': { body: { name: 'Sun Hospital', slug: 'sun', status: 'live' } }, 'GET /auth/me': { body: who }, 'GET /setup': { body: { steps: [] } },
    'GET /settings/branches': { body: branches }, 'GET /settings/departments': { body: deps }, 'GET /settings/tax': { body: tax }, ...routes,
  })
  render(<HospitalApp />)
  return s
}

beforeEach(() => { vi.spyOn(window, 'scrollTo').mockImplementation(() => {}) })

test('import problems read in row order', () => {
  expect(importProblems({ '3.price': 'p', '1.file': 'f', '3.code': 'c', '10.tax': 't' })).toEqual([
    { row: 1, column: 'file', problem: 'f' }, { row: 3, column: 'code', problem: 'c' }, { row: 3, column: 'price', problem: 'p' }, { row: 10, column: 'tax', problem: 't' },
  ])
})

test('departments show per branch, filter by type, and show head and services', async () => {
  open('/departments')
  await screen.findByText('Cardiology')
  screen.getByText('Asha Rao')
  screen.getByText('Echo')
  expect(screen.queryByText('Pediatrics')).toBeNull()
  fireEvent.click(screen.getByRole('button', { name: /Support/ }))
  expect(screen.queryByText('Cardiology')).toBeNull()
  screen.getByText('Stores')
  fireEvent.change(screen.getByLabelText('Branch'), { target: { value: 'b2' } })
  fireEvent.click(screen.getByRole('button', { name: /All/ }))
  await screen.findByText('Pediatrics')
})

test('adding a department sends the branch, and a taken name lands on the name field', async () => {
  const s = open('/departments', { 'POST /settings/departments': [fail(409, 'department_exists', 'This branch already has a department with this name.'), { status: 201, body: { department: {} } }] })
  fireEvent.click(await screen.findByRole('button', { name: 'Add department' }))
  const dialog = await screen.findByRole('dialog')
  fireEvent.click(within(dialog).getByRole('button', { name: 'Add department' }))
  within(dialog).getByText('This is required.')
  fireEvent.change(within(dialog).getByLabelText(/^Name/), { target: { value: 'Cardiology' } })
  fireEvent.change(within(dialog).getByLabelText('Type'), { target: { value: 'support' } })
  fireEvent.click(within(dialog).getByRole('button', { name: 'Add department' }))
  await within(dialog).findByText('This branch already has a department with this name.')
  fireEvent.change(within(dialog).getByLabelText(/^Name/), { target: { value: 'Neurology' } })
  fireEvent.click(within(dialog).getByRole('button', { name: 'Add department' }))
  await screen.findByText('Department added')
  expect(s.calls.filter((c) => c.route === 'POST /settings/departments')[1].body).toEqual({ branchId: 'b1', name: 'Neurology', location: '', clinical: false, headId: '' })
})

test('the active switch keeps the rest of the department as it was', async () => {
  const s = open('/departments', { 'PUT /settings/departments/d1': { body: {} } })
  fireEvent.click(await screen.findByRole('switch', { name: 'Active: Cardiology' }))
  await screen.findByText('Department paused')
  expect(s.calls.find((c) => c.route === 'PUT /settings/departments/d1')?.body).toEqual({ name: 'Cardiology', location: 'OPD 2', clinical: true, headId: 'u1', active: false })
})

test('staff have no departments page', async () => {
  open('/departments', {}, me({ user: { id: 'u2', name: 'Ravi', email: 'r@sun.example', admin: false }, perms: [] }))
  await screen.findByText('No access')
  expect(screen.queryByRole('link', { name: 'Departments' })).toBeNull()
})

test('prices wait for a saved tax list', async () => {
  open('/settings?tab=prices', { 'GET /settings/tax': { body: { ...tax, reviewed: false } } })
  await screen.findByText(/Check and save your tax list first/)
  expect(screen.queryByRole('button', { name: 'Add service' })).toBeNull()
})

test('a branch’s own price shows beside the main one; editing sends price in paise and the branch price', async () => {
  const s = open('/settings?tab=prices', {
    'GET /settings/tariffs?branch=b1': { body: { tariffs: [ecg] } },
    'GET /settings/tariffs?branch=b2': { body: { tariffs: [{ ...ecg, branchPaise: 130000 }] } },
    'PUT /settings/tariffs/p1': { status: 204 }, 'PUT /settings/tariffs/p1/branches/b2': { status: 204 },
  })
  await screen.findByText('ECG', { selector: 'span.font-medium' })
  screen.getByText('Same')
  fireEvent.change(screen.getByLabelText('Branch'), { target: { value: 'b2' } })
  await screen.findByText('₹1,300')
  fireEvent.click(screen.getByRole('button', { name: 'Edit ECG' }))
  const dialog = await screen.findByRole('dialog')
  expect(within(dialog).getByLabelText(/^Code/)).toHaveProperty('readOnly', true)
  fireEvent.change(within(dialog).getByLabelText(/^Price \(₹\)/), { target: { value: '1,300.5' } })
  fireEvent.change(within(dialog).getByLabelText('Price at Salt Lake (₹)'), { target: { value: '' } })
  fireEvent.click(within(dialog).getByRole('button', { name: 'Save' }))
  await screen.findByText('Service saved')
  expect(s.calls.find((c) => c.route === 'PUT /settings/tariffs/p1')?.body).toEqual({ name: 'ECG', departmentId: 'd1', taxRuleId: 't1', pricePaise: 130050, active: true })
  expect(s.calls.find((c) => c.route === 'PUT /settings/tariffs/p1/branches/b2')?.body).toEqual({ pricePaise: null })
})

test('a bad price is caught here; a taken code lands on the code field', async () => {
  const s = open('/settings?tab=prices', {
    'GET /settings/tariffs?branch=b1': { body: { tariffs: [] } },
    'POST /settings/tariffs': fail(409, 'code_exists', 'Another service already has this code.'),
  })
  await screen.findByText('No services yet. Add one or import a CSV.')
  fireEvent.click(screen.getByRole('button', { name: 'Add service' }))
  const dialog = await screen.findByRole('dialog')
  fireEvent.change(within(dialog).getByLabelText(/^Code/), { target: { value: 'ecg' } })
  fireEvent.change(within(dialog).getByLabelText(/^Service type/), { target: { value: 'ECG' } })
  fireEvent.change(within(dialog).getByLabelText(/^Price \(₹\)/), { target: { value: '12.345' } })
  fireEvent.click(within(dialog).getByRole('button', { name: 'Add service' }))
  within(dialog).getByText('Enter rupees, like 500 or 499.50.')
  expect(s.count('POST /settings/tariffs')).toBe(0)
  fireEvent.change(within(dialog).getByLabelText(/^Price \(₹\)/), { target: { value: '500' } })
  fireEvent.click(within(dialog).getByRole('button', { name: 'Add service' }))
  await within(dialog).findByText('Another service already has this code.')
  expect(s.calls[s.calls.length - 1].body.code).toBe('ECG')
})

test('a refused import lists every problem; nothing else happens', async () => {
  open('/settings?tab=prices', {
    'GET /settings/tariffs?branch=b1': { body: { tariffs: [ecg] } },
    'POST /settings/tariffs.csv': fail(422, 'csv_invalid', 'Nothing was imported: 2 problems to fix.', { '3.price': 'Enter rupees.', '2.code': 'Same code as row 1.' }),
  })
  await screen.findByText('Same')
  const input = screen.getByLabelText('Import CSV', { selector: 'input' })
  fireEvent.change(input, { target: { files: [new File(['code,name\n'], 'prices.csv', { type: 'text/csv' })] } })
  const alert = await screen.findByRole('alert')
  within(alert).getByText('Nothing was imported: 2 problems to fix.')
  const rows = within(alert).getAllByRole('listitem').map((li) => li.textContent)
  expect(rows).toEqual(['Row 2 · code: Same code as row 1.', 'Row 3 · price: Enter rupees.'])
})

test('a file over 1 MB is refused before sending', async () => {
  const s = open('/settings?tab=prices', { 'GET /settings/tariffs?branch=b1': { body: { tariffs: [] } } })
  await screen.findByText('No services yet. Add one or import a CSV.')
  const big = new File(['x'.repeat((1 << 20) + 1)], 'big.csv', { type: 'text/csv' })
  fireEvent.change(screen.getByLabelText('Import CSV', { selector: 'input' }), { target: { files: [big] } })
  await screen.findByText('The file is over 1 MB. Split it into smaller files.')
  expect(s.count('POST /settings/tariffs.csv')).toBe(0)
})
