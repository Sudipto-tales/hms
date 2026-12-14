import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, expect, test, vi } from 'vitest'
import { toPaise } from '../../../lib/money.ts'
import { ADMIN_PERMS } from '../../../test/fixtures.ts'
import { fail, server } from '../../../test/server.ts'
import { setBranch } from '../branch.ts'
import HospitalApp from '../HospitalApp.tsx'
import { MENU, visible } from '../menu.ts'
import type { Me } from '../session.ts'
import { bandOf, checkGrnLine, daysTo, firstExpiry, grnTotals, levelOf, mmyy, packsText, suggest, taxOf, valueOf, type BatchStock, type ItemStock, type Place } from './stock.ts'

const main = { id: 'b1', name: 'Main', area: '', main: true, active: true }
const me = (over: Partial<Me> = {}): Me => ({ user: { id: 'u1', name: 'Asha Rao', email: 'asha@sun.example', admin: true }, perms: ADMIN_PERMS, branches: [main], branch: 'b1',
  modules: { inventory: 'on' }, terms: '', trustedUntil: null, subscription: null, contact: null, ...over } as Me)
const all = ['stock:view', 'item:manage', 'stock:receive', 'stock:transfer', 'stock:adjust', 'stock:approve', 'purchase:create', 'purchase:approve', 'supplier:pay']
const store: Place = { id: 'p1', branchId: 'b1', branch: 'Main', name: 'Central store', kind: 'store', active: true, can: all }
const pharmacy: Place = { ...store, id: 'p2', name: 'Pharmacy', kind: 'pharmacy' }
const dolo: ItemStock = { id: 'i1', code: 'DOLO650', name: 'Dolo 650', kind: 'medicine', generic: 'Paracetamol', manufacturer: 'Micro Labs', form: 'Tablet', strength: '650 mg',
  schedule: 'h', baseUnit: 'tablet', batchTracked: true, gstBp: 500, units: [{ name: 'strip', perBase: 15 }], reorder: 100, qty: 93, expired: 10, lastSupplier: 's1' }
const gloves: ItemStock = { ...dolo, id: 'i2', code: 'GLOVE', name: 'Gloves', kind: 'consumable', schedule: 'none', baseUnit: 'pair', batchTracked: false, gstBp: 1200, units: [{ name: 'box', perBase: 50 }], reorder: 0, qty: 0, expired: 0, lastSupplier: null }
const b1: BatchStock = { id: 'bt1', itemId: 'i1', no: 'DL240', expiry: '2028-06-30', expired: false, qty: 93, costE4: 14400, mrpE4: 20000, supplier: 'Medplus Dist' }
const b0: BatchStock = { ...b1, id: 'bt0', no: 'DL100', expiry: '2026-10-31', expired: true, qty: 10 }
const supplier = { id: 's1', name: 'Medplus Dist', gstin: '', drugLicence: '', phone: '', email: '', address: '', active: true, version: 1, billedPaise: 100000, returnedPaise: 0, paidPaise: 0, duePaise: 100000 }

function open(path: string, routes: Record<string, any> = {}, who = me()) {
  window.history.replaceState(null, '', path)
  const s = server('/api/v1/app', {
    'GET /tenant': { body: { name: 'Sun Hospital', slug: 'sun', status: 'live' } }, 'GET /auth/me': { body: who },
    'GET /stock/places': { body: { places: [store, pharmacy], branches: [{ id: 'b1', name: 'Main', active: true }] } },
    'GET /stock?place=p1': { body: { items: [dolo, gloves], batches: [b0, b1], today: '2026-12-14' } },
    'GET /stock/transfers?place=p1': { body: { transfers: [] } }, 'GET /stock/adjustments?place=p1': { body: { adjustments: [] } },
    'GET /suppliers': { body: { suppliers: [supplier], canEdit: true, canPay: true } },
    'GET /purchase-orders': { body: { orders: [], canCreate: true, canApprove: true } },
    'GET /stock/values': { body: { values: [{ place: store, costPaise: 13392, mrpPaise: 18600, expiredPaise: 1440, items: 1 }] } },
    'GET /stock/limits': { body: { limits: { poLimitPaise: 5000000, adjustLimitPaise: 200000 }, canEdit: true } },
    ...routes,
  })
  render(<HospitalApp />)
  return s
}

