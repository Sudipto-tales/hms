import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { fail, server } from '../../../test/server.ts'
import HospitalApp from '../HospitalApp.tsx'
import type { Me, Subscription } from '../session.ts'
import { ADMIN_PERMS } from '../../../test/fixtures.ts'

const sub = (status: Subscription['status'], daysLeft = 9): Subscription => ({ status, renewsAt: '2027-01-04T00:00:00Z', graceEndsAt: '2027-01-11T00:00:00Z', daysLeft })
const me = (over: Partial<Me> = {}): Me => ({ user: { id: 'u1', name: 'Asha Rao', email: 'asha@sun.example', admin: true }, perms: ADMIN_PERMS, modules: {}, terms: '', trustedUntil: null, subscription: sub('active', 40), contact: null, ...over })
const staff = (over: Partial<Me> = {}) => me({ user: { id: 'u2', name: 'Priya Das', email: 'priya@sun.example', admin: false }, perms: [], ...over })
const invoice = { id: 'i1', number: 'HMS/26-27/00042', issuedAt: '2026-12-20T10:00:00Z', dueAt: '2027-01-04T00:00:00Z', periodStart: '2027-01-04', periodEnd: '2028-01-03', taxPaise: 1799820, totalPaise: 11798800, paidPaise: 0, status: 'issued' }
const page = (s: Subscription, more: object = {}) => ({ body: { subscription: s, plan: { planId: 'p2', versionId: 'v2', name: 'Hospital Pro', cycle: 'yearly', pricePaise: 9999000, limits: { branches: 5, users: 150 } }, invoices: [invoice], usage: { logins: 12, branches: 1 }, payments: [], creditPaise: 0, gstin: '19ABCDE1234F1Z5', legalName: 'Sun Hospital', change: null, offers: [], ...more } })

function open(path: string, who: Me, routes: Parameters<typeof server>[1] = {}) {
  window.history.replaceState(null, '', path)
  const s = server('/api/v1/app', { 'GET /tenant': { body: { name: 'Sun Hospital', slug: 'sun', status: 'live' } }, 'GET /auth/me': { body: who }, ...routes })
  render(<HospitalApp />)
  return s
}

beforeEach(() => { vi.spyOn(window, 'scrollTo').mockImplementation(() => {}) })
afterEach(() => { vi.unstubAllGlobals() })

test('the admin’s subscription page: plan, renewal, usage, invoices and the PDF', async () => {
  const s = open('/subscription', me({ subscription: sub('due') }), { 'GET /subscription': page(sub('due')), 'GET /subscription/invoices/i1/pdf': { body: { url: 'https://files.example/i1.pdf' } } })
  await screen.findByText('Limits of Hospital Pro')
  screen.getByText('₹99,990 / year + GST')
  screen.getByText('9 days left')
  screen.getAllByText('₹1,17,988')
  screen.getByText('HMS/26-27/00042')
  screen.getByText('Unpaid')
  screen.getByRole('progressbar', { name: 'Staff logins' })
  screen.getByText(/Your subscription renews on .* 9 days left/)
  const tab = { opener: {}, location: { href: '' }, close: vi.fn() }
  vi.spyOn(window, 'open').mockReturnValue(tab as unknown as Window)
  await userEvent.click(screen.getByRole('button', { name: 'Download invoice HMS/26-27/00042' }))
  await waitFor(() => expect(tab.location.href).toBe('https://files.example/i1.pdf'))
  expect(s.count('GET /subscription/invoices/i1/pdf')).toBe(1)
})

test('grace: a red banner for the admin, none for staff', async () => {
  open('/', me({ subscription: sub('grace', -2) }))
  await screen.findByText('Your subscription was due on 4 Jan 2027.')
})

test('staff never see the banner or the subscription page', async () => {
  open('/subscription', staff({ subscription: sub('grace', -2) }))
  await screen.findByText('No access')
  expect(screen.queryByText('Your subscription was due on 4 Jan 2027.')).toBeNull()
  expect(screen.queryByRole('link', { name: 'Subscription' })).toBeNull()
})

