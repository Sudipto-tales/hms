import { act, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { fail, server, type Reply } from '../../../test/server.ts'
import HospitalApp from '../HospitalApp.tsx'
import { visible } from '../menu.ts'
import type { Me } from '../session.ts'
import { ADMIN_PERMS } from '../../../test/fixtures.ts'

const me = (over: Partial<Me> = {}): Me => ({ user: { id: 'u1', name: 'Asha Rao', email: 'asha@sun.example', admin: true }, perms: ADMIN_PERMS, modules: {}, terms: '', trustedUntil: '2027-01-10T10:00:00Z', subscription: null, contact: null, ...over })
const check = { ticket: 'T1', name: 'Asha Rao', email: 'a•••@sun.example', question: 'birth_city' }
const out = fail(401, 'not_signed_in')
const ok: Reply = { status: 204 }

let user = userEvent.setup()
function open(path: string, routes: Parameters<typeof server>[1] = {}) {
  window.history.replaceState(null, '', path)
  const s = server('/api/v1/app', {
    'GET /tenant': { body: { name: 'Sun Hospital', slug: 'sun', status: 'setup' } },
    'GET /auth/me': out,
    'POST /auth/login': { body: { check } },
    'POST /auth/check/qr': { body: { url: 'http://sun.localhost:5173/verify#tok', image: 'data:image/png;base64,AA', seconds: 120 } },
    'POST /auth/check/status': { body: { state: 'waiting' } },
    'POST /auth/check/email': { body: { wait: 30 } },
    ...routes,
  })
  render(<HospitalApp />)
  return s
}
const click = async (name: string | RegExp) => user.click(await screen.findByRole('button', { name }))
const type = async (label: string, text: string) => user.type(await screen.findByLabelText(label), text)
const code = async (digits: string) => { for (const [i, d] of [...digits].entries()) await type(`Digit ${i + 1}`, d) }
const body = (s: ReturnType<typeof server>, route: string) => s.calls.findLast((c) => c.route === route)?.body
const tick = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms))

async function password() {
  await type('Username or email', 'asha@sun.example')
  await type('Password', 'a long password')
  await click('Sign in')
}
async function another(name: RegExp) {
  await password()
  await click('Try another way')
  await click(name)
}

beforeEach(() => {
  vi.useFakeTimers({ shouldAdvanceTime: true })
  user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime })
  vi.spyOn(window, 'scrollTo').mockImplementation(() => {})
  HTMLCanvasElement.prototype.getContext = () => null
})
afterEach(() => { vi.useRealTimers(); vi.unstubAllGlobals() })

test('a trusted device: password, welcome, then the page that was asked for', async () => {
  const s = open('/beds', { 'POST /auth/login': { body: { me: me() } } })
  await password()
  await screen.findByText('Welcome, Asha Rao')
  screen.getByText('10 Jan 2027')
  expect(body(s, 'POST /auth/login')).toEqual({ login: 'asha@sun.example', password: 'a long password' })
  for (let i = 0; i < 6; i++) await tick(1000)
  await screen.findByRole('button', { name: 'Your account' })
  expect(window.location.pathname).toBe('/beds')
})

test('wrong password, bad input, and the eye', async () => {
  open('/login', { 'POST /auth/login': [fail(401, 'bad_credentials', 'Email or password is incorrect.'), fail(422, 'invalid_input', 'Check', { login: 'Enter a valid email.' })] })
  await password()
  await screen.findByText('Email or password is incorrect.')
  await click('Sign in')
  await screen.findByText('Enter a valid email.')
  expect(screen.getByLabelText('Username or email').getAttribute('aria-invalid')).toBe('true')
  await click('Show password')
  expect(screen.getByLabelText('Password').getAttribute('type')).toBe('text')
})

