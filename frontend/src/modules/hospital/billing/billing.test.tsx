import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, expect, test, vi } from 'vitest'
import { amountInWords } from '../../../lib/money.ts'
import { fail, server } from '../../../test/server.ts'
import HospitalApp from '../HospitalApp.tsx'
import { MENU, visible } from '../menu.ts'
import type { Me } from '../session.ts'
import { setBranch } from '../branch.ts'
import { compute, rowsOf, taxSplit, type Bill, type Charge, type PatientBills } from './billing.ts'
import { sheetCsv, waLink, type PayLink } from './online.ts'

const main = { id: 'b1', name: 'Main', area: '', main: true, active: true }
const me = (over: Partial<Me> = {}): Me => ({ user: { id: 'u1', name: 'Amit', email: 'amit@sun.example', admin: false },
  perms: ['patient:read', 'invoice:create', 'charge:add'], branches: [main], branch: 'b1', modules: { billing: 'on' },
  terms: '', trustedUntil: null, subscription: null, contact: null, ...over } as Me)
const choices = { ageSex: true, phone: false, address: false, mrn: true, doctor: true, department: true, visitDate: true, group: 'detail' as const,
  logo: true, signature: true, words: true, footer: true, diagnosis: false }
const charge = (over: Partial<Charge> = {}): Charge => ({ id: 'c1', visitId: 'v1', source: 'consultation', description: 'Consultation — Dr Rao', code: '9993', qty: 1, ratePaise: 50000,
  exempt: true, taxBp: 0, status: 'unbilled', branchId: 'b1', department: 'Cardiology', doctor: 'Dr Rao', visitAt: '2026-12-14T05:00:00Z', cancelReason: '', cancelledBy: '',
  cancelledAt: null, billId: null, billNumber: '', ...over })
const dressing = charge({ id: 'c2', visitId: null, source: 'tariff', description: 'Dressing', code: '999312', ratePaise: 20050, exempt: false, taxBp: 1800, doctor: '' })
const patient = (over: Partial<PatientBills> = {}): PatientBills => ({ rounding: 'rupee', patient: { id: 'p1', mrn: 'SUN-000001', name: 'Rahul Das', sex: 'M', age: 42, allergies: '' },
  charges: [charge(), dressing], bills: [], presets: [], defaults: { id: '', name: '', choices, template: 'classic', isDefault: false }, diagnoses: { v1: 'Viral fever (A99)' },
  can: { add: true, cancel: false, discount: false, diagnosis: false, presets: false }, ...over })
const bill = (over: Partial<Bill> = {}): Bill => ({ id: 'bl1', number: 'INV-2627/00001', title: 'bill_of_supply', branchId: 'b1', patientId: 'p1', subtotalPaise: 50000, discountPaise: 0,
  taxPaise: 0, cgstPaise: 0, sgstPaise: 0, igstPaise: 0, roundPaise: 0, totalPaise: 50000, discountNote: '', choices, template: 'modern', diagnosis: '', issuedBy: 'Amit',
  createdAt: '2026-12-14T06:00:00Z', header: { hospital: { name: 'Sun Hospital', legalName: '', address: 'Kolkata', phone: '', email: '', gstin: '19ABCDE1234F1Z5', regNo: '' }, branch: 'Main',
    patient: { name: 'Rahul Das', mrn: 'SUN-000001', age: 42, sex: 'M', phone: '9876543210', address: '' } },
  lines: [{ chargeId: 'c1', description: 'Consultation — Dr Rao', code: '9993', qty: 1, ratePaise: 50000, discountPaise: 0, exempt: true, taxBp: 0, taxPaise: 0, amountPaise: 50000,
    day: '2026-12-14', department: 'Cardiology', doctor: 'Dr Rao' }], paidPaise: 0, refundedPaise: 0, duePaise: 50000, status: 'due', creditNumber: '', payments: [], ...over })

