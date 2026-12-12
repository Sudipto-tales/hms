import { act, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { fail, server } from '../../test/server.ts'
import { platform } from './api.ts'
import ConsoleApp from './ConsoleApp.tsx'

const me = { user: { id: 'u1', name: 'Test Owner', email: 'owner@example.com', role: 'owner' }, permissions: ['console:view'] }
const out = fail(401, 'not_signed_in', 'Please sign in.')
const elsewhere = fail(401, 'signed_in_elsewhere', 'Signed out because this account signed in elsewhere.')
const codes = ['AAAA', 'BBBB', 'CCCC']

const emptyBoard = { tiles: { live: 0, total: 0, mrrPaise: 0, payments: null, requests: null, renewing7: 0, stuck: 0 }, attention: [], categories: [], subs: { active: 0, grace: 0, expired: 0 }, activity: [] }
function open(path: string, routes: Parameters<typeof server>[1]) {
  window.history.replaceState(null, '', path)
  const s = server('/api/v1/platform', { 'GET /auth/me': out, 'GET /dashboard': { body: emptyBoard }, ...routes })
  render(<ConsoleApp />)
  return s
}
const click = async (name: string | RegExp) => userEvent.click(await screen.findByRole('button', { name }))
const type = async (label: string, text: string) => userEvent.type(await screen.findByLabelText(label), text)
const signedInPage = () => screen.findByRole('heading', { level: 1, name: 'Dashboard' })

async function password() {
  await type('Email', 'owner@example.com')
  await type('Password', 'correct horse battery')
  await click('Continue')
}

beforeEach(() => { vi.spyOn(window, 'scrollTo').mockImplementation(() => {}) })
afterEach(() => { vi.useRealTimers(); vi.unstubAllGlobals() })

test('sign in: password, then code, then the dashboard with name and role', async () => {
  const s = open('/', { 'POST /auth/login': { body: { ticket: 'T' } }, 'POST /auth/mfa': { body: me } })
  await password()
  await screen.findByText('2-step verification')
  await userEvent.keyboard('123456')
  await signedInPage()
  screen.getByText('Good day, Test. Here is every tenant on the platform.')
  screen.getByText('Test · Owner')
  expect(s.calls.find((c) => c.route === 'POST /auth/login')?.body).toEqual({ email: 'owner@example.com', password: 'correct horse battery' })
  expect(s.calls.filter((c) => c.route === 'POST /auth/mfa').map((c) => c.body)).toEqual([{ ticket: 'T', code: '123456' }])
})

test('wrong password: message, email kept, no code step', async () => {
  open('/login', { 'POST /auth/login': fail(401, 'bad_credentials', 'Email or password is incorrect.') })
  await password()
  await screen.findByText('Email or password is incorrect.')
  expect((screen.getByLabelText('Email') as HTMLInputElement).value).toBe('owner@example.com')
})

test('bad email shows under the email field', async () => {
  open('/login', { 'POST /auth/login': fail(422, 'invalid_input', 'Please correct', { email: 'Enter a valid email address.' }) })
  await password()
  await screen.findByText('Enter a valid email address.')
  expect(screen.getByLabelText('Email').getAttribute('aria-invalid')).toBe('true')
})

test('wrong code empties the boxes; a used-up ticket goes back to the password', async () => {
  open('/login', { 'POST /auth/login': { body: { ticket: 'T' } }, 'POST /auth/mfa': [fail(401, 'bad_code', 'That code is wrong.'), fail(401, 'ticket_expired', 'Please start again.')] })
  await password()
  await screen.findByText('2-step verification')
  await userEvent.keyboard('111111')
  await screen.findByText('That code is wrong.')
  expect(screen.getAllByRole<HTMLInputElement>('textbox').every((b) => b.value === '')).toBe(true)
  await userEvent.keyboard('222222')
  await screen.findByText('Please start again.')
  screen.getByLabelText('Password')
})

test('too few digits never reach the server', async () => {
  const s = open('/login', { 'POST /auth/login': { body: { ticket: 'T' } } })
  await password()
  await screen.findByText('2-step verification')
  await userEvent.keyboard('12{Enter}')
  await screen.findByText('Enter all 6 digits.')
  expect(s.count('POST /auth/mfa')).toBe(0)
})

test('a recovery code signs in and says how many are left', async () => {
  const s = open('/login', { 'POST /auth/login': { body: { ticket: 'T' } }, 'POST /auth/mfa': { body: { ...me, recoveryCodesLeft: 9 } } })
  await password()
  await click(/Use a recovery code/)
  await type('Recovery code', 'ABCD-EFGH')
  await click('Verify & sign in')
  await signedInPage()
  await screen.findByText(/^9 left/)
  expect(s.calls.find((c) => c.route === 'POST /auth/mfa')?.body.code).toBe('ABCD-EFGH')
})

test('signed in elsewhere: the old tab says why', async () => {
  const s = open('/', { 'GET /auth/me': { body: me } })
  await signedInPage()
  s.set('GET /auth/me', elsewhere)
  // The focus listener is attached in an effect just after the page paints: focus again until it has heard one.
  await waitFor(() => {
    act(() => { window.dispatchEvent(new Event('focus')) })
    screen.getByText('Signed out because this account signed in elsewhere.')
  })
})

test('sign out returns to a plain sign-in page', async () => {
  const s = open('/', { 'GET /auth/me': { body: me }, 'POST /auth/logout': { status: 204 } })
  await signedInPage()
  await click('Sign out')
  await screen.findByText('Platform sign in')
  expect(s.count('POST /auth/logout')).toBe(1)
  expect(screen.queryByRole('status')).toBeNull()
})

test('idle: asks the server nothing until 15 minutes have passed, then signs out', async () => {
  vi.useFakeTimers({ shouldAdvanceTime: true })
  const s = open('/', { 'GET /auth/me': [{ body: me }, fail(401, 'idle_timeout', 'Signed out after 15 minutes without activity.')] })
  await signedInPage()
  await screen.findByText('All clear.') // the page's own call, then nothing
  const before = s.calls.length
  await act(() => vi.advanceTimersByTimeAsync(14.9 * 60_000))
  expect(s.calls.length).toBe(before)
  await act(() => vi.advanceTimersByTimeAsync(40_000))
  await screen.findByText('Signed out after 15 minutes without activity.')
})

test('idle with the server unreachable still hides the page', async () => {
  vi.useFakeTimers({ shouldAdvanceTime: true })
  const s = open('/', { 'GET /auth/me': { body: me } })
  await signedInPage()
  s.set('GET /auth/me', () => { throw new Error('down') })
  await act(() => vi.advanceTimersByTimeAsync(16 * 60_000))
  await screen.findByText('Platform sign in')
})

test('server down on opening: an error with a retry, not the sign-in page', async () => {
  const s = open('/', { 'GET /auth/me': fail(500, 'server_error') })
  await screen.findByText('This could not be loaded.')
  s.set('GET /auth/me', { body: me })
  await click('Try again')
  await signedInPage()
})

test('unknown address', async () => {
  open('/nope', { 'GET /auth/me': { body: me } })
  await screen.findByText('Page not found')
})

const accept = { 'POST /invites/accept': { body: { ticket: 'S' } }, 'POST /mfa/setup': { body: { secret: 'KEY', qr: 'data:image/png;base64,' } } }
async function setPassword() {
  await type('New password', 'correct horse battery')
  await type('Repeat the password', 'correct horse battery')
  await click('Continue')
}

test('invite: password, QR, codes; the dashboard only after ticking "saved"', async () => {
  const s = open('/invite#tok', { ...accept, 'POST /mfa/confirm': { body: { ...me, recoveryCodes: codes } } })
  await setPassword()
  await screen.findByAltText('QR code for your authenticator app')
  await userEvent.keyboard('123456')
  for (const c of codes) await screen.findByText(c)
  const go = screen.getByRole<HTMLButtonElement>('button', { name: 'Go to the dashboard' })
  expect(go.disabled).toBe(true)
  await userEvent.click(screen.getByRole('checkbox'))
  await userEvent.click(go)
  await signedInPage()
  expect(window.location.hash).toBe('')
  // a second setup call would make the QR on screen useless
  expect(s.count('POST /mfa/setup')).toBe(1)
  expect(s.calls.find((c) => c.route === 'POST /invites/accept')?.body).toEqual({ token: 'tok', password: 'correct horse battery' })
})

test('invite: short or different passwords never reach the server', async () => {
  const s = open('/invite#tok', accept)
  await type('New password', 'short')
  await click('Continue')
  await screen.findByText('Use at least 12 characters.')
  await type('New password', ' but longer now')
  await type('Repeat the password', 'different')
  await click('Continue')
  await screen.findByText("The passwords don't match.")
  expect(s.count('POST /invites/accept')).toBe(0)
})

test('invite: a weak password is explained under its field', async () => {
  open('/invite#tok', { 'POST /invites/accept': fail(422, 'invalid_input', 'x', { password: 'Too easy to guess.' }) })
  await setPassword()
  await screen.findByText('Too easy to guess.')
  expect(screen.getByLabelText('New password').getAttribute('aria-invalid')).toBe('true')
})

test.each([
  ['used', '/invite#tok', fail(410, 'invite_invalid', 'already used')],
  ['damaged', '/invite#tok', fail(422, 'invalid_input', 'x', { token: 'This is too long.' })],
])('invite: a %s link is a dead end', async (_, path, reply) => {
  open(path, { 'POST /invites/accept': reply })
  await setPassword()
  await screen.findByText("This link doesn't work")
})

test('invite: no token', async () => {
  open('/invite', {})
  await screen.findByText("This link doesn't work")
})

test('invite: the QR code can be retried without a new password', async () => {
  const s = open('/invite#tok', { ...accept, 'POST /mfa/setup': [fail(500, 'server_error'), { body: { secret: 'KEY', qr: 'data:,' } }] })
  await setPassword()
  await click('Try again')
  await screen.findByAltText('QR code for your authenticator app')
  expect(s.count('POST /invites/accept')).toBe(1)
})

test('sensitive action: wrong password stays in the dialog, the right one repeats the action', async () => {
  const s = open('/', { 'GET /auth/me': { body: me }, 'POST /x': [fail(403, 'reauth_required'), { body: { ok: 1 } }], 'POST /auth/reauth': [fail(403, 'bad_credentials', 'The password or code is incorrect.'), { status: 204 }] })
  await signedInPage()
  const result = platform.post('/x', {})
  await type('Password', 'pw')
  await type('Code', '123456')
  await click('Confirm')
  await screen.findByText('The password or code is incorrect.')
  await click('Confirm')
  expect(await result).toEqual({ ok: 1 })
  expect(screen.queryByRole('dialog')).toBeNull()
  expect(s.count('POST /x')).toBe(2)
})

test('sensitive action: signed out meanwhile closes the dialog and ends the wait', async () => {
  open('/', { 'GET /auth/me': { body: me }, 'POST /x': fail(403, 'reauth_required'), 'POST /auth/reauth': elsewhere })
  await signedInPage()
  const result = platform.post('/x', {}).catch((e) => e.code)
  await type('Password', 'pw')
  await click('Confirm')
  await screen.findByText('Platform sign in')
  expect(screen.queryByRole('dialog')).toBeNull()
  expect(await result).toBe('cancelled')
})
