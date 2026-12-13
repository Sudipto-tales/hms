import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { beforeEach, expect, test, vi } from 'vitest'
import { fail, server } from '../../../test/server.ts'
import HospitalApp from '../HospitalApp.tsx'
import type { Me } from '../session.ts'
import { checks, type Account } from './account.ts'
import { ADMIN_PERMS } from '../../../test/fixtures.ts'

const me = (over: Partial<Me> = {}): Me => ({ user: { id: 'u1', name: 'Asha Rao', email: 'asha@sun.example', admin: true }, perms: ADMIN_PERMS, modules: {}, terms: '', trustedUntil: null, subscription: null, contact: null, ...over })
const empty: Account = {
  slug: 'sun', bank: null, docs: [],
  org: { legalName: '', displayName: 'Sun Hospital', businessType: '', pan: '', gstin: '', cin: '', regNo: '', website: '' },
  contact: { name: '', designation: '', email: '', mobile: '', alt: '', line1: '12 Park Street', line2: '', city: 'Kolkata', state: 'West Bengal', pin: '' },
}
const review = { reason: '', reviewedAt: null }
const full: Account = {
  ...empty,
  org: { ...empty.org, legalName: 'Sun Hospitals Pvt Ltd', pan: 'AAACS1234F', gstin: '19AAACS1234F1Z5' },
  contact: { ...empty.contact, email: 'accounts@sun.in', pin: '700016' },
  bank: { holder: 'Sun Hospitals Pvt Ltd', last4: '6789', ifsc: 'HDFC0000052', type: 'current', changedAt: '2026-12-01T10:00:00Z', status: 'pending', ...review },
  docs: [
    { kind: 'pan', fileName: 'pan.pdf', size: 100, uploadedAt: '2026-12-01T10:00:00Z', status: 'rejected', reason: 'Blurred', reviewedAt: '2026-12-02T10:00:00Z' },
    { kind: 'cheque', fileName: 'cheque.png', size: 100, uploadedAt: '2026-12-01T10:00:00Z', status: 'verified', ...review },
  ],
}

function open(routes: Record<string, any> = {}, who = me()) {
  window.history.replaceState(null, '', '/account')
  const s = server('/api/v1/app', {
    'GET /tenant': { body: { name: 'Sun Hospital', slug: 'sun', status: 'live' } }, 'GET /auth/me': { body: who },
    'GET /setup': { body: { steps: [] } },
    'GET /account/me': { body: { name: 'Asha Rao', email: 'asha@sun.example', phone: '+919830012345', username: '', passwordChangedAt: '2026-11-01T00:00:00Z', passwordAgeDays: 42, lastLoginAt: null, question: true, admin: true } },
    'GET /audit?action=settings.account.': { body: { rows: [{ seq: 1, at: '2026-12-01T10:00:00Z', userId: 'u1', by: '', action: 'settings.account.bank_changed', targetType: 'tenant', targetId: '', ip: '', details: {} }], next: '', people: [{ id: 'u1', name: 'Asha Rao' }] } },
    ...routes,
  })
  render(<HospitalApp />)
  return s
}

beforeEach(() => {
  vi.spyOn(window, 'scrollTo').mockImplementation(() => {})
  Element.prototype.scrollIntoView = () => {}
})

test('checks count sent papers; the GST paper only with a GSTIN', () => {
  expect(checks(empty)).toEqual({ org: false, contact: false, bank: false, docs: false, verified: false })
  const c = checks(full)
  expect([c.org, c.contact, c.bank, c.docs]).toEqual([true, true, true, false])
  const noGst = { ...full, org: { ...full.org, gstin: '' }, docs: [...full.docs, { ...full.docs[0], kind: 'registration' as const }] }
  expect(checks(noGst).docs).toBe(true)
  expect(checks(noGst).verified).toBe(false)
})

test('the bank shows masked, rejected papers show why, and staff are refused', async () => {
  open({ 'GET /account': { body: full } })
  expect(await screen.findByText('•••• •••• 6789')).toBeTruthy()
  expect(screen.getByText('Not accepted: Blurred')).toBeTruthy()
  expect(screen.queryByText(/50100/)).toBeNull()
  expect(screen.getByLabelText('Upload GST certificate')).toBeTruthy()
})

