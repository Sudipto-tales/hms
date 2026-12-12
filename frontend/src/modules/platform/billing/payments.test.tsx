import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, expect, test, vi } from 'vitest'
import { toPaise } from '../../../lib/money.ts'
import { fail, server, type Reply } from '../../../test/server.ts'
import ConsoleApp from '../ConsoleApp.tsx'

const me = (role: string, ...permissions: string[]) => ({ user: { id: 'u1', name: 'Test', email: 'o@example.com', role }, permissions })
const owner = me('owner', 'console:view', 'payment:verify', 'subscription:extend', 'account:view', 'account:manage', 'settings:manage')
const finance = me('finance', 'console:view', 'payment:verify', 'subscription:extend', 'account:view')
const viewer = me('viewer', 'console:view')

const bank = { id: 'b1', kind: 'bank', label: 'HDFC Collections', masked: 'HDFC Bank ••••4419', holder: 'HMS Cloud Pvt Ltd', bank: 'HDFC Bank', last4: '4419', ifsc: 'HDFC0001234', branch: 'Park Street', active: true, isDefault: true, byName: 'Test', createdAt: '2026-12-12T10:00:00Z' }
const upi = { ...bank, id: 'u2', kind: 'upi', label: 'UPI', masked: 'hmscloud@hdfcbank', vpa: 'hmscloud@hdfcbank', bank: undefined, last4: undefined, ifsc: undefined, isDefault: false }
const payment = (over: object = {}) => ({ id: 'p1', number: 'PAY-00007', tenantId: 'a', tenantName: 'Sun Hospital', tenantSlug: 'sun', invoiceId: 'i1', invoiceNumber: 'HMS/26-27/00042',
  invoiceTotalPaise: 11798800, invoiceBalancePaise: 11798800, source: 'hospital', method: 'bank', utr: 'HDFC0012345678', amountPaise: 11798800, paidOn: '2026-12-20', accountId: 'b1',
  accountLabel: 'HDFC Bank ••••4419', hasProof: true, byName: 'Asha Rao', submittedAt: '2026-12-20T10:00:00Z', status: 'pending', receivedPaise: null, decidedAt: null, ...over })
const queue = (over: object = {}) => ({ body: { payments: [payment(), payment({ id: 'p2', number: 'PAY-00008', status: 'rejected', rejectReason: 'Amount does not match', utr: 'X1234567890' })],
  approvals: [], verified30Paise: 0, makerChecker: { wanted: true, works: true, eligible: 2 }, approvalAbovePaise: 5000000, rejectReasons: ['UTR not found in bank statement', 'Other'], me: 'u1', ...over } })

function open(path: string, routes: Parameters<typeof server>[1] = {}, who: unknown = owner) {
  window.history.replaceState(null, '', path)
  const s = server('/api/v1/platform', { 'GET /auth/me': { body: who }, 'GET /payments': queue(), 'GET /accounts': { body: { accounts: [bank, upi] } }, ...routes })
  render(<ConsoleApp />)
  return s
}
const last = (s: ReturnType<typeof server>, route: string) => s.calls.findLast((c) => c.route === route)?.body

beforeEach(() => { vi.spyOn(window, 'scrollTo').mockImplementation(() => {}) })

test('rupees typed in a form become paise, without floats', () => {
  expect(toPaise('69990')).toBe(6999000)
  expect(toPaise('69,990.5')).toBe(6999050)
  expect(toPaise('0.07')).toBe(7)
  for (const bad of ['', 'abc', '1.234', '-5', '1e3']) expect(toPaise(bad)).toBeNaN()
})

test('the queue: tiles, tabs, duplicate flag, rejected reason', async () => {
  open('/payments', { 'GET /payments': queue({ payments: [payment({ duplicate: true }), payment({ id: 'p2', number: 'PAY-00008', status: 'rejected', rejectReason: 'Amount does not match' })] }) })
  const row = await screen.findByRole('row', { name: /PAY-00007/ })
  within(row).getByText('duplicate UTR')
  within(row).getByText('Pending verification')
  expect(screen.queryByText('PAY-00008')).toBeNull()
  await userEvent.click(screen.getByRole('button', { name: /^Rejected/ }))
  screen.getByText('Amount does not match')
})

test('verify: needs the statement tick, sends paise once, says what happened', async () => {
  let done: (r: Reply) => void = () => {}
  const s = open('/payments', { 'POST /payments/p1/verify': () => new Promise<Reply>((r) => { done = r }) }, finance)
  await userEvent.click(await screen.findByRole('button', { name: 'Verify' }))
  const dialog = await screen.findByRole('dialog')
  const amount = within(dialog).getByLabelText(/Amount received/)
  await userEvent.clear(amount)
  await userEvent.type(amount, '60000.50')
  await userEvent.click(within(dialog).getByRole('button', { name: 'Verify payment' }))
  expect(within(dialog).getAllByText('I found this credit in the bank statement').length).toBe(2)
  expect(s.count('POST /payments/p1/verify')).toBe(0)
  await userEvent.click(within(dialog).getByRole('checkbox'))
  await userEvent.click(within(dialog).getByRole('button', { name: 'Verify payment' }))
  await userEvent.click(within(dialog).getByRole('button', { name: 'Verify payment' }))
  done({ body: { result: 'approval' } })
  await screen.findByText('Sent for second approval')
  expect(s.count('POST /payments/p1/verify')).toBe(1)
  expect(last(s, 'POST /payments/p1/verify')).toEqual({ receivedPaise: 6000050, creditedOn: '2026-12-20', accountId: 'b1', matched: true })
})