function open(path: string, routes: Record<string, any> = {}, who = me()) {
  window.history.replaceState(null, '', path)
  const s = server('/api/v1/app', {
    'GET /tenant': { body: { name: 'Sun Hospital', slug: 'sun', status: 'live' } }, 'GET /auth/me': { body: who },
    'GET /bills': { body: { bills: [bill()], unbilled: { patients: 1, paise: 20050 } } }, 'GET /bills/bl1': { body: bill() },
    'GET /billing/patients/p1': { body: patient() }, ...routes,
  })
  render(<HospitalApp />)
  return s
}

const user = userEvent.setup()
beforeEach(() => { vi.spyOn(window, 'scrollTo').mockImplementation(() => {}); setBranch('b1') })

test('money matches the server', () => {
  const t = compute([{ qty: 1, ratePaise: 20050, discountPaise: 0, exempt: false, taxBp: 1800 }])
  expect([t.tax, t.total, t.round, t.title, t.cgst, t.sgst]).toEqual([3609, 23700, 41, 'tax_invoice', 1804, 1805])
  expect(compute([{ qty: 2, ratePaise: 10000, discountPaise: 5000, exempt: false, taxBp: 500 }, { qty: 1, ratePaise: 50000, discountPaise: 0, exempt: true, taxBp: 0 }]))
    .toMatchObject({ tax: 750, total: 65800, round: 50, title: 'both' })
  expect(compute([{ qty: 1, ratePaise: 20050, discountPaise: 0, exempt: false, taxBp: 1800 }], false).total).toBe(23659)
  expect(amountInWords(12345650)).toBe('One Lakh Twenty Three Thousand Four Hundred Fifty Six Rupees and Fifty Paise only')
  expect(amountInWords(50000)).toBe('Five Hundred Rupees only')
  expect(amountInWords(1000000000)).toBe('One Crore Rupees only')
})

test('rows group by department or day; taxed lines split CGST/SGST', () => {
  const b = bill({ lines: [...bill().lines, { ...bill().lines[0], chargeId: 'c2', description: 'Dressing', exempt: false, taxBp: 1800, taxPaise: 3609, amountPaise: 20050, department: 'Surgery' }] })
  expect(rowsOf(b)).toHaveLength(2)
  expect(rowsOf({ ...b, choices: { ...choices, group: 'department' } }).map((r) => r.d)).toEqual(['Cardiology', 'Surgery'])
  expect(rowsOf({ ...b, choices: { ...choices, group: 'day' } })).toHaveLength(1)
  expect(taxSplit(b)).toEqual([{ bp: 1800, code: '9993', amount: 20050, tax: 3609, cgst: 1804, sgst: 1805 }])
})

test('menu needs the module and invoice:create; no access without it', async () => {
  const has = (m: Me) => visible(MENU, m).some((x) => x.to === '/billing')
  expect(has(me())).toBe(true)
  expect(has(me({ modules: {} }))).toBe(false)
  expect(has(me({ perms: ['patient:read'] }))).toBe(false)
  open('/billing', {}, me({ perms: ['patient:read'] }))
  expect(await screen.findByText(/don.t have access|no access/i)).toBeTruthy()
})

test('list shows bills and opens one in its design', async () => {
  open('/billing')
  expect(await screen.findByText('INV-2627/00001')).toBeTruthy()
  await user.click(screen.getByLabelText('View INV-2627/00001'))
  const dialog = await screen.findByRole('dialog')
  expect(await within(dialog).findByText(/Five Hundred Rupees only/)).toBeTruthy()
  expect(within(dialog).getByText(/GSTIN 19ABCDE1234F1Z5/)).toBeTruthy()
})

test('list empty and error', async () => {
  const s = open('/billing', { 'GET /bills': [fail(500, 'server_error', 'down'), { body: { bills: [], unbilled: { patients: 0, paise: 0 } } }] })
  await user.click(await screen.findByRole('button', { name: 'Try again' }, { timeout: 5000 }))
  expect(await screen.findByText('No bills yet')).toBeTruthy()
  expect(s.count('GET /bills')).toBeGreaterThanOrEqual(2)
})