const user = userEvent.setup()
beforeEach(() => { vi.spyOn(window, 'scrollTo').mockImplementation(() => {}); setBranch('b1') })

test('helpers follow the demo and the server', () => {
  expect(packsText(93, dolo)).toBe('6 strip + 3')
  expect(packsText(10, dolo)).toBe('')
  expect(levelOf(dolo)).toBe('low')
  expect(levelOf({ qty: 0, reorder: 10 })).toBe('out')
  expect(levelOf({ qty: 0, reorder: 0 })).toBe('ok')
  expect(suggest(dolo)).toBe(210) // 300 − 93 = 207, up to whole strips of 15
  expect(daysTo('2026-12-24', '2026-12-14')).toBe(10)
  expect(daysTo(null, '2026-12-14')).toBeNull()
  expect(mmyy('2028-06-30')).toBe('06/28')
  expect(bandOf(b0, '2026-12-14')).toBe('expired')
  expect(bandOf({ expiry: '2027-01-31', expired: false }, '2026-12-14')).toBe('d90')
  expect(bandOf({ expiry: '2026-12-31', expired: false }, '2026-12-14')).toBe('d30')
  expect(bandOf({ expiry: null, expired: false }, '2026-12-14')).toBe('none')
  expect(valueOf([b0, b1])).toEqual({ cost: 13392, mrp: 18600 }) // expired batch not counted
  expect(taxOf(2161, 500)).toBe(108) // 108.05 → 108
  expect(taxOf(1010, 500)).toBe(51) // 50.5 rounds half up
  const line = { itemId: 'i1', batchNo: 'dl300', expiry: '2028-01', unit: 'strip', count: '10', rate: '21.60', mrp: '30', gstBp: 500 }
  expect(grnTotals([line, { ...line, count: 'x' }], toPaise)).toEqual({ taxable: 21600, gst: 1080, total: 22680, mrp: 30000, units: 10 })
  const now = new Date(2026, 11, 14)
  expect(firstExpiry(now)).toBe('2027-01')
  expect(checkGrnLine(line, true, toPaise, now)).toEqual({})
  expect(checkGrnLine({ ...line, batchNo: 'DL 1', expiry: '2026-12', count: '0', rate: '40' }, true, toPaise, now))
    .toEqual({ batchNo: 'stock.err.batch', expiry: 'stock.err.expired', count: 'stock.err.count', rate: 'stock.err.aboveMrp' })
  expect(checkGrnLine({ ...line, batchNo: '', expiry: '' }, false, toPaise, now)).toEqual({})
})

test('menu: stock pages need stock:view and the inventory module', () => {
  const at = (perms: string[], modules: Me['modules'] = { inventory: 'on' }) => visible(MENU, { ...me(), user: { ...me().user, admin: false }, perms, modules }).map((e) => e.to)
  expect(at(['stock:view'])).toEqual(['/', '/items', '/stock', '/purchase', '/suppliers', '/stock/places'])
  expect(at(['stock:receive'])).toEqual(['/'])
  expect(at(['stock:view'], {})).toEqual(['/'])
})

test('no access without stock:view, on every stock page', async () => {
  for (const path of ['/stock', '/purchase', '/suppliers', '/stock/places']) {
    open(path, {}, me({ user: { id: 'u2', name: 'Ravi', email: '', admin: false }, perms: [] }))
    await screen.findByText('No access')
    cleanup()
  }
})

test('stock: failed then loaded, tiles and expired batches shown', async () => {
  const s = open('/stock', { 'GET /stock?place=p1': [fail(500, 'server'), { body: { items: [dolo, gloves], batches: [b0, b1], today: '2026-12-14' } }] })
  await user.click(await screen.findByRole('button', { name: /try again/i }))
  expect(await screen.findByText('1 expired batch still on the shelf')).toBeTruthy()
  expect(screen.getAllByText('Dolo 650').length).toBeGreaterThan(0)
  expect(s.count('GET /stock?place=p1')).toBe(2)
})

