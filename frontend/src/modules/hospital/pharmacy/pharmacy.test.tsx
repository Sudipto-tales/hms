import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, expect, test, vi } from 'vitest'
import { fail, server } from '../../../test/server.ts'
import HospitalApp from '../HospitalApp.tsx'
import { MENU, visible } from '../menu.ts'
import type { Me } from '../session.ts'
import { setBranch } from '../branch.ts'
import { cartTotals, fefo, lineMoney, qtyOf, type ShelfItem } from './pharmacy.ts'

const main = { id: 'b1', name: 'Main', area: '', main: true, active: true }
const me = (over: Partial<Me> = {}): Me => ({ user: { id: 'u1', name: 'Counter 1', email: 'c1@sun.example', admin: false },
  perms: ['pharmacy:manage', 'pos:sell', 'pos:return', 'schedule_h:read'], branches: [main], branch: 'b1', modules: { pos: 'on', dispense: 'on', schedh: 'on' },
  terms: '', trustedUntil: null, subscription: null, contact: null, ...over } as Me)
const counter = { id: 'ph1', name: 'Main Pharmacy', branchId: 'b1', locationId: 'l1', status: 'active', own: true }
const item = (over: Partial<ShelfItem> = {}): ShelfItem => ({ id: 'i1', code: 'DOLO', name: 'Dolo 650', generic: 'Paracetamol', manufacturer: 'Micro Labs', strength: '650 mg',
  form: 'Tablet', schedule: 'otc', barcode: '8901', baseUnit: 'tablet', gstBp: 500, units: [{ name: 'strip', perBase: 10 }], qty: 30,
  batches: [{ id: 'bA', no: 'SOON', expiry: '2027-06-30', qty: 10, mrpE4: 30000 }, { id: 'bB', no: 'LATE', expiry: '2028-06-30', qty: 20, mrpE4: 35000 }], ...over })
const azee = item({ id: 'i2', name: 'Azee 500', schedule: 'h', barcode: '', gstBp: 1200, qty: 5, batches: [{ id: 'bC', no: 'AZ1', expiry: '2027-06-30', qty: 5, mrpE4: 2000000 }] })

function open(routes: Record<string, any> = {}, who = me()) {
  window.history.replaceState(null, '', '/pharmacy')
  const s = server('/api/v1/app', {
    'GET /tenant': { body: { name: 'Sun Hospital', slug: 'sun', status: 'live' } }, 'GET /auth/me': { body: who },
    'GET /pharmacy/counters': { body: { pharmacies: [counter] } },
    'GET /pharmacy/shelf?pharmacy=ph1&q=': { body: { items: [item(), azee] } },
    'GET /pharmacy/shelf?pharmacy=ph1&q=dolo': { body: { items: [item()] } },
    'GET /pharmacy/held?pharmacy=ph1': { body: { held: [] } },
    ...routes,
  })
  render(<HospitalApp />)
  return s
}

const user = userEvent.setup()
beforeEach(() => { vi.spyOn(window, 'scrollTo').mockImplementation(() => {}); setBranch('b1'); localStorage.clear() })

test('money matches the server: GST is inside the MRP', () => {
  expect(lineMoney(10, 21000, 0, 1200)).toEqual({ gross: 2100, discount: 0, amount: 2100, taxable: 1875, tax: 225 })
  expect(lineMoney(1, 1000000, 1000, 500)).toEqual({ gross: 10000, discount: 1000, amount: 9000, taxable: 8571, tax: 429 })
  expect(lineMoney(7, 33333, 0, 1800)).toEqual({ gross: 2333, discount: 0, amount: 2333, taxable: 1977, tax: 356 })
})