test('builder: unticked charge stays out, totals live, issue once with the same key', async () => {
  const s = open('/billing/patient/p1', {
    'POST /bills': [fail(409, 'already_billed', 'Someone billed or cancelled one of these charges meanwhile. Reload and try again.'), { status: 201, body: { id: 'bl1', number: 'INV-2627/00001' } }],
  })
  const box = await screen.findByLabelText('Bill Dressing')
  expect(screen.getByRole('button', { name: /Issue bill · ₹737/ })).toBeTruthy()
  await user.click(box)
  expect(screen.getByText('₹200.5 not on this bill')).toBeTruthy()
  await user.click(screen.getByRole('button', { name: /Issue bill · ₹500/ }))
  expect(await screen.findByText(/Someone billed/)).toBeTruthy()
  await user.click(screen.getByRole('button', { name: /Issue bill · ₹500/ }))
  await waitFor(() => expect(s.count('POST /bills')).toBe(2))
  const [a, b] = s.calls.filter((c) => c.route === 'POST /bills').map((c) => c.body)
  expect(a.key).toBe(b.key)
  expect(b).toMatchObject({ patientId: 'p1', template: 'classic', charges: [{ id: 'c1', discountPaise: 0 }], choices: { diagnosis: false } })
  // The next bill is a new one.
  await user.click(await within(await screen.findByRole('dialog')).findByRole('button', { name: /Close/ }))
  await user.click(screen.getByRole('button', { name: /Issue bill/ }))
  await waitFor(() => expect(s.count('POST /bills')).toBe(3))
  expect(s.calls.filter((c) => c.route === 'POST /bills')[2].body.key).not.toBe(a.key)
})

test('builder: discount needs a reason; diagnosis only with the permission', async () => {
  const s = open('/billing/patient/p1', {
    'GET /billing/patients/p1': { body: patient({ can: { add: true, cancel: true, discount: true, diagnosis: true, presets: false } }) },
    'POST /bills': { status: 201, body: { id: 'bl1', number: 'INV-2627/00001' } },
  }, me({ perms: ['invoice:create', 'invoice:discount', 'invoice:show_diagnosis', 'charge:cancel'] }))
  await user.type(await screen.findByLabelText('Discount on Dressing'), '50.5')
  await user.click(screen.getByRole('button', { name: /Issue bill/ }))
  expect(await screen.findByText('Say why the discount is given.')).toBeTruthy()
  expect(s.count('POST /bills')).toBe(0)
  await user.type(screen.getByLabelText(/Reason for the discount/), 'Staff family')
  await user.click(screen.getByRole('switch', { name: 'Diagnosis' }))
  expect(screen.getByText(/Bills are shown to employers/)).toBeTruthy()
  await user.click(screen.getByRole('button', { name: /Issue bill/ }))
  await waitFor(() => expect(s.count('POST /bills')).toBe(1))
  expect(s.calls.find((c) => c.route === 'POST /bills')?.body).toMatchObject({ discountNote: 'Staff family', choices: { diagnosis: true },
    charges: [{ id: 'c1', discountPaise: 0 }, { id: 'c2', discountPaise: 5050 }] })
})

test('builder: without the permission there is no diagnosis switch, no discount box, no cancel', async () => {
  open('/billing/patient/p1')
  await screen.findByLabelText('Bill Dressing')
  expect(screen.queryByRole('switch', { name: 'Diagnosis' })).toBeNull()
  expect(screen.queryByLabelText('Discount on Dressing')).toBeNull()
  expect(screen.queryByLabelText('Cancel Dressing')).toBeNull()
})