test('a double click signs in once', async () => {
  const s = open('/login', { 'POST /auth/login': () => new Promise<Reply>(() => {}) })
  await type('Username or email', 'asha@sun.example')
  await type('Password', 'x')
  await user.dblClick(screen.getByRole('button', { name: 'Sign in' }))
  expect(s.count('POST /auth/login')).toBe(1)
})

test('QR code: waiting, scanned, verified', async () => {
  const s = open('/login', { 'POST /auth/check/status': [{ body: { state: 'waiting' } }, { body: { state: 'scanned' } }, { body: { me: me() } }] })
  await password()
  await screen.findByAltText('QR code to open on your phone')
  expect(body(s, 'POST /auth/check/qr')).toEqual({ ticket: 'T1' })
  screen.getByText('Waiting for you to scan…')
  await tick(2100)
  await tick(2100)
  await screen.findByText('Opened on your phone')
  await tick(2100)
  await screen.findByText('Welcome, Asha Rao')
  await tick(5000)
  expect(s.count('POST /auth/check/status')).toBe(3)
})

test('QR code: expired, then a new one', async () => {
  const s = open('/login', { 'POST /auth/check/status': { body: { state: 'expired' } } })
  await password()
  await screen.findByAltText('QR code to open on your phone')
  await tick(2100)
  await screen.findByText('Code expired')
  await tick(5000)
  expect(s.count('POST /auth/check/status')).toBe(1)
  await click('Get new code')
  await waitFor(() => expect(s.count('POST /auth/check/qr')).toBe(2))
})

test('QR code: denied on the phone goes back to the password with the reason', async () => {
  const s = open('/login', { 'POST /auth/check/status': fail(403, 'sign_in_denied', 'This sign-in was blocked from your phone.') })
  await password()
  await screen.findByAltText('QR code to open on your phone')
  await tick(2100)
  await screen.findByText('This sign-in was blocked from your phone.')
  expect((screen.getByLabelText('Password') as HTMLInputElement).value).toBe('')
  await tick(5000)
  expect(s.count('POST /auth/check/status')).toBe(1)
})

test('leaving the QR code stops asking about it', async () => {
  const s = open('/login')
  await another(/Answer your security question/)
  const asked = s.count('POST /auth/check/status')
  await tick(6000)
  expect(s.count('POST /auth/check/status')).toBe(asked)
})

test('security question: empty, wrong, right', async () => {
  const s = open('/login', { 'POST /auth/check/question': [fail(401, 'bad_answer', 'That answer is not right.'), { body: { me: me() } }] })
  await another(/Answer your security question/)
  await screen.findByText('In which city were you born?')
  await click('Verify')
  await screen.findByText('Type your answer first.')
  expect(s.count('POST /auth/check/question')).toBe(0)
  await type('Your answer', 'Pune')
  await click('Verify')
  await screen.findByText('That answer is not right.')
  await click('Verify')
  await screen.findByText('Welcome, Asha Rao')
  expect(body(s, 'POST /auth/check/question')).toEqual({ ticket: 'T1', answer: 'Pune' })
})

test('no security question saved: not offered', async () => {
  open('/login', { 'POST /auth/login': { body: { check: { ...check, question: '' } } } })
  await password()
  await click('Try another way')
  await screen.findByRole('button', { name: /Get a code by email/ })
  expect(screen.queryByRole('button', { name: /security question/ })).toBeNull()
})

test('email code, then the captcha', async () => {
  const s = open('/login', {
    'POST /auth/check/code': [fail(401, 'bad_code', 'That code is not right.'), { body: { sum: '7 + 4' } }],
    'POST /auth/check/sum': [{ body: { sum: '9 − 2' } }, { body: { sum: '3 × 3' } }, { body: { me: me() } }],
  })
  await another(/Get a code by email/)
  await screen.findByText('Enter the code')
  await waitFor(() => expect(s.count('POST /auth/check/email')).toBe(1))
  await code('111111')
  await screen.findByText('That code is not right.')
  expect((screen.getByLabelText('Digit 1') as HTMLInputElement).value).toBe('')
  await code('123456')
  await screen.findByRole('img', { name: 'Captcha: 7 plus 4' })
  await click('Continue')
  await screen.findByText('Enter the answer.')
  await click('New puzzle')
  await screen.findByRole('img', { name: 'Captcha: 9 minus 2' })
  expect(body(s, 'POST /auth/check/sum')).toEqual({ ticket: 'T1', answer: '' })
  await type('Your answer', '5')
  await click('Continue')
  await screen.findByRole('img', { name: 'Captcha: 3 times 3' })
  screen.getByText('Not quite — here’s a new one.')
  await type('Your answer', '9')
  await click('Continue')
  await screen.findByText('Welcome, Asha Rao')
})