test('ended: the admin gets the Renew screen, and the Subscription page still opens', async () => {
  open('/', me({ subscription: sub('expired', -8) }), { 'GET /subscription': page(sub('expired', -8)) })
  await screen.findByRole('heading', { name: 'Renew your subscription' })
  const nav = screen.getByRole('navigation', { name: 'Main' })
  expect(within(nav).getAllByRole('link').map((l) => l.textContent)).toEqual(['Subscription'])
  await userEvent.click(screen.getByRole('link', { name: 'Renew subscription' }))
  await screen.findByText('Your subscription ended on 4 Jan 2027')
  screen.getByRole('button', { name: 'Pay ₹1,17,988' })
})

test('ended: staff are told whom to call, and nothing else', async () => {
  open('/subscription', staff({ subscription: sub('expired', -8), contact: { name: 'Asha Rao', phone: '+919830012345' } }))
  await screen.findByRole('heading', { name: 'Your organisation’s subscription has ended' })
  screen.getByText('Asha Rao')
  expect(screen.getByRole('link', { name: 'Call Asha Rao' }).getAttribute('href')).toBe('tel:+919830012345')
  const nav = screen.getByRole('navigation', { name: 'Main' })
  expect(within(nav).queryAllByRole('link')).toHaveLength(0)
  screen.getAllByRole('button', { name: 'Sign out' })
})

test('a page refused with 402 asks who we are again and shows the ended screen', async () => {
  const s = open('/subscription', me({ subscription: sub('due') }), {
    'GET /subscription': fail(402, 'renew_only', 'Ended'),
    'GET /auth/me': [{ body: me({ subscription: sub('due') }) }, { body: staff({ subscription: sub('expired', -8), contact: null }) }],
  })
  await screen.findByRole('heading', { name: 'Your organisation’s subscription has ended' })
  expect(s.count('GET /auth/me')).toBe(2)
})

const payTo = { body: { invoices: [invoice], payee: 'HMS Cloud Pvt Ltd', creditPaise: 0, accounts: [
  { id: 'b1', kind: 'bank', label: 'HDFC', masked: 'HDFC Bank ••••4419', holder: 'HMS Cloud Pvt Ltd', bank: 'HDFC Bank', number: '50200012344419', ifsc: 'HDFC0001234', isDefault: true },
  { id: 'u1', kind: 'upi', label: 'UPI', masked: 'hmscloud@hdfcbank', holder: 'HMS Cloud Pvt Ltd', vpa: 'hmscloud@hdfcbank', isDefault: false, qr: 'data:image/png;base64,AA==' },
] } }

test('pay & submit proof: checks the UTR, sends the payment once, then the file', async () => {
  let done: (r: { status: number; body?: unknown }) => void = () => {}
  const s = open('/subscription', me({ subscription: sub('grace', -2) }), {
    'GET /subscription': page(sub('grace', -2)), 'GET /subscription/pay': payTo,
    'POST /subscription/payments': [fail(422, 'invalid_input', 'Fix', { utr: 'A payment with this UTR was already sent.' }), () => new Promise((r) => { done = r })],
    'PUT /subscription/payments/p1/proof': { status: 204 },
  })
  await userEvent.click(await screen.findByRole('button', { name: 'Pay ₹1,17,988' }))
  const dialog = await screen.findByRole('dialog')
  within(dialog).getByText('50200012344419')
  within(dialog).getByRole('img', { name: 'UPI' })
  expect((within(dialog).getByLabelText(/Amount paid/) as HTMLInputElement).value).toBe('117988')
  await userEvent.type(within(dialog).getByLabelText(/UTR/), '12345')
  await userEvent.click(within(dialog).getByRole('button', { name: 'Submit for verification' }))
  within(dialog).getByText('Use 10 to 22 letters or digits.')
  expect(s.count('POST /subscription/payments')).toBe(0)
  await userEvent.type(within(dialog).getByLabelText(/UTR/), '67890 12')
  const file = new File(['%PDF-1.4'], 'receipt.pdf', { type: 'application/pdf' })
  await userEvent.upload(within(dialog).getByLabelText(/Screenshot/), file)
  await userEvent.click(within(dialog).getByRole('button', { name: 'Submit for verification' }))
  await within(dialog).findByText('A payment with this UTR was already sent.')
  expect((within(dialog).getByLabelText(/UTR/) as HTMLInputElement).value).toBe('1234567890 12')
  await userEvent.click(within(dialog).getByRole('button', { name: 'Submit for verification' }))
  expect((within(dialog).getByRole('button', { name: 'Submit for verification' }) as HTMLButtonElement).disabled).toBe(true)
  await userEvent.click(within(dialog).getByRole('button', { name: 'Submit for verification' }))
  done({ status: 201, body: { payment: { id: 'p1' } } })
  await screen.findByText('Payment submitted')
  expect(s.count('POST /subscription/payments')).toBe(2)
  expect(s.calls.findLast((c) => c.route === 'POST /subscription/payments')?.body).toEqual({ invoiceId: 'i1', utr: '123456789012', amountPaise: 11798800, paidOn: expect.stringMatching(/^\d{4}-\d{2}-\d{2}$/), accountId: 'b1' })
  await waitFor(() => expect(s.count('PUT /subscription/payments/p1/proof')).toBe(1))
})