test('staff see no access', async () => {
  const s = open({ 'GET /account': { body: full } }, me({ user: { id: 'u2', name: 'Ravi', email: 'r@sun.in', admin: false }, perms: [] }))
  expect(await screen.findByText('No access')).toBeTruthy()
  expect(s.count('GET /account')).toBe(0)
})

test('organisation checks PAN and GSTIN here, then server errors land on fields', async () => {
  const s = open({
    'GET /account': { body: empty },
    'PUT /account/org': [fail(422, 'invalid_input', 'Please correct the marked fields.', { gstin: 'This GSTIN’s last character is wrong.' }), { status: 204 }],
  })
  fireEvent.click((await screen.findAllByRole('button', { name: 'Edit' }))[0])
  fireEvent.change(screen.getByLabelText(/Legal name/), { target: { value: 'Sun Hospitals Pvt Ltd' } })
  fireEvent.change(screen.getByLabelText(/^PAN/), { target: { value: 'aaacs1234' } })
  fireEvent.click(screen.getByRole('button', { name: 'Save organisation' }))
  expect(await screen.findByText(/10-character PAN/)).toBeTruthy()
  fireEvent.change(screen.getByLabelText(/^PAN/), { target: { value: 'aaacs1234f' } })
  fireEvent.change(screen.getByLabelText('GSTIN'), { target: { value: '19AAACS9999F1Z5' } })
  fireEvent.click(screen.getByRole('button', { name: 'Save organisation' }))
  expect(await screen.findByText(/must contain your PAN/)).toBeTruthy()
  expect(s.count('PUT /account/org')).toBe(0)
  fireEvent.change(screen.getByLabelText('GSTIN'), { target: { value: '19AAACS1234F1Z5' } })
  fireEvent.change(screen.getByLabelText(/reg. no./), { target: { value: 'WB/1' } })
  fireEvent.click(screen.getByRole('button', { name: 'Save organisation' }))
  expect(await screen.findByText('This GSTIN’s last character is wrong.')).toBeTruthy()
  fireEvent.click(screen.getByRole('button', { name: 'Save organisation' }))
  await waitFor(() => expect(s.count('PUT /account/org')).toBe(2))
  expect(s.calls.findLast((c) => c.route === 'PUT /account/org')?.body).toMatchObject({ pan: 'AAACS1234F', gstin: '19AAACS1234F1Z5' })
})

test('the bank asks for the password again, then saves once', async () => {
  const s = open({
    'GET /account': { body: empty },
    'PUT /account/bank': [fail(403, 'reauth_required', 'Please confirm your password.'), { status: 204 }],
    'POST /auth/reauth': [fail(422, 'invalid_input', 'Please correct the marked fields.', { password: 'That password is wrong.' }), { status: 204 }],
  })
  fireEvent.click(await screen.findByRole('button', { name: 'Add bank account' }))
  fireEvent.change(screen.getByLabelText(/Account holder/), { target: { value: 'Sun Hospitals Pvt Ltd' } })
  fireEvent.change(screen.getByLabelText(/^Account number\s*\*?$/), { target: { value: '5010 0123 4567 89' } })
  fireEvent.change(screen.getByLabelText(/Account number again/), { target: { value: '50100123456788' } })
  fireEvent.change(screen.getByLabelText(/IFSC/), { target: { value: 'hdfc0000052' } })
  fireEvent.click(screen.getByRole('button', { name: 'Save bank account' }))
  expect(await screen.findByText('The two account numbers don’t match.')).toBeTruthy()
  fireEvent.change(screen.getByLabelText(/Account number again/), { target: { value: '50100123456789' } })
  fireEvent.click(screen.getByRole('button', { name: 'Save bank account' }))
  const dialog = await screen.findByRole('dialog')
  fireEvent.change(within(dialog).getByLabelText(/Password/), { target: { value: 'nope' } })
  fireEvent.click(within(dialog).getByRole('button', { name: 'Confirm' }))
  expect(await within(dialog).findByText('That password is wrong.')).toBeTruthy()
  fireEvent.change(within(dialog).getByLabelText(/Password/), { target: { value: 'right-password' } })
  fireEvent.click(within(dialog).getByRole('button', { name: 'Confirm' }))
  await waitFor(() => expect(s.count('PUT /account/bank')).toBe(2))
  expect(s.calls.find((c) => c.route === 'PUT /account/bank')?.body).toMatchObject({ ifsc: 'HDFC0000052', type: 'current' })
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
})