test('add a service and cancel a charge with a reason', async () => {
  const s = open('/billing/patient/p1', {
    'GET /billing/patients/p1': { body: patient({ can: { add: true, cancel: true, discount: false, diagnosis: false, presets: false } }) },
    'GET /billing/services': { body: { services: [{ id: 't1', code: 'DRESS', name: 'Dressing', pricePaise: 20050 }] } },
    'POST /charges': { status: 201, body: { id: 'c3' } }, 'POST /charges/c2/cancel': { status: 204 },
  }, me({ perms: ['invoice:create', 'charge:add', 'charge:cancel'] }))
  await user.click(await screen.findByRole('button', { name: 'Add service' }))
  let dialog = await screen.findByRole('dialog')
  await user.click(within(dialog).getByRole('button', { name: 'Add' }))
  expect(within(dialog).getByText('Choose a service.')).toBeTruthy()
  await user.selectOptions(await within(dialog).findByLabelText(/Service/), 't1')
  await user.click(within(dialog).getByRole('button', { name: 'Add' }))
  await waitFor(() => expect(s.count('POST /charges')).toBe(1))
  expect(s.calls.find((c) => c.route === 'POST /charges')?.body).toMatchObject({ patientId: 'p1', tariffId: 't1', qty: 1 })
  await user.click(screen.getByLabelText('Cancel Dressing'))
  dialog = await screen.findByRole('dialog')
  await user.click(within(dialog).getByRole('button', { name: 'Cancel charge' }))
  expect(within(dialog).getByText('This is required.')).toBeTruthy()
  await user.type(within(dialog).getByLabelText(/Reason/), 'Not done')
  await user.click(within(dialog).getByRole('button', { name: 'Cancel charge' }))
  await waitFor(() => expect(s.count('POST /charges/c2/cancel')).toBe(1))
})

const cashier = me({ perms: ['invoice:create', 'payment:collect', 'payment:refund', 'report:finance'] })

test('collect: cash shows the change, more than due is refused here, sends once', async () => {
  const s = open('/billing', {
    'POST /bills/bl1/payments': [fail(409, 'too_much', 'That’s more than the bill’s balance. Reload and check.'), { status: 201, body: { id: 'py1', number: 'RCT-2627/00001' } }],
  }, cashier)
  await user.click(await screen.findByRole('button', { name: 'Collect' }))
  const dialog = await screen.findByRole('dialog')
  await user.click(within(dialog).getByRole('radio', { name: 'Cash' }))
  await user.clear(within(dialog).getByLabelText(/Amount/))
  await user.type(within(dialog).getByLabelText(/Amount/), '501')
  await user.click(within(dialog).getByRole('button', { name: 'Record payment' }))
  expect(within(dialog).getByText('At most ₹500.')).toBeTruthy()
  await user.clear(within(dialog).getByLabelText(/Amount/))
  await user.type(within(dialog).getByLabelText(/Amount/), '500')
  await user.type(within(dialog).getByLabelText(/Cash given/), '2000')
  expect(within(dialog).getByText('Give back ₹1,500')).toBeTruthy()
  await user.click(within(dialog).getByRole('button', { name: 'Record payment' }))
  expect(await within(dialog).findByText(/more than the bill/)).toBeTruthy()
  await user.click(within(dialog).getByRole('button', { name: 'Record payment' }))
  await waitFor(() => expect(s.count('POST /bills/bl1/payments')).toBe(2))
  const [a, b] = s.calls.filter((c) => c.route === 'POST /bills/bl1/payments').map((c) => c.body)
  expect(a.key).toBe(b.key)
  expect(b).toMatchObject({ method: 'cash', amountPaise: 50000 })
})

