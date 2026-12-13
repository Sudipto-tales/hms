import { act, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { fail, server, type Reply } from '../../../test/server.ts'
import HospitalApp from '../HospitalApp.tsx'
import type { Me } from '../session.ts'
import { ADMIN_PERMS } from '../../../test/fixtures.ts'

const me = (over: Partial<Me> = {}): Me => ({ user: { id: 'u1', name: 'Asha Rao', email: 'asha@sun.example', admin: true }, perms: ADMIN_PERMS, modules: {}, terms: '', trustedUntil: null, subscription: null, contact: null, ...over })
const out = fail(401, 'not_signed_in')
const ok: Reply = { status: 204 }
const approved = { state: 'approved', seconds: 290, sentTo: 'a•••o@sun.example' }

let user = userEvent.setup()
function open(path: string, routes: Parameters<typeof server>[1] = {}) {
  window.history.replaceState(null, '', path)
  const s = server('/api/v1/app', { 'GET /tenant': { body: { name: 'Sun Hospital', slug: 'sun', status: 'live' } }, 'GET /auth/me': out, ...routes })
  render(<HospitalApp />)
  return s
}
const click = async (name: string | RegExp) => user.click(await screen.findByRole('button', { name }))
const type = async (label: string, text: string) => user.type(await screen.findByLabelText(label), text)
const code = async (digits: string) => { for (const [i, d] of [...digits].entries()) await type(`Digit ${i + 1}`, d) }
const tick = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms))

beforeEach(() => {
  vi.useFakeTimers({ shouldAdvanceTime: true })
  user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime })
  vi.spyOn(window, 'scrollTo').mockImplementation(() => {})
  HTMLCanvasElement.prototype.getContext = () => null
})
afterEach(() => { vi.useRealTimers(); vi.unstubAllGlobals() })

test('sign-in links to Forgot password', async () => {
  open('/login', { 'POST /auth/reset/status': { body: { state: 'none' } } })
  await user.click(await screen.findByRole('link', { name: 'Forgot password?' }))
  await screen.findByRole('heading', { name: 'Reset your password' })
})

test('the whole reset: ask, wait, approved, code, password, captcha, done', async () => {
  const s = open('/forgot', {
    'POST /auth/reset/status': [{ body: { state: 'none' } }, { body: { state: 'pending' } }, { body: { state: 'pending' } }, { body: approved },
      { body: { ...approved, state: 'otp_sent', wait: 30 } }, { body: { ...approved, state: 'otp_ok' } }],
    'POST /auth/reset/request': { body: { state: 'pending' } },
    'POST /auth/reset/send': { body: { wait: 30 } },
    'POST /auth/reset/code': [fail(401, 'bad_code', 'That code is wrong or has expired.'), ok],
    'POST /auth/reset/password': [{ body: { done: false, sum: '20 + 3' } }, { body: { done: false, sum: '30 + 4' } }, { body: { done: true, sum: '' } }],
  })
  await click('The hospital’s admin')
  await type('Username or email', 'asha@sun.example')
  await click('Send request')
  await screen.findByText('Sent to HMS support')
  expect(s.calls.find((c) => c.route === 'POST /auth/reset/request')?.body).toEqual({ login: 'asha@sun.example', as: 'admin' })
  // Asked again every 3 seconds until approved.
  await tick(3000)
  await tick(3000)
  await screen.findByText('Approved — finish within 5 minutes')
  screen.getByText('4:50')
  await click('Send the code')
  await screen.findByText('Enter the code')
  await code('111111')
  await screen.findByText('That code is wrong or has expired.')
  await code('123456')
  await screen.findByText('Choose a new password')
  await type('New password', 'short')
  await click('Change password')
  await screen.findByText('Use at least 12 characters.')
  await user.clear(screen.getByLabelText('New password'))
  await type('New password', 'green-Teapot-77-river')
  await type('Repeat the password', 'green-Teapot-77-river')
  await click('Change password')
  const answer = await screen.findByLabelText('Your answer')
  await user.type(answer, '99')
  await user.click(screen.getAllByRole('button', { name: 'Change password' }).at(-1)!)
  await screen.findByText('Not quite — here’s a new one.')
  await user.type(screen.getByLabelText('Your answer'), '34')
  await user.click(screen.getAllByRole('button', { name: 'Change password' }).at(-1)!)
  await screen.findByText('Password changed')
  const sent = s.calls.filter((c) => c.route === 'POST /auth/reset/password').map((c) => c.body)
  expect(sent).toEqual([{ password: 'green-Teapot-77-river' }, { password: 'green-Teapot-77-river', answer: '99' }, { password: 'green-Teapot-77-river', answer: '34' }])
})

test('try later, rejected, and expired', async () => {
  open('/forgot', {
    'POST /auth/reset/status': [{ body: { state: 'none' } }, { body: { state: 'rejected', reason: 'Owner says they didn’t ask' } }],
    'POST /auth/reset/request': [fail(429, 'try_later', 'A request was sent a short while ago. Try again in 5 min.'), { body: { state: 'pending' } }],
  })
  await click('The hospital’s admin')
  await type('Username or email', 'asha@sun.example')
  await click('Send request')
  await screen.findByText('A request was sent a short while ago. Try again in 5 min.')
  expect((screen.getByLabelText('Username or email') as HTMLInputElement).value).toBe('asha@sun.example')
  await click('Send request')
  await screen.findByText('Not approved')
  screen.getByText('Reason: Owner says they didn’t ask')
  await click('Ask again')
  await screen.findByRole('button', { name: 'Continue' }) // the form starts over, on the staff path
})