test('receive: checks lines before sending, then sends once with one key', async () => {
  let release!: () => void
  const s = open('/stock', { 'POST /stock/grns': () => new Promise((r) => { release = () => r({ status: 201, body: { id: 'g1', number: 'GRN-000001', totalPaise: 22680 } }) }) })
  await user.click(await screen.findByRole('button', { name: 'Receive stock' }))
  const dlg = await screen.findByRole('dialog')
  await within(dlg).findByText('Items received')
  fireEvent.click(within(dlg).getByRole('button', { name: 'Post GRN' }))
  expect(await within(dlg).findByText('Use letters, digits, / and - only.')).toBeTruthy()
  expect(within(dlg).getByText('Choose the supplier.')).toBeTruthy()
  expect(s.count('POST /stock/grns')).toBe(0)
  await user.selectOptions(within(dlg).getByLabelText('Supplier', { exact: false, selector: 'select' }), 's1')
  await user.type(within(dlg).getByLabelText('Supplier invoice no.', { exact: false }), 'MPD/1')
  await user.type(within(dlg).getByLabelText('Batch number'), 'dl300')
  fireEvent.change(within(dlg).getByLabelText('Expiry month'), { target: { value: '2029-01' } })
  await user.type(within(dlg).getByLabelText('Cost per strip'), '21.60')
  await user.type(within(dlg).getByLabelText('MRP per strip'), '30')
  const post = within(dlg).getByRole('button', { name: 'Post GRN' })
  fireEvent.click(post)
  fireEvent.click(post)
  await waitFor(() => expect(s.count('POST /stock/grns')).toBe(1))
  release()
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  const body = s.calls.find((c) => c.route === 'POST /stock/grns')!.body
  expect(body).toMatchObject({ placeId: 'p1', kind: 'purchase', supplierId: 's1', invoiceNo: 'MPD/1', lines: [{ itemId: 'i1', batchNo: 'DL300', expiry: '2029-01', unit: 'strip', ratePaise: 2160, mrpPaise: 3000, gstBp: 500 }] })
  expect(body.key).toMatch(/^[0-9a-f-]{36}$/)
})

test('receive: server field errors land on the line', async () => {
  open('/stock', { 'POST /stock/grns': fail(409, 'invoice_taken', 'This invoice is already entered.', { invoiceNo: 'This invoice is already entered.' }) })
  await user.click(await screen.findByRole('button', { name: 'Receive stock' }))
  const dlg = await screen.findByRole('dialog')
  await within(dlg).findByText('Items received')
  await user.selectOptions(within(dlg).getByLabelText('Supplier', { exact: false, selector: 'select' }), 's1')
  await user.type(within(dlg).getByLabelText('Supplier invoice no.', { exact: false }), 'MPD/1')
  await user.type(within(dlg).getByLabelText('Batch number'), 'DL300')
  fireEvent.change(within(dlg).getByLabelText('Expiry month'), { target: { value: '2029-01' } })
  await user.type(within(dlg).getByLabelText('Cost per strip'), '21.60')
  fireEvent.click(within(dlg).getByRole('button', { name: 'Post GRN' }))
  expect((await within(dlg).findAllByText('This invoice is already entered.')).length).toBeGreaterThan(0)
})

test('suppliers: pay refuses more than is owed', async () => {
  const s = open('/suppliers')
  await user.click(await screen.findByRole('button', { name: 'Pay' }))
  const dlg = await screen.findByRole('dialog')
  const amount = within(dlg).getByLabelText('Amount (₹)', { exact: false })
  await user.clear(amount)
  await user.type(amount, '2000')
  fireEvent.click(within(dlg).getByRole('button', { name: 'Record payment' }))
  expect(await within(dlg).findByText(/^At most ₹1,000/)).toBeTruthy()
  expect(s.count('POST /suppliers/s1/payments')).toBe(0)
})

test('places: limits form shows the hospital limits', async () => {
  open('/stock/places')
  expect(await screen.findByDisplayValue('50000')).toBeTruthy()
  expect(screen.getByDisplayValue('2000')).toBeTruthy()
  expect(screen.getByText('Central store', { selector: 'p' })).toBeTruthy()
})
