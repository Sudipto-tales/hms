import { cleanup, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, expect, test, vi } from 'vitest'
import { ADMIN_PERMS } from '../../../test/fixtures.ts'
import { fail, server } from '../../../test/server.ts'
import { setBranch } from '../branch.ts'
import HospitalApp from '../HospitalApp.tsx'
import { MENU, visible } from '../menu.ts'
import type { Me } from '../session.ts'
import { pickPlace, qtyOf, type DeptPlace, type ItemRequest, type ShelfItem, type Usage } from './department.ts'

const main = { id: 'b1', name: 'Main', area: '', main: true, active: true }
const me = (over: Partial<Me> = {}): Me => ({ user: { id: 'u1', name: 'Asha Rao', email: 'asha@sun.example', admin: true }, perms: ADMIN_PERMS, branches: [main], branch: 'b1',
  modules: { department_use: 'on', inventory: 'on' }, terms: '', trustedUntil: null, subscription: null, contact: null, ...over } as Me)
const nurse = me({ user: { id: 'u2', name: 'Mita', email: '', admin: false }, perms: ['item:request', 'item:use', 'patient:read'] })
const keeper = me({ user: { id: 'u3', name: 'Hari', email: '', admin: false }, perms: ['item:issue'] })
const ward: DeptPlace = { id: 'w1', branchId: 'b1', branch: 'Main', name: 'Ward B', kind: 'ward', active: true, can: ['item:request', 'item:use', 'stock:view'] }
const lab: DeptPlace = { ...ward, id: 'l1', name: 'Lab', kind: 'lab' }
const store: DeptPlace = { ...ward, id: 's1', name: 'Central store', kind: 'store', can: ['item:issue'] }
const gloves: ShelfItem = { id: 'i1', code: 'GLOVE', name: 'Gloves', strength: '', baseUnit: 'piece', units: [{ name: 'box', perBase: 10 }], chargeable: true, qty: 20 }
const req: ItemRequest = { id: 'r1', number: 'REQ-000001', placeId: 'w1', fromId: 's1', urgent: true, note: 'Night shift', status: 'open', closeReason: '', by: 'Mita', at: '2026-12-16T05:00:00Z',
  lines: [{ itemId: 'i1', item: 'Gloves', unit: 'piece', units: [], qty: 50, issued: 0 }], issues: [] }
const sent: ItemRequest = { ...req, status: 'partial', lines: [{ ...req.lines[0]!, issued: 40 }],
  issues: [{ id: 't1', number: 'TRF-000007', sentAt: '2026-12-16T06:00:00Z', received: false, lines: [{ batchId: 'bt1', item: 'Gloves', batchNo: 'G1', expiry: '2028-01-31', sent: 40, received: null }] }] }
const used: Usage = { id: 'x1', number: 'USE-000001', placeId: 'w1', patientId: 'p1', patient: 'Rahul Das', mrn: 'SUN-000001', note: 'Dressing', by: 'Mita', at: '2026-12-16T07:00:00Z', reversed: false, reverseReason: '',
  lines: [{ item: 'Gloves', unit: 'piece', qty: 2, chargePaise: 2100 }] }

function open(who = me(), routes: Record<string, any> = {}) {
  window.history.replaceState(null, '', '/department')
  const s = server('/api/v1/app', {
    'GET /tenant': { body: { name: 'Sun Hospital', slug: 'sun', status: 'live' } }, 'GET /auth/me': { body: who },
    'GET /department/places': { body: { places: [ward, lab, store] } }, 'GET /department/requests': { body: { requests: [req] } },
    'GET /department/usages': { body: { usages: [used] } },
    'GET /department/shelf?place=w1&q=glo': { body: { items: [gloves] } }, 'GET /department/shelf?place=s1&ids=i1': { body: { items: [gloves] } },
    'GET /patients?q=Rahul&filter=all': { body: { patients: [{ id: 'p1', name: 'Rahul Das', mrn: 'SUN-000001', phone: '3210' }] } },
    ...routes,
  })
  render(<HospitalApp />)
  return s
}

const user = userEvent.setup()
beforeEach(() => { vi.spyOn(window, 'scrollTo').mockImplementation(() => {}); setBranch('b1') })