test('email code: another only after the wait', async () => {
  const s = open('/login')
  await another(/Get a code by email/)
  const wait = await screen.findByRole('button', { name: /Resend in/ })
  expect((wait as HTMLButtonElement).disabled).toBe(true)
  for (let i = 0; i < 31; i++) await tick(1000)
  await click('Resend code')
  await waitFor(() => expect(s.count('POST /auth/check/email')).toBe(2))
  await screen.findByRole('button', { name: /Resend in/ })
})

test('the check timing out goes back to the password', async () => {
  open('/login', { 'POST /auth/check/question': fail(401, 'ticket_expired', 'That took too long. Sign in again.') })
  await another(/Answer your security question/)
  await type('Your answer', 'Pune')
  await click('Verify')
  await screen.findByText('That took too long. Sign in again.')
  screen.getByLabelText('Password')
})

const info = { name: 'Asha Rao', device: 'Chrome on Windows', ip: '203.0.113.7', at: '2026-12-11T10:00:00Z', sentTo: 'a•••@sun.example', wait: 30 }

test('phone page: wrong code, then verified', async () => {
  const s = open('/verify#tok', { 'POST /verify/open': { body: info }, 'POST /verify/code': [fail(422, 'invalid_input', 'Check', { code: 'That code is not right.' }), ok] })
  await screen.findByText('Is this you signing in?')
  screen.getByText('Chrome on Windows')
  screen.getByText('203.0.113.7')
  await code('111111')
  await screen.findByText('That code is not right.')
  await code('123456')
  await screen.findByText('You’re verified')
  expect(body(s, 'POST /verify/code')).toEqual({ token: 'tok', code: '123456' })
})

test('phone page: this was not me', async () => {
  const s = open('/verify#tok', { 'POST /verify/open': { body: info }, 'POST /verify/deny': ok })
  await click('This wasn’t me')
  await screen.findByText('Sign-in blocked')
  expect(body(s, 'POST /verify/deny')).toEqual({ token: 'tok' })
})

test('phone page: expired, no token, damaged token, no connection', async () => {
  const s = open('/verify#tok', { 'POST /verify/open': fail(410, 'link_expired') })
  await screen.findByText('This code has expired')
  const go = async (hash: string) => act(async () => { window.location.hash = hash; await vi.advanceTimersByTimeAsync(50) })
  s.set('POST /verify/open', fail(422, 'invalid_input', 'Check', { token: 'bad' }))
  await go('#bad')
  await screen.findByText('Link not valid')
  s.set('POST /verify/open', fail(500, 'server_error'))
  await go('#other')
  await screen.findByText('This could not be loaded.')
  s.set('POST /verify/open', { body: info })
  await click('Try again')
  await screen.findByText('Is this you signing in?')
})

const invite = { body: { name: 'Asha Rao', email: 'asha@sun.example', questions: ['birth_city', 'first_school'] } }