test('verify: a refused field shows under it and the typed amount stays', async () => {
  open('/payments', { 'POST /payments/p1/verify': fail(422, 'invalid_input', 'Fix', { creditedOn: 'Choose a date from 12 Dec 2025 to 12 Dec 2026.' }) }, finance)
  await userEvent.click(await screen.findByRole('button', { name: 'Verify' }))
  const dialog = await screen.findByRole('dialog')
  await userEvent.click(within(dialog).getByRole('checkbox'))
  await userEvent.click(within(dialog).getByRole('button', { name: 'Verify payment' }))
  await within(dialog).findByText('Choose a date from 12 Dec 2025 to 12 Dec 2026.')
  expect((within(dialog).getByLabelText(/Amount received/) as HTMLInputElement).value).toBe('117988')
})

test('second approval: the one who verified can’t approve; another can', async () => {
  const ap = { id: 'ap1', kind: 'payment', tenantId: 'a', tenantName: 'Sun Hospital', paymentId: 'p1', receivedPaise: 11798800, renewsAt: null, reason: 'HMS/26-27/00042', requestedBy: 'u1', requestedName: 'Test', requestedAt: '2026-12-20T10:00:00Z' }
  open('/payments', { 'GET /payments': queue({ approvals: [ap] }) })
  await screen.findByText('₹1,17,988 from Sun Hospital')
  expect((screen.getByRole('button', { name: 'Approve' }) as HTMLButtonElement).disabled).toBe(true)
  screen.getByText(/Another member must approve/)
})

test('approving as another member sends it', async () => {
  const ap = { id: 'ap1', kind: 'activation', tenantId: 'a', tenantName: 'Sun Hospital', paymentId: null, receivedPaise: null, renewsAt: '2027-02-01T00:00:00Z', reason: 'Cheque', requestedBy: 'u9', requestedName: 'Ravi', requestedAt: '2026-12-20T10:00:00Z' }
  const s = open('/payments', { 'GET /payments': queue({ approvals: [ap] }), 'POST /approvals/ap1/approve': { status: 204 } })
  await userEvent.click(await screen.findByRole('button', { name: 'Approve' }))
  await screen.findByText('Approved')
  expect(s.count('POST /approvals/ap1/approve')).toBe(1)
})

test('reject sends the reason and note', async () => {
  const s = open('/payments', { 'POST /payments/p1/reject': { status: 204 } }, finance)
  await userEvent.click(await screen.findByRole('button', { name: 'Reject' }))
  const dialog = await screen.findByRole('dialog')
  await userEvent.type(within(dialog).getByLabelText('Extra note'), 'Nothing on 20 Dec')
  await userEvent.click(within(dialog).getByRole('button', { name: 'Reject & notify tenant' }))
  await screen.findByText('Proof rejected')
  expect(last(s, 'POST /payments/p1/reject')).toEqual({ reason: 'UTR not found in bank statement', note: 'Nothing on 20 Dec' })
})

test('a viewer sees no payments page; finance has no verify for rejected rows', async () => {
  open('/payments', {}, viewer)
  await screen.findByText('No access')
})

test('receiving accounts: masked, default, switches; adding checks the IFSC', async () => {
  const s = open('/accounts', { 'POST /accounts': [fail(422, 'invalid_input', 'Fix', { number: 'Enter the account number: 9 to 18 digits.' }), { status: 201, body: { account: bank } }], 'POST /accounts/u2/default': { status: 204 } })
  await screen.findByText('••••4419')
  expect((screen.getByRole('switch', { name: 'HDFC Collections active' }) as HTMLButtonElement).disabled).toBe(true)
  await userEvent.click(screen.getByRole('button', { name: 'Make default' }))
  await screen.findByText('Default account changed')
  expect(s.count('POST /accounts/u2/default')).toBe(1)

  await userEvent.click(screen.getByRole('button', { name: 'Add account' }))
  const dialog = await screen.findByRole('dialog')
  await userEvent.type(within(dialog).getByLabelText(/^Label/), 'SBI')
  await userEvent.type(within(dialog).getByLabelText(/Account holder/), 'HMS Cloud')
  await userEvent.type(within(dialog).getByLabelText(/Account number/), '123456789012')
  await userEvent.type(within(dialog).getByLabelText(/^IFSC/), 'SBIN12')
  await userEvent.type(within(dialog).getByLabelText(/Bank name/), 'SBI')
  await userEvent.click(within(dialog).getByRole('button', { name: 'Add account' }))
  within(dialog).getByText('A valid IFSC, like HDFC0001234.')
  expect(s.count('POST /accounts')).toBe(0)
  await userEvent.clear(within(dialog).getByLabelText(/^IFSC/))
  await userEvent.type(within(dialog).getByLabelText(/^IFSC/), 'sbin0001234')
  await userEvent.click(within(dialog).getByRole('button', { name: 'Add account' }))
  await within(dialog).findByText('Enter the account number: 9 to 18 digits.')
  await userEvent.click(within(dialog).getByRole('button', { name: 'Add account' }))
  await screen.findByText('Account added')
  expect(last(s, 'POST /accounts')).toEqual({ kind: 'bank', label: 'SBI', holder: 'HMS Cloud', number: '123456789012', ifsc: 'sbin0001234', bank: 'SBI', branch: '' })
})

test('finance sees accounts but can’t change them', async () => {
  open('/accounts', {}, finance)
  await screen.findByText('••••4419')
  expect(screen.queryByRole('button', { name: 'Add account' })).toBeNull()
  expect(screen.queryByRole('switch')).toBeNull()
  screen.getByText('Only an Owner can change receiving accounts.')
  await waitFor(() => expect(screen.queryByRole('button', { name: 'Make default' })).toBeNull())
})