test('a paper uploads as its own file; a wrong type is refused before sending', async () => {
  const s = open({ 'GET /account': { body: empty }, 'PUT /account/kyc/pan?name=pan%20card.pdf': { status: 204 } })
  const input = await screen.findByLabelText('Upload PAN card')
  fireEvent.change(input, { target: { files: [new File(['x'], 'pan.txt', { type: 'text/plain' })] } })
  expect(await screen.findByText('Not a PDF or picture')).toBeTruthy()
  fireEvent.change(input, { target: { files: [new File(['%PDF-'], 'pan card.pdf', { type: 'application/pdf' })] } })
  await waitFor(() => expect(s.count('PUT /account/kyc/pan?name=pan%20card.pdf')).toBe(1))
  expect(screen.queryByLabelText('Upload GST certificate')).toBeNull()
})

test('owner & security, and recent changes from the audit log', async () => {
  const s = open({ 'GET /account': { body: full }, 'POST /auth/password/change': [fail(422, 'invalid_input', 'Check', { password: 'Choose a new password, not the current one.' }), { status: 204 }] })
  await screen.findByText('Owner & security')
  await screen.findByText('Bank account changed')
  fireEvent.click(screen.getByRole('button', { name: 'Change' }))
  fireEvent.change(screen.getByLabelText('New password'), { target: { value: 'a long password 3' } })
  fireEvent.change(screen.getByLabelText('Repeat the password'), { target: { value: 'a long password 3' } })
  fireEvent.click(screen.getAllByRole('button', { name: 'Change' }).at(-1)!)
  await screen.findByText('Choose a new password, not the current one.')
  fireEvent.click(screen.getAllByRole('button', { name: 'Change' }).at(-1)!)
  await waitFor(() => expect(s.count('POST /auth/password/change')).toBe(2))
  expect(s.calls.findLast((c) => c.route === 'POST /auth/password/change')?.body).toEqual({ password: 'a long password 3' })
})

test('the owner hands ownership on with a code from each of the two', async () => {
  const mine = { name: 'Asha Rao', email: 'asha@sun.example', phone: '', username: '', passwordChangedAt: null, passwordAgeDays: 3, owner: true, ownerName: 'Asha Rao', lastLoginAt: null, question: true, admin: true }
  const ravi = { id: 'u2', name: 'Ravi Sen', login: 'active', employed: true, self: false, roles: [{ admin: true }] }
  const s = open({
    'GET /account': { body: full }, 'GET /account/me': { body: mine },
    'GET /staff': { body: { staff: [{ id: 'u1', name: 'Asha Rao', login: 'active', employed: true, self: true, roles: [{ admin: true }] }, ravi] } },
    'POST /account/owner/transfer': { body: { to: 'Ravi Sen', until: '2026-12-13T10:10:00Z' } },
    'POST /account/owner/transfer/confirm': [fail(401, 'bad_code', 'That code is wrong or has expired.'), { body: { owner: 'Ravi Sen' } }],
  })
  fireEvent.click(await screen.findByRole('button', { name: 'Transfer' }))
  fireEvent.click(await screen.findByRole('button', { name: 'Send the codes' }))
  expect(await screen.findByText('Choose an admin', { selector: 'span' })).toBeTruthy()
  fireEvent.change(screen.getByLabelText('New owner'), { target: { value: 'u2' } })
  fireEvent.click(screen.getByRole('button', { name: 'Send the codes' }))
  await screen.findByText('Codes sent to you and to Ravi Sen. Enter both.')
  fireEvent.change(screen.getByLabelText('Your code'), { target: { value: '111111' } })
  fireEvent.change(screen.getByLabelText('Ravi Sen’s code'), { target: { value: '222222' } })
  fireEvent.click(screen.getByRole('button', { name: 'Transfer ownership' }))
  await screen.findByText('That code is wrong or has expired.')
  fireEvent.click(screen.getByRole('button', { name: 'Transfer ownership' }))
  await waitFor(() => expect(s.count('POST /account/owner/transfer/confirm')).toBe(2))
  expect(s.calls.find((c) => c.route === 'POST /account/owner/transfer')?.body).toEqual({ to: 'u2' })
  expect(s.calls.findLast((c) => c.route === 'POST /account/owner/transfer/confirm')?.body).toEqual({ mine: '111111', theirs: '222222' })
})
