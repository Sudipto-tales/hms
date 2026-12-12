import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, expect, test, vi } from 'vitest'
import { fail, server } from '../../../test/server.ts'
import ConsoleApp from '../ConsoleApp.tsx'

const me = (role: string, ...permissions: string[]) => ({ user: { id: 'u1', name: 'Test', email: 'o@example.com', role }, permissions })
const support = me('support', 'console:view', 'reset:approve', 'persona:start')
const viewer = me('viewer', 'console:view')
const reset = (over = {}) => ({ id: 'r1', tenantId: 'a', hospital: 'Sun Hospital', slug: 'sun', userName: 'Asha Rao', email: 'asha@sun.example', phone: '+919830012345',
  status: 'pending', attempt: 1, ip: '1.2.3.4', requestedAt: '2026-12-12T10:00:00Z', decidedBy: '', decidedAt: null, reason: '', windowEnds: null, finishedAt: null, ...over })
const session = (over = {}) => ({ id: 's1', tenantId: 'a', hospital: 'Sun Hospital', slug: 'sun', userName: 'Asha Rao', by: 'Riya', reason: 'Ticket 42', write: false,
  status: 'active', started: '2026-12-12T10:00:00Z', expires: new Date(Date.now() + 20 * 60_000).toISOString(), ended: null, endedHow: '', ...over })

function open(path: string, routes: Parameters<typeof server>[1] = {}, who: unknown = support) {
  window.history.replaceState(null, '', path)
  const s = server('/api/v1/platform', {
    'GET /auth/me': { body: who },
    'GET /access/resets': { body: { requests: [reset(), reset({ id: 'r2', status: 'done', decidedBy: 'Riya' })] } },
    'GET /access/personas': { body: { sessions: [session()] } },
    ...routes,
  })
  render(<ConsoleApp />)
  return s
}
const click = async (name: string | RegExp) => userEvent.click(await screen.findByRole('button', { name }))
const last = (s: ReturnType<typeof server>, route: string) => s.calls.findLast((c) => c.route === route)?.body

beforeEach(() => { vi.spyOn(window, 'scrollTo').mockImplementation(() => {}) })

test('approve: the call-back box must be ticked', async () => {
  const s = open('/requests', { 'POST /tenants/a/resets/r1/approve': { status: 204 } })
  await screen.findByText('Waiting')
  screen.getByText('Completed')
  screen.getByRole('button', { name: /Password resets\s*1/ })
  await click('Approve · open 5 min')
  screen.getByText('+919830012345')
  await click('Approve & open 5-minute window')
  await screen.findByText('Confirm first')
  expect(s.count('POST /tenants/a/resets/r1/approve')).toBe(0)
  await userEvent.click(screen.getByLabelText('I confirmed the request with the account owner'))
  await click('Approve & open 5-minute window')
  await waitFor(() => expect(last(s, 'POST /tenants/a/resets/r1/approve')).toEqual({ confirmed: true }))
})

test('an open window counts down', async () => {
  open('/requests', { 'GET /access/resets': { body: { requests: [reset({ status: 'otp_sent', windowEnds: new Date(Date.now() + 125_000).toISOString(), decidedBy: 'Riya' })] } } })
  await screen.findByText('Window open')
  screen.getByRole('timer')
})

test('reject needs a reason; "Other" needs a note', async () => {
  const s = open('/requests', { 'POST /tenants/a/resets/r1/reject': [fail(409, 'already_decided', 'Someone has already dealt with this request.'), { status: 204 }] })
  await click('Reject')
  const dialog = await screen.findByRole('dialog')
  await userEvent.click(within(dialog).getByRole('button', { name: 'Reject' }))
  await screen.findByText('Choose a reason')
  await userEvent.click(screen.getByLabelText('Other'))
  await userEvent.click(within(dialog).getByRole('button', { name: 'Reject' }))
  expect(s.count('POST /tenants/a/resets/r1/reject')).toBe(0)
  await userEvent.click(screen.getByLabelText('Owner says they didn’t ask'))
  await userEvent.type(screen.getByLabelText('Note'), 'Called twice')
  await userEvent.click(within(dialog).getByRole('button', { name: 'Reject' }))
  await screen.findByText('Someone has already dealt with this request.')
  expect(last(s, 'POST /tenants/a/resets/r1/reject')).toEqual({ reason: 'Owner says they didn’t ask — Called twice' })
})

test('persona tab: active session, end it', async () => {
  const s = open('/requests', { 'POST /tenants/a/personas/s1/end': { status: 204 } })
  await click(/Persona access/)
  await screen.findByText('Session active')
  screen.getByText(/Reason: Ticket 42 · read-only/)
  await click('End session')
  await waitFor(() => expect(s.count('POST /tenants/a/personas/s1/end')).toBe(1))
})

test('a viewer has no access; the menu leaves it out', async () => {
  open('/requests', {}, viewer)
  await screen.findByText('No access')
  expect(screen.queryByRole('link', { name: 'Access Requests' })).toBeNull()
})

const tenant = { body: { tenant: { id: 'a', slug: 'sun', name: 'Sun Hospital', category: 'hospital', status: 'live', slugFixed: true, createdAt: '2026-12-11T10:00:00Z', lastChange: null, city: 'Kolkata', state: 'West Bengal', gstin: '', address: '', branches: 1, history: [], theme: null } } }
const admins = { body: { admins: [
  { id: 'u-asha', name: 'Asha Rao', email: 'asha@sun.example', status: 'active', locked: false, lastLoginAt: null, support: true, supportUntil: null },
  { id: 'u-ravi', name: 'Ravi Sen', email: 'ravi@sun.example', status: 'active', locked: false, lastLoginAt: null, support: false, supportUntil: null },
] } }

test('hospital users: start persona with a reason, then open the link', async () => {
  const s = open('/tenants/a/users', {
    'GET /tenants/a': tenant, 'GET /tenants/a/users': { body: { status: { invited: 0, active: 2, disabled: 0 }, roles: [] } }, 'GET /tenants/a/admins': admins,
    'POST /tenants/a/personas': [fail(403, 'no_consent', 'This person hasn’t allowed platform support to access their account.'), { status: 201, body: { url: 'http://sun.localhost:5173/persona#C0DE', seconds: 60 } }],
    'POST /tenants/a/admins/u-ravi/ask-consent': [{ status: 204 }, fail(429, 'too_soon', 'Already asked within the last hour.')],
  })
  await screen.findByText('Hasn’t allowed support access')
  await click('Ask for consent')
  await waitFor(() => expect(s.count('POST /tenants/a/admins/u-ravi/ask-consent')).toBe(1))
  await click('Ask for consent')
  await screen.findByText('Already asked within the last hour.')

  await click('Start persona')
  await click('Start 30-min session')
  await screen.findByText('Say why, in at least 3 characters.')
  await userEvent.type(screen.getByLabelText(/Reason \(shown to the tenant\)/), 'Ticket 42')
  await click('Start 30-min session')
  await screen.findByText('This person hasn’t allowed platform support to access their account.')
  await userEvent.click(screen.getByLabelText(/Allow changes/))
  await click('Start 30-min session')
  const link = await screen.findByRole('link', { name: /Open Sun Hospital/ })
  expect(link.getAttribute('href')).toBe('http://sun.localhost:5173/persona#C0DE')
  expect(link.getAttribute('target')).toBe('_blank')
  expect(last(s, 'POST /tenants/a/personas')).toEqual({ userId: 'u-asha', reason: 'Ticket 42', write: true })
})