test('the payments list shows what HMS found, with the receipt', async () => {
  const pay = { id: 'p1', number: 'PAY-00007', invoiceNumber: 'HMS/26-27/00042', method: 'upi', utr: '123456789012', amountPaise: 3000000, paidOn: '2026-12-20', status: 'rejected', receivedPaise: null, rejectReason: 'Amount does not match' }
  const ok = { ...pay, id: 'p2', number: 'PAY-00008', status: 'verified', receivedPaise: 11798800, rejectReason: undefined, receiptNumber: 'HMS/RC/26-27/00001' }
  open('/subscription', me({ subscription: sub('active', 300) }), { 'GET /subscription': { body: { ...page(sub('active', 300)).body, payments: [pay, ok], creditPaise: 50000 } } })
  const row = await screen.findByRole('row', { name: /PAY-00007/ })
  within(row).getByText('Not accepted')
  within(row).getByText('Amount does not match')
  within(screen.getByRole('row', { name: /PAY-00008/ })).getByRole('button', { name: 'Download receipt HMS/RC/26-27/00001' })
  screen.getByText('You have ₹500 credit; it pays your next invoice by itself.')
})

const offer = (planId: string, name: string, year: number, branches: number | null, popular = false) => ({ planId, versionId: 'v' + planId, name, version: 1, popular,
  priceMonth: Math.round(year / 10), priceYear: year, limits: { branches, users: 150, storageGb: 200 }, modules: ['patients', 'doctors'] })
const offers = [offer('p1', 'Hospital Standard', 6999000, 2), offer('p2', 'Hospital Pro', 9999000, 5, true), { ...offer('p3', 'Enterprise', 0, null), priceMonth: null, priceYear: null }]
const quote = (kind: string, over: object = {}) => ({ kind, from: { name: 'Hospital Pro', version: 1, cycle: 'yearly', pricePaise: 9999000 }, to: { name: 'Hospital Standard', version: 1, cycle: 'yearly', pricePaise: 6999000 },
  taxablePaise: 0, taxPaise: 0, totalPaise: 0, appliesAt: '2027-01-04T00:00:00Z', ...over })

