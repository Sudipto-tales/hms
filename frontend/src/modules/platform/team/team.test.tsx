import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, expect, test, vi } from 'vitest'
import { fail, server } from '../../../test/server.ts'
import ConsoleApp from '../ConsoleApp.tsx'

const me = (role: string, ...permissions: string[]) => ({ user: { id: 'u1', name: 'Asha Owner', email: 'o@example.com', role }, permissions })
const owner = me('owner', 'console:view', 'team:manage')
const member = (over = {}) => ({ id: 'u2', name: 'Ravi Sen', email: 'ravi@hms.com', role: 'finance', status: 'active', locked: false, mfa: true, lastLoginAt: '2026-12-12T09:00:00Z', ...over })
const team = (...extra: object[]) => ({ body: { members: [member({ id: 'u1', name: 'Asha Owner', email: 'o@example.com', role: 'owner' }), member(), ...extra] } })

function open(routes: Parameters<typeof server>[1] = {}, who: unknown = owner) {
  window.history.replaceState(null, '', '/team')
  const s = server('/api/v1/platform', { 'GET /auth/me': { body: who }, 'GET /team': team(), ...routes })
  render(<ConsoleApp />)
  return s
}
const last = (s: ReturnType<typeof server>, route: string) => s.calls.findLast((c) => c.route === route)?.body
// The first test also waits for the lazy page to load, slow under a full make check.
const row = async (name: RegExp) => screen.findByRole('row', { name }, { timeout: 5000 })

beforeEach(() => { vi.spyOn(window, 'scrollTo').mockImplementation(() => {}) })

test('the team: you can’t change yourself; others have a role select and actions', async () => {
  open()
  const mine = await row(/Asha Owner/)
  within(mine).getByText('(you)')
  expect(within(mine).queryByRole('combobox')).toBeNull()
  expect(within(mine).queryByRole('button', { name: 'Disable' })).toBeNull()
  const ravi = await row(/Ravi Sen/)
  expect((within(ravi).getByRole('combobox', { name: 'Role of Ravi Sen' }) as HTMLSelectElement).value).toBe('finance')
  within(ravi).getByText('On')
  screen.getByText('What each role can do')
  screen.getByText('View tenants (never patient data)')
})

test('change a role; the server refusing puts it back', async () => {
  const s = open({ 'PUT /team/u2/role': [{ body: { member: member({ role: 'support' }) } }, fail(409, 'last_owner', 'The console needs at least one active Owner.')], 'GET /team': [team(), team()] })
  const ravi = await row(/Ravi Sen/)
  await userEvent.selectOptions(within(ravi).getByRole('combobox'), 'support')
  await waitFor(() => expect(last(s, 'PUT /team/u2/role')).toEqual({ role: 'support' }))
  await screen.findByText('Role changed; they sign in again')
  await userEvent.selectOptions(within(await row(/Ravi Sen/)).getByRole('combobox'), 'owner')
  await screen.findByText('The console needs at least one active Owner.')
  await waitFor(() => expect(s.count('GET /team')).toBe(2))
})

test('disable, then enable', async () => {
  const s = open({ 'POST /team/u2/disable': { body: { member: member({ status: 'disabled' }) } }, 'POST /team/u2/enable': { body: { member: member() } } })
  await userEvent.click(within(await row(/Ravi Sen/)).getByRole('button', { name: 'Disable' }))
  await within(await row(/Ravi Sen/)).findByText('Disabled')
  await userEvent.click(within(await row(/Ravi Sen/)).getByRole('button', { name: 'Enable' }))
  await waitFor(() => expect(s.count('POST /team/u2/enable')).toBe(1))
  await within(await row(/Ravi Sen/)).findByText('Active')
})

test('the menu: unlock a locked member, reset a lost phone, resend an invite', async () => {
  const s = open({
    'GET /team': team(member({ locked: true }), member({ id: 'u3', name: 'Mina Das', email: 'mina@hms.com', status: 'invited', mfa: false, lastLoginAt: null })),
    'POST /team/u2/unlock': { body: { member: member() } }, 'POST /team/u2/reset-mfa': { body: { member: member({ status: 'invited', mfa: false }), emailSent: true } },
    'POST /team/u3/invite': { body: { emailSent: false } },
  })
  const ravi = (await screen.findAllByRole('row', { name: /Ravi Sen/ }))[1]
  within(ravi).getByText('Locked')
  await userEvent.click(within(ravi).getByRole('button', { name: 'More for Ravi Sen' }))
  await userEvent.click(await screen.findByRole('menuitem', { name: 'Unlock sign-in' }))
  await waitFor(() => expect(s.count('POST /team/u2/unlock')).toBe(1))
  await userEvent.click(within((await screen.findAllByRole('row', { name: /Ravi Sen/ }))[1]).getByRole('button', { name: 'More for Ravi Sen' }))
  await userEvent.click(await screen.findByRole('menuitem', { name: 'Reset 2-step (lost phone)' }))
  await waitFor(() => expect(s.count('POST /team/u2/reset-mfa')).toBe(1))
  await userEvent.click(within(await row(/Mina Das/)).getByRole('button', { name: 'More for Mina Das' }))
  await userEvent.click(await screen.findByRole('menuitem', { name: 'Resend invite' }))
  await screen.findByText('The email didn’t go out. Try “Resend invite”.')
})

test('invite: checks the fields, then adds the member; the server’s field errors show', async () => {
  const s = open({ 'POST /team': [fail(422, 'invalid_input', 'Check the form.', { email: 'Someone on the team already uses this email.' }), { status: 201, body: { member: member({ id: 'u4', name: 'Neha Roy', email: 'neha@hms.com', role: 'support', status: 'invited', mfa: false }), emailSent: true } }] })
  await userEvent.click(await screen.findByRole('button', { name: 'Invite member' }))
  const dialog = await screen.findByRole('dialog')
  await userEvent.click(within(dialog).getByRole('button', { name: 'Send invite' }))
  within(dialog).getByText('This is required.')
  within(dialog).getByText('Enter a valid email.')
  expect(s.count('POST /team')).toBe(0)
  await userEvent.type(within(dialog).getByLabelText(/Full name/), 'Neha Roy')
  await userEvent.type(within(dialog).getByLabelText(/Work email/), 'neha@hms.com')
  await userEvent.selectOptions(within(dialog).getByLabelText('Role'), 'support')
  await userEvent.click(within(dialog).getByRole('button', { name: 'Send invite' }))
  await within(dialog).findByText('Someone on the team already uses this email.')
  await userEvent.click(within(dialog).getByRole('button', { name: 'Send invite' }))
  await screen.findByRole('row', { name: /Neha Roy/ })
  expect(last(s, 'POST /team')).toEqual({ name: 'Neha Roy', email: 'neha@hms.com', role: 'support' })
  expect(screen.queryByRole('dialog')).toBeNull()
})

test('only Owners see the team', async () => {
  open({}, me('finance', 'console:view'))
  await screen.findByText('No access')
  expect(screen.queryByRole('link', { name: 'Platform Team' })).toBeNull()
})