test('a paid bill offers refund, not collect; refund needs a reason', async () => {
  const paid = bill({ status: 'paid', paidPaise: 50000, duePaise: 0, payments: [{ id: 'py1', kind: 'payment', method: 'upi', amountPaise: 50000, reference: 'U1', reason: '', number: 'RCT-2627/00001', by: 'Amit', at: '2026-12-14T06:10:00Z' }] })
  const s = open('/billing', { 'GET /bills': { body: { bills: [paid], unbilled: { patients: 0, paise: 0 } } }, 'GET /bills/bl1': { body: paid },
    'POST /bills/bl1/refunds': { status: 201, body: { id: 'r1', number: 'RFD-2627/00001' } } }, cashier)
  await screen.findByText('INV-2627/00001')
  expect(screen.queryByRole('button', { name: 'Collect' })).toBeNull()
  await user.click(screen.getByLabelText('View INV-2627/00001'))
  const view = await screen.findByRole('dialog')
  expect(await within(view).findByText('RCT-2627/00001')).toBeTruthy()
  await user.click(within(view).getByLabelText('Print RCT-2627/00001'))
  const slip = (await screen.findAllByRole('dialog')).at(-1)!
  expect(within(slip).getAllByText('Payment receipt').length).toBeGreaterThan(0)
  expect(within(slip).getByText(/Five Hundred Rupees only/i)).toBeTruthy()
  await user.click(within(slip).getAllByRole('button', { name: /close/i })[0])
  expect(within(view).queryByRole('button', { name: 'Cancel bill' })).toBeNull()
  await user.click(within(view).getByRole('button', { name: 'Issue refund' }))
  const dialogs = await screen.findAllByRole('dialog')
  const refund = dialogs[dialogs.length - 1]
  await user.click(within(refund).getByRole('button', { name: 'Refund' }))
  expect(within(refund).getByText('This is required.')).toBeTruthy()
  await user.type(within(refund).getByLabelText(/Reason/), 'Test cancelled')
  await user.click(within(refund).getByRole('button', { name: 'Refund' }))
  await waitFor(() => expect(s.count('POST /bills/bl1/refunds')).toBe(1))
  expect(s.calls.find((c) => c.route === 'POST /bills/bl1/refunds')?.body).toMatchObject({ method: 'upi', amountPaise: 50000, reason: 'Test cancelled' })
})

test('day-end report adds up and closes with the counted cash', async () => {
  const day = { date: '2026-12-14', bills: 2, billedPaise: 73700, creditedPaise: 0, inPaise: { upi: 20000, cash: 27300, card: 0, other: 0 }, outPaise: { upi: 0, cash: 1000, card: 0, other: 0 },
    netPaise: 46300, cashPaise: 26300, duePaise: 24700, unbilled: { patients: 1, paise: 20050 }, closed: null, rows: [] }
  const s = open('/billing', { 'GET /billing/day': { body: day }, 'POST /billing/day/close': { status: 204 } }, cashier)
  await user.click(await screen.findByRole('button', { name: 'Day-end report' }))
  const dialog = await screen.findByRole('dialog')
  expect(await within(dialog).findByText('₹463')).toBeTruthy()
  expect(within(dialog).getByText('₹273 − ₹10')).toBeTruthy()
  await user.type(within(dialog).getByLabelText(/Cash counted/), '260')
  expect(within(dialog).getByText('Differs by -₹3')).toBeTruthy()
  await user.click(within(dialog).getByRole('button', { name: 'Close the day' }))
  await waitFor(() => expect(s.count('POST /billing/day/close')).toBe(1))
  expect(s.calls.find((c) => c.route === 'POST /billing/day/close')?.body).toEqual({ date: '2026-12-14', cashCountedPaise: 26000, note: '' })
})

test('without report:finance there is no day-end report', async () => {
  open('/billing')
  await screen.findByText('INV-2627/00001')
  expect(screen.queryByRole('button', { name: 'Day-end report' })).toBeNull()
})

const admin = me({ perms: ['invoice:create', 'payment:collect', 'report:finance', 'settings:manage'] })
const gw = { id: 'g1', provider: 'razorpay', mode: 'test', keyHint: 'rzp_test_abc', enabled: true, isDefault: true, lastEvent: '', lastEventAt: null, webhookUrl: 'https://sun.hms.app/api/v1/hooks/sun/pay/g1' }

test('gateway keys are write-only: saved ones are never shown, blank keeps them', async () => {
  const s = open('/payments/gateways', { 'GET /billing/gateways': { body: { gateways: [gw], providers: ['razorpay'] } }, 'PUT /billing/gateways/razorpay': [fail(422, 'bad_keys', 'The gateway refused these keys.'), { status: 204 }] }, admin)
  expect(await screen.findByText('Connected · Test mode')).toBeTruthy()
  await user.click(screen.getByRole('button', { name: 'Configure' }))
  const dialog = await screen.findByRole('dialog')
  expect(within(dialog).getByText(gw.webhookUrl)).toBeTruthy()
  expect((within(dialog).getByLabelText(/Key secret/) as HTMLInputElement).value).toBe('')
  expect((within(dialog).getByLabelText(/Key secret/) as HTMLInputElement).type).toBe('password')
  await user.type(within(dialog).getByLabelText(/Key ID/), 'rzp_test_abc')
  await user.click(within(dialog).getByRole('button', { name: 'Check and save' }))
  expect(await within(dialog).findByText(/refused these keys/)).toBeTruthy()
  await user.click(within(dialog).getByRole('button', { name: 'Check and save' }))
  await waitFor(() => expect(s.count('PUT /billing/gateways/razorpay')).toBe(2))
  expect(s.calls.filter((c) => c.route === 'PUT /billing/gateways/razorpay')[1].body).toEqual({ mode: 'test', keyId: 'rzp_test_abc', keySecret: '', webhookSecret: '' })
})