test('helpers: base units, and the place to start with', () => {
  expect(qtyOf({ count: '3', perBase: 10 })).toBe(30)
  for (const bad of ['', '0', '-1', '1.5', 'x', '12345678']) expect(qtyOf({ count: bad, perBase: 1 })).toBeNaN()
  const far = { ...ward, id: 'w9', branchId: 'b9', name: 'ICU' }
  expect(pickPlace([far, lab, ward], 'b1', { name: 'ward b', kind: 'ward' })).toBe(ward)
  expect(pickPlace([far, ward, lab], 'b1', { kind: 'lab' })).toBe(lab)
  expect(pickPlace([far, ward], 'b1', { name: 'ICU', kind: 'lab' })).toBe(ward) // a same-named ward of another branch is not it
  expect(pickPlace([far], 'b1')).toBe(far)
  expect(pickPlace([], 'b1')).toBeUndefined()
})

test('menu: any one of the item permissions shows the page, only with the module', () => {
  const at = (perms: string[], modules: Me['modules']) => visible(MENU, { ...nurse, perms, modules }).map((e) => e.to)
  expect(at(['item:use'], { department_use: 'on' })).toContain('/department')
  expect(at(['item:issue'], { department_use: 'on' })).toContain('/department')
  expect(at(['lab:read'], { department_use: 'on' })).not.toContain('/department')
  expect(at(['item:use'], {})).not.toContain('/department')
})

test('no access, failed then loaded, and no departments yet', async () => {
  open(me({ ...nurse, perms: ['lab:read'] }))
  await screen.findByText('No access')
  cleanup()
  open(nurse, { 'GET /department/places': [fail(500, 'server'), { body: { places: [ward, store] } }] })
  await user.click(await screen.findByRole('button', { name: /try again/i }))
  await screen.findByText('REQ-000001')
  cleanup()
  open(nurse, { 'GET /department/places': { body: { places: [store] } } })
  await screen.findByText('No departments yet')
})

test('a nurse asks for a box of gloves: checked first, then sent once in pieces', async () => {
  let release!: () => void
  const s = open(nurse, { 'POST /department/requests': () => new Promise((r) => { release = () => r({ status: 201, body: { id: 'r2', number: 'REQ-000002' } }) }) })
  await user.click(await screen.findByRole('button', { name: 'Request items' }))
  const dlg = await screen.findByRole('dialog')
  await user.click(within(dlg).getByRole('button', { name: 'Send request' }))
  expect(within(dlg).getByText('Add at least one item.')).toBeTruthy()
  await user.type(within(dlg).getByLabelText('Find an item'), 'glo')
  await user.click(await within(dlg).findByRole('button', { name: /Gloves/ }))
  const n = within(dlg).getByLabelText('Quantity of Gloves')
  await user.clear(n)
  await user.type(n, '5x')
  await user.click(within(dlg).getByRole('button', { name: 'Send request' }))
  expect(within(dlg).getByText('Enter a whole number above zero.')).toBeTruthy()
  expect(s.count('POST /department/requests')).toBe(0)
  await user.clear(n)
  await user.type(n, '5')
  await user.selectOptions(within(dlg).getByLabelText('Unit of Gloves'), '10')
  await user.click(within(dlg).getByRole('switch', { name: 'Urgent' }))
  await user.dblClick(within(dlg).getByRole('button', { name: 'Send request' }))
  await waitFor(() => expect(s.count('POST /department/requests')).toBe(1))
  expect(s.calls.find((c) => c.route === 'POST /department/requests')!.body).toMatchObject({ placeId: 'w1', fromId: 's1', urgent: true, lines: [{ itemId: 'i1', qty: 50 }] })
  release()
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
})

test('the store issues what it has; the server’s complaint shows under its item', async () => {
  const s = open(keeper, { 'POST /department/requests/r1/issue': [fail(422, 'invalid_input', 'Fix', { 'lines.0.qty': 'There isn’t that much usable stock.' }), { status: 201, body: { transferId: 't1', status: 'partial' } }] })
  expect(await screen.findByText('REQ-000001')).toBeTruthy()
  expect(screen.queryByRole('button', { name: 'Use items' })).toBeNull()
  await user.click(screen.getByRole('button', { name: 'Issue' }))
  const n = await screen.findByLabelText('Quantity of Gloves')
  expect((n as HTMLInputElement).value).toBe('20') // asked 50, 20 in stock
  await user.clear(n)
  await user.type(n, '21')
  await user.click(screen.getByRole('button', { name: 'Issue now' }))
  expect(await screen.findByText('At most 20.')).toBeTruthy()
  await user.clear(n)
  await user.type(n, '20')
  await user.click(screen.getByRole('button', { name: 'Issue now' }))
  expect(await screen.findByText('There isn’t that much usable stock.')).toBeTruthy()
  await user.click(screen.getByRole('button', { name: 'Issue now' }))
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  const sentKeys = s.calls.filter((c) => c.route === 'POST /department/requests/r1/issue').map((c) => c.body.key)
  expect(new Set(sentKeys).size).toBe(1)
})