test('earliest expiry first, and two lines of one item share its batches', () => {
  expect(fefo(item().batches, 12).parts.map((p) => [p.batch.no, p.qty])).toEqual([['SOON', 10], ['LATE', 2]])
  expect(fefo(item().batches, 40).short).toBe(10)
  // 10 at ₹3 + 2 at ₹3.50 = ₹37 either as one line or as two.
  const one = cartTotals([{ item: item(), qty: 12, discountBp: 0 }])
  const two = cartTotals([{ item: item(), qty: 8, discountBp: 0 }, { item: item(), qty: 4, discountBp: 0 }])
  expect(one.total).toBe(3700)
  expect(two.total).toBe(one.total)
  expect(cartTotals([{ item: item(), qty: 31, discountBp: 0 }]).short).toEqual(['Dolo 650'])
  expect(cartTotals([{ item: item(), qty: 1, discountBp: 1500 }]).round).toBe(45)
  expect(cartTotals([{ item: item(), qty: 1, discountBp: 1500 }], false).round).toBe(0)
})

test('quantity from the prescription', () => {
  expect(qtyOf('1-0-1', '5 days')).toBe(10)
  expect(qtyOf('1-1-1', '1 week')).toBe(21)
  expect(qtyOf('SOS', '5 days')).toBe(6)
  expect(qtyOf('1-0-0', '')).toBe(5)
})

test('menu needs the module and permission', () => {
  const has = (m: Me, to: string) => visible(MENU, m).some((x) => x.to === to)
  expect(has(me(), '/pharmacy')).toBe(true)
  expect(has(me({ modules: { dispense: 'on' } }), '/pharmacy')).toBe(false)
  expect(has(me({ perms: ['pharmacy:manage'] }), '/pharmacy')).toBe(false)
  expect(has(me(), '/pharmacies')).toBe(false)
  expect(has(me({ perms: ['pharmacy:admin'] }), '/pharmacies')).toBe(true)
})

test('no permission shows the no-access state', async () => {
  open({}, me({ perms: ['pharmacy:manage'] }))
  expect(await screen.findByText(/don.t have access|no access/i)).toBeTruthy()
})

test('POS: search, Enter adds, charge sends the cart once with the exact total', async () => {
  const s = open({ 'POST /pharmacy/sales': { status: 201, body: { id: 's1', number: 'PHB-000001', totalPaise: 3700 } },
    'GET /pharmacy/sales/s1': fail(500, 'x') })
  const q = await screen.findByRole('searchbox', { name: /scan or search/i })
  await user.click(q)
  await user.paste('dolo')
  await screen.findByText(/8901/)
  await user.keyboard('{Enter}')
  const qty = await screen.findByRole('spinbutton', { name: 'Quantity' })
  await user.clear(qty)
  await user.type(qty, '12')
  expect(screen.getAllByText('₹37').length).toBeGreaterThan(0)
  const go = screen.getByRole('button', { name: /Charge ₹37/ })
  await user.click(go)
  await user.click(go)
  await waitFor(() => expect(s.count('POST /pharmacy/sales')).toBe(1))
  const sent = s.calls.find((c) => c.route === 'POST /pharmacy/sales')!.body
  expect(sent.lines).toEqual([{ itemId: 'i1', qty: 12, discountBp: 0 }])
  expect(sent.payments).toEqual([{ method: 'cash', amountPaise: 3700, reference: '' }])
  expect(sent.pharmacyId).toBe('ph1')
})

test('POS: Schedule H needs the doctor before anything is sent; server errors show', async () => {
  const s = open({ 'POST /pharmacy/sales': fail(409, 'not_enough_stock', 'Not enough Azee 500 on the shelf.') })
  await user.click(await screen.findByRole('button', { name: /Azee 500/ }))
  expect(await screen.findByText(/Prescription-only: Azee 500/)).toBeTruthy()
  await user.click(screen.getByRole('button', { name: /^Charge/ }))
  expect(s.count('POST /pharmacy/sales')).toBe(0)
  expect(screen.getAllByText(/Enter the prescribing doctor/).length).toBeGreaterThan(0)
  await user.type(screen.getByRole('textbox', { name: 'Prescribing doctor' }), 'Dr A')
  await user.click(screen.getByRole('button', { name: /^Charge/ }))
  expect(await screen.findByText('Not enough Azee 500 on the shelf.')).toBeTruthy()
})

test('paused counter says so', async () => {
  open({ 'GET /pharmacy/counters': { body: { pharmacies: [{ ...counter, status: 'paused' }] } } })
  expect(await screen.findByText(/Main Pharmacy is paused/)).toBeTruthy()
})