test('the window running out asks the server, which says expired', async () => {
  const s = open('/forgot', { 'POST /auth/reset/status': [{ body: { ...approved, seconds: 2 } }, { body: { state: 'expired' } }] })
  await screen.findByText('0:02')
  for (let i = 0; i < 4; i++) await tick(1000)
  expect(s.count('POST /auth/reset/status')).toBe(2)
  await screen.findByText('Time ran out')
})

test('a step answered "expired" reloads the state', async () => {
  const s = open('/forgot', {
    'POST /auth/reset/status': [{ body: approved }, { body: { state: 'expired' } }],
    'POST /auth/reset/send': fail(410, 'reset_expired', 'The 5 minutes ran out.'),
  })
  await click('Send the code')
  await screen.findByText('Time ran out')
  expect(s.count('POST /auth/reset/status')).toBe(2)
})

test('persona link: redeems the code, shows the banner, and ends the session', async () => {
  const persona = { by: 'Riya (HMS)', write: false, ends: new Date(Date.now() + 30 * 60_000).toISOString() }
  const s = open('/persona#CODE123', {
    'POST /persona/redeem': { body: { me: me({ persona }) } },
    'POST /auth/logout': ok,
  })
  await screen.findByText(/Support session: Riya \(HMS\) \(HMS platform\) is acting as Asha Rao · read-only/)
  expect(s.calls.find((c) => c.route === 'POST /persona/redeem')?.body).toEqual({ code: 'CODE123' })
  expect(window.location.hash).toBe('')
  screen.getByText('30:00')
  await user.click(screen.getAllByRole('button', { name: 'End session' })[0])
  await waitFor(() => expect(s.count('POST /auth/logout')).toBe(1))
})

test('persona link that was used already', async () => {
  open('/persona#OLD', { 'POST /persona/redeem': fail(410, 'persona_code_invalid', 'This support link has expired or was already used.') })
  await screen.findByText('The support session didn’t open')
  screen.getByText('This support link has expired or was already used.')
})

test('support access: allow for 7 days, see sessions, turn off', async () => {
  const s = open('/support-access', {
    'GET /auth/me': { body: me() },
    'GET /account/support-access': { body: { allowed: false, until: null, sessions: [] } },
    'PUT /account/support-access': [
      { body: { allowed: true, until: '2026-12-19T10:00:00Z', sessions: [{ by: 'Riya (HMS)', reason: 'Ticket 42', write: false, started: '2026-12-12T10:00:00Z', ended: '2026-12-12T10:20:00Z', expires: '2026-12-12T10:30:00Z' }] } },
      { body: { allowed: false, until: null, sessions: [] } },
    ],
  })
  await screen.findByText('Off. HMS support can’t open your account.')
  screen.getByText('HMS support hasn’t opened your account.')
  await user.click(screen.getByRole('switch', { name: 'Allow platform support to access my account' }))
  await click('7 days')
  await click('Save')
  await screen.findByText('Ticket 42')
  expect(s.calls.find((c) => c.route === 'PUT /account/support-access')?.body).toEqual({ allow: true, hours: 168 })
  await user.click(screen.getByRole('switch', { name: 'Allow platform support to access my account' }))
  await click('Save')
  await waitFor(() => expect(s.calls.filter((c) => c.route === 'PUT /account/support-access').at(-1)?.body).toEqual({ allow: false }))
})

test('in a support session the consent switch is locked', async () => {
  open('/support-access', {
    'GET /auth/me': { body: me({ persona: { by: 'Riya (HMS)', write: false, ends: new Date(Date.now() + 600_000).toISOString() } }) },
    'GET /account/support-access': { body: { allowed: true, until: null, sessions: [] } },
  })
  await screen.findByText('Allowed until you turn it off.')
  expect((screen.getByRole('switch', { name: 'Allow platform support to access my account' }) as HTMLButtonElement).disabled).toBe(true)
  expect(screen.queryByRole('button', { name: 'Save' })).toBeNull()
})

test('staff: a code at once, sent to the phone or email on file', async () => {
  const s = open('/forgot', {
    'POST /auth/reset/status': [{ body: { state: 'none' } }, { body: { state: 'approved', seconds: 300 } }, { body: { state: 'otp_sent', seconds: 290, wait: 30 } }],
    'POST /auth/reset/request': { body: { state: 'approved' } },
    'POST /auth/reset/send': { body: { wait: 30 } },
  })
  await type('Username or email', 'priya.das')
  await click('Continue')
  await screen.findByText('Get a code — finish within 5 minutes')
  expect(s.calls.find((c) => c.route === 'POST /auth/reset/request')?.body).toEqual({ login: 'priya.das', as: 'staff' })
  await click('Send the code')
  await screen.findByText(/sent to the phone or email on your account/)
})