test('the ward receives an issue; a shortage needs a reason', async () => {
  const s = open(nurse, { 'GET /department/requests': { body: { requests: [sent] } }, 'POST /department/issues/t1/receive': { status: 204 } })
  await user.click(await screen.findByRole('button', { name: 'Receive' }))
  const dlg = await screen.findByRole('dialog')
  const n = within(dlg).getByLabelText('Arrived, Gloves batch G1')
  await user.clear(n)
  await user.type(n, '38')
  await user.click(within(dlg).getByRole('button', { name: 'Receive' }))
  expect(within(dlg).getByText('Say what happened to the missing items.')).toBeTruthy()
  await user.type(within(dlg).getByLabelText('What happened to the rest?', { exact: false }), 'Two torn')
  await user.click(within(dlg).getByRole('button', { name: 'Receive' }))
  await waitFor(() => expect(s.calls.find((c) => c.route === 'POST /department/issues/t1/receive')?.body).toEqual({ lines: [{ batchId: 'bt1', received: 38 }], note: 'Two torn' }))
})

test('using items on a patient: never more than is here, and the charge is told', async () => {
  const s = open(nurse, { 'POST /department/usages': { status: 201, body: { id: 'x2', number: 'USE-000002', chargedPaise: 2100, unpriced: [] } } })
  await user.click(await screen.findByRole('button', { name: 'Use items' }))
  const dlg = await screen.findByRole('dialog')
  await user.type(await within(dlg).findByLabelText('Find an item'), 'glo')
  await user.click(await within(dlg).findByRole('button', { name: /Gloves/ }))
  const n = within(dlg).getByLabelText('Quantity of Gloves')
  await user.clear(n)
  await user.type(n, '21')
  await user.click(within(dlg).getByRole('button', { name: 'Save use' }))
  expect(within(dlg).getByText('Only 20 here.')).toBeTruthy()
  expect(within(dlg).getByText('Choose the patient.')).toBeTruthy()
  await user.clear(n)
  await user.type(n, '2')
  await user.type(within(dlg).getByRole('searchbox', { name: /Patient/ }), 'Rahul')
  await user.click(await within(dlg).findByRole('button', { name: /Rahul Das/ }))
  await user.click(within(dlg).getByRole('button', { name: 'Save use' }))
  expect(await screen.findByText(/₹21(\.00)? added to the patient’s charges/)).toBeTruthy()
  expect(s.calls.find((c) => c.route === 'POST /department/usages')!.body).toMatchObject({ placeId: 'w1', patientId: 'p1', lines: [{ itemId: 'i1', qty: 2 }] })
})

test('reversing a use needs a reason; a billed one says so', async () => {
  const s = open(nurse, { 'POST /department/usages/x1/reverse': fail(409, 'already_billed', 'This is already on an issued bill.') })
  await user.click(await screen.findByRole('button', { name: /Used items/ }))
  await user.click(await screen.findByRole('button', { name: 'Reverse USE-000001' }))
  await user.click(screen.getByRole('button', { name: 'Reverse' }))
  expect(screen.getByText('Say why, in a few words.')).toBeTruthy()
  expect(s.count('POST /department/usages/x1/reverse')).toBe(0)
  await user.type(screen.getByLabelText('Reason', { exact: false }), 'Wrong patient')
  await user.click(screen.getByRole('button', { name: 'Reverse' }))
  expect(await screen.findByText('This is already on an issued bill.')).toBeTruthy()
})

test('the usage report totals cost and charges', async () => {
  const s = open(me({ user: { id: 'u4', name: 'Accounts', email: '', admin: false }, perms: ['stock:view'] }))
  const day = new Date().toLocaleDateString('en-CA')
  s.set(`GET /department/report?from=${day.slice(0, 8)}01&to=${day}`, { body: { rows: [
    { placeId: 'w1', itemId: 'i1', item: 'Gloves', unit: 'piece', qty: 12, onPatients: 2, costPaise: 6000, chargedPaise: 2100 },
    { placeId: 'l1', itemId: 'i1', item: 'Gloves', unit: 'piece', qty: 8, onPatients: 0, costPaise: 4000, chargedPaise: 0 }] } })
  expect(await screen.findByText(/₹100(\.00)?$/)).toBeTruthy()
  expect(screen.getByText('Ward B')).toBeTruthy()
  expect(s.count('GET /department/requests')).toBe(0)
})