test('plans: a downgrade waits for the renewal; Enterprise is moved by HMS', async () => {
  const s = open('/subscription', me(), {
    'GET /subscription': [page(sub('active', 40), { offers, invoices: [] }), page(sub('active', 40), { offers, invoices: [],
      change: { id: 'c1', kind: 'renewal', from: 'Hospital Pro', to: 'Hospital Standard', fromCycle: 'yearly', toCycle: 'yearly', source: 'hospital', by: 'Asha Rao', at: '2026-12-12T10:00:00Z', invoiceId: null, cancellable: true } })],
    'GET /subscription/plan-change?planId=p1&cycle=yearly': { body: quote('renewal') },
    'POST /subscription/plan-change': { body: { ...quote('renewal'), applied: false } },
    'DELETE /subscription/plan-change': { status: 204 },
  })
  const cards = await screen.findAllByRole('article')
  expect(cards.map((c) => within(c).getAllByRole('button').map((b) => b.textContent))).toEqual([['Downgrade'], ['Current plan'], ['Ask HMS to move you']])
  expect((within(cards[2]!).getByRole('button') as HTMLButtonElement).disabled).toBe(true)
  await userEvent.click(within(cards[0]!).getByRole('button', { name: 'Downgrade' }))
  const dialog = await screen.findByRole('dialog', { name: 'Downgrade plan' })
  await within(dialog).findByText(/It starts at renewal on 4 Jan 2027/)
  within(dialog).getByText('Hospital Pro (yearly) → Hospital Standard (yearly)')
  await userEvent.click(within(dialog).getByRole('button', { name: 'Confirm change' }))
  await screen.findByText('Plan change scheduled')
  expect(s.calls.find((c) => c.route === 'POST /subscription/plan-change')?.body).toEqual({ planId: 'p1', cycle: 'yearly' })
  await screen.findByText('Moves to Hospital Standard (yearly) at the next renewal.')
  // While one waits, no other change is offered.
  expect(screen.queryByRole('button', { name: 'Switch to monthly billing' })).toBeNull()
  expect((within(screen.getAllByRole('article')[0]!).getByRole('button') as HTMLButtonElement).disabled).toBe(true)
  await userEvent.click(screen.getByRole('button', { name: 'Cancel change' }))
  await waitFor(() => expect(s.count('DELETE /subscription/plan-change')).toBe(1))
})

test('plans: an upgrade goes on to paying its invoice', async () => {
  const std = { planId: 'p1', versionId: 'vp1', name: 'Hospital Standard', cycle: 'yearly', pricePaise: 6999000, limits: { branches: 2, users: 150 } }
  const up = quote('upgrade', { from: quote('').to, to: quote('').from, days: 100, periodDays: 365, taxablePaise: 821918, taxPaise: 147945, totalPaise: 969863 })
  const upInvoice = { ...invoice, id: 'i9', number: 'HMS/26-27/00050', totalPaise: 969863, kind: 'upgrade' }
  const s = open('/subscription', me(), {
    'GET /subscription': { body: { ...page(sub('active', 100), { offers, invoices: [] }).body, plan: std } },
    'GET /subscription/plan-change?planId=p2&cycle=yearly': { body: up },
    'POST /subscription/plan-change': { body: { ...up, applied: false, invoiceId: 'i9' } },
    'GET /subscription/pay': { body: { ...payTo.body, invoices: [invoice, upInvoice] } },
  })
  const cards = await screen.findAllByRole('article')
  await userEvent.click(within(cards[1]!).getByRole('button', { name: 'Upgrade' }))
  const dialog = await screen.findByRole('dialog', { name: 'Upgrade plan' })
  await within(dialog).findByText('Difference for 100 of 365 days')
  within(dialog).getByText('Charged today')
  await userEvent.click(within(dialog).getByRole('button', { name: 'Pay ₹9,698.63 & upgrade' }))
  expect((await screen.findByLabelText(/Amount paid/) as HTMLInputElement).value).toBe('9698.63') // the upgrade's invoice, not the first open one
  expect(s.count('POST /subscription/plan-change')).toBe(1)
})

test('plans: a refused change says why', async () => {
  open('/subscription', me(), {
    'GET /subscription': page(sub('active', 40), { offers, invoices: [] }),
    'GET /subscription/plan-change?planId=p1&cycle=yearly': fail(409, 'over_limit', 'This plan is too small: the new plan allows 2 branches and the hospital has 3. Switch off what isn’t needed first.'),
  })
  await userEvent.click(within((await screen.findAllByRole('article'))[0]!).getByRole('button', { name: 'Downgrade' }))
  await screen.findByText(/the new plan allows 2 branches and the hospital has 3/)
  expect(screen.queryByRole('button', { name: 'Confirm change' })).toBeNull()
})