test('without settings:manage the gateways page says no access', async () => {
  open('/payments/gateways', {}, cashier)
  expect(await screen.findByText(/don.t have access|No access/i)).toBeTruthy()
})

const plink = (over: Partial<PayLink> = {}): PayLink => ({ id: 'l1', billId: 'bl1', billNumber: 'INV-2627/00001', patient: 'Rahul Das', kind: 'link', amountPaise: 50000, purpose: 'Bill INV-2627/00001',
  phone: '9876543210', url: 'https://rzp.io/i/abc', status: 'pending', provider: 'razorpay', mode: 'test', expiresAt: '2026-12-17T06:00:00Z', paidAt: null, by: 'Amit', createdAt: '2026-12-14T06:00:00Z', ...over })

test('send a payment link from a bill: checks the number, shows the QR and WhatsApp share', async () => {
  const s = open('/billing', { 'GET /billing/gateways': { body: { gateways: [gw], providers: ['razorpay'] } }, 'POST /bills/bl1/links': { status: 201, body: plink() },
    'GET /billing/links': { body: { links: [plink()] } } }, admin)
  await user.click(await screen.findByLabelText('View INV-2627/00001'))
  const view = await screen.findByRole('dialog')
  await user.click(await within(view).findByRole('button', { name: 'Send payment link' }))
  const d = (await screen.findAllByRole('dialog')).at(-1)!
  await user.clear(within(d).getByLabelText(/WhatsApp number/))
  await user.type(within(d).getByLabelText(/WhatsApp number/), '12345')
  await user.click(within(d).getByRole('button', { name: 'Create link' }))
  expect(within(d).getByText('Enter a 10-digit mobile number.')).toBeTruthy()
  await user.clear(within(d).getByLabelText(/WhatsApp number/))
  await user.type(within(d).getByLabelText(/WhatsApp number/), '9876543210')
  await user.click(within(d).getByRole('button', { name: 'Create link' }))
  await waitFor(() => expect(s.count('POST /bills/bl1/links')).toBe(1))
  expect(s.calls.find((c) => c.route === 'POST /bills/bl1/links')?.body).toMatchObject({ kind: 'link', amountPaise: 50000, phone: '9876543210', validHours: 72 })
  const shown = (await screen.findAllByRole('dialog')).at(-1)!
  expect(await within(shown).findByRole('img', { name: 'QR code to pay' })).toBeTruthy()
  expect(within(shown).getByText('Test mode: no real money')).toBeTruthy()
  expect(within(shown).getByRole('link', { name: /Share on WhatsApp/ }).getAttribute('href')).toContain('https://wa.me/919876543210?text=')
})

test('sheet CSV quotes commas and defuses formulas; wa link encodes the text', () => {
  const csv = sheetCsv([{ id: 'p1', at: '2026-12-14T06:00:00Z', number: 'RCT-2627/00001', billNumber: 'INV-1', patient: '=HYPERLINK("x"), Rahul', method: 'upi', provider: 'razorpay', reference: 'pay_1',
    amountPaise: 50000, feePaise: 1000, feeTaxPaise: 180, netPaise: 48820 }])
  expect(csv.split('\r\n')[1]).toBe(`2026-12-14,RCT-2627/00001,INV-1,"'=HYPERLINK(""x""), Rahul",upi,razorpay,pay_1,500.00,10.00,1.80,488.20`)
  expect(waLink('', 'a b&c')).toBe('https://wa.me/?text=a%20b%26c')
})