test('invite: checks each field, saves once, then sign-in', async () => {
  const s = open('/invite#inv', { 'POST /invites/open': invite, 'POST /invites/accept': ok })
  await click('Set password')
  await screen.findByText('Use at least 3 characters.')
  expect(document.querySelectorAll('[aria-invalid=true]')).toHaveLength(3)
  expect(s.count('POST /invites/accept')).toBe(0)
  const [first, second] = document.querySelectorAll<HTMLInputElement>('input[type=password]')
  await user.type(first, 'correct horse battery')
  await user.type(second, 'correct horse')
  await user.selectOptions(screen.getByLabelText(/Security question/), 'first_school')
  await type('Your answer', 'Hilltop')
  await click('Set password')
  expect(s.count('POST /invites/accept')).toBe(0)
  await user.type(second, ' battery')
  await user.dblClick(screen.getByRole('button', { name: 'Set password' }))
  await screen.findByText('Your account is ready')
  expect(s.count('POST /invites/accept')).toBe(1)
  expect(body(s, 'POST /invites/accept')).toEqual({ token: 'inv', password: 'correct horse battery', question: 'first_school', answer: 'Hilltop' })
  await click(/sign.in/i)
  await screen.findByLabelText('Username or email')
})

test('invite: the server refuses the password', async () => {
  open('/invite#inv', { 'POST /invites/open': invite, 'POST /invites/accept': fail(422, 'invalid_input', 'Check', { password: 'This password is too common.' }) })
  await screen.findByText('Set up your account')
  for (const f of document.querySelectorAll<HTMLInputElement>('input[type=password]')) await user.type(f, 'password1234')
  await user.selectOptions(screen.getByLabelText(/Security question/), 'birth_city')
  await type('Your answer', 'Pune')
  await click('Set password')
  await screen.findByText('This password is too common.')
})

test('invite: used or expired', async () => {
  open('/invite#inv', { 'POST /invites/open': fail(410, 'invite_invalid') })
  await screen.findByText(/This invite link has expired or was already used/)
})

test('terms come before anything else', async () => {
  const s = open('/', { 'GET /auth/me': { body: me({ terms: 'draft-1' }) }, 'POST /auth/terms': ok })
  const accept = await screen.findByRole('button', { name: 'Accept and continue' })
  expect(screen.queryByRole('button', { name: 'Your account' })).toBeNull()
  expect((accept as HTMLButtonElement).disabled).toBe(true)
  await user.click(screen.getByRole('checkbox'))
  await user.click(accept)
  await screen.findByRole('button', { name: 'Your account' })
  expect(body(s, 'POST /auth/terms')).toEqual({ version: 'draft-1' })
})

test('forget this device, then sign out', async () => {
  const s = open('/', { 'GET /auth/me': { body: me() }, 'POST /auth/device/forget': ok, 'POST /auth/logout': ok })
  const account = async (item: string) => {
    await click('Your account')
    await user.click(await screen.findByRole('menuitem', { name: item }))
  }
  await account('Forget this device')
  await screen.findByText('Device forgotten')
  await click('Your account')
  expect(screen.queryByRole('menuitem', { name: 'Forget this device' })).toBeNull()
  await click('Your account')
  await account('Sign out')
  await screen.findByLabelText('Username or email')
  expect(s.count('POST /auth/logout')).toBe(1)
})

test('30 minutes idle signs out and says why', async () => {
  const s = open('/', { 'GET /auth/me': { body: me() } })
  await screen.findByRole('button', { name: 'Your account' })
  s.set('GET /auth/me', fail(401, 'idle_timeout', 'Signed out after 30 minutes without activity.'))
  // The hospital is asked about every 10 s, but that must not count as activity.
  await tick(31 * 60_000)
  await screen.findByText('Signed out after 30 minutes without activity.')
})

test('the menu hides a module that is off and keeps one that is paused', () => {
  const entries = [{ to: '/' }, { to: '/lab', module: 'lab' }, { to: '/pos', module: 'pos' }, { to: '/beds', module: 'beds' }]
  expect(visible(entries, { modules: { lab: 'on', pos: 'paused' }, user: { id: 'u', name: 'A', email: 'a@b.c', admin: false }, subscription: null }).map((e) => e.to)).toEqual(['/', '/lab', '/pos'])
})
