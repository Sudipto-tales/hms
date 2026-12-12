import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, expect, test, vi } from 'vitest'
import { fail, server } from '../../test/server.ts'
import ConsoleApp from './ConsoleApp.tsx'

const me = (role: string, ...permissions: string[]) => ({ user: { id: 'u1', name: 'Asha Owner', email: 'o@example.com', role }, permissions })
const owner = me('owner', 'console:view', 'tenant:manage', 'account:view', 'reset:approve')
const board = (over = {}) => ({ body: {
  tiles: { live: 2, total: 4, mrrPaise: 933250, payments: 3, requests: 1, alerts: 2, renewing7: 1, stuck: 1 },
  attention: [
    { kind: 'check', check: 'core.worker', name: 'Worker heartbeat', status: 'fail', value: 'no heartbeat', daysLeft: 0 },
    { kind: 'payment', tenantId: 'a', name: 'Sun Hospital', amountPaise: 11798800, method: 'bank', utr: 'HDFC1', daysLeft: 0 },
    { kind: 'reset', tenantId: 'b', name: 'Moon Clinic', person: 'Asha Rao', daysLeft: 0 },
    { kind: 'grace', tenantId: 'b', name: 'Moon Clinic', daysLeft: -2 },
    { kind: 'setup', tenantId: 'c', name: 'Star', status: 'setup', daysLeft: 0 },
  ],
  categories: [{ key: 'hospital', live: 1, total: 3, mrrPaise: 833250 }, { key: 'clinic', live: 1, total: 1, mrrPaise: 100000 }],
  subs: { active: 2, grace: 1, expired: 0 },
  activity: [{ seq: 1, at: '2026-12-12T09:00:00Z', userId: 'u1', by: 'Asha Owner', action: 'platform.team.invited', targetType: '', targetId: '', ip: '', details: {} }],
  ...over } })

function open(routes: Parameters<typeof server>[1] = {}, who: unknown = owner) {
  window.history.replaceState(null, '', '/')
  const s = server('/api/v1/platform', { 'GET /auth/me': { body: who }, 'GET /dashboard': board(), 'GET /tenants': { body: { tenants: [] } }, 'GET /tenants/b': fail(404, 'not_found'), ...routes })
  render(<ConsoleApp />)
  return s
}

beforeEach(() => { vi.spyOn(window, 'scrollTo').mockImplementation(() => {}) })

test('tiles, the attention list, categories and activity', async () => {
  open()
  await screen.findByText('Live tenants')
  screen.getByText('4 total')
  screen.getByText('Payments to verify')
  screen.getByText('Access requests')
  const list = screen.getByText('Needs attention').closest('section')!
  within(list).getByText(/submitted ₹1,17,988/)
  within(list).getByText(/password reset request/)
  within(list).getByText(/2 days past renewal/)
  within(list).getByText(/is not live yet \(Setting up\)/)
  screen.getByText('1/3')
  screen.getByText('platform.team.invited')
})

test('a row opens the right page', async () => {
  open()
  await userEvent.click(await screen.findByRole('button', { name: /grace period/ }))
  expect(window.location.pathname).toBe('/tenants/b/billing')
})

test('tiles a role can’t act on are left out; nothing waiting says all clear', async () => {
  open({ 'GET /dashboard': board({ tiles: { live: 0, total: 0, mrrPaise: 0, payments: null, requests: null, alerts: null, renewing7: 0, stuck: 0 }, attention: [], activity: [] }) }, me('viewer', 'console:view'))
  await screen.findByText('All clear.')
  expect(screen.queryByText('Payments to verify')).toBeNull()
  expect(screen.queryByText('Access requests')).toBeNull()
  expect(screen.queryByRole('button', { name: 'Add tenant' })).toBeNull()
})

test('a failed load can be retried', async () => {
  open({ 'GET /dashboard': [fail(500, 'server_error'), board()] })
  await userEvent.click(await screen.findByRole('button', { name: 'Try again' }))
  await screen.findByText('Live tenants')
})

test('a failing check comes first and opens System Check; the bell counts alerts and requests', async () => {
  open()
  const list = (await screen.findByText('Needs attention')).closest('section')!
  const first = within(list).getAllByRole('button')[0]
  expect(first.textContent).toContain('Worker heartbeat is failing: no heartbeat')
  screen.getByRole('button', { name: 'Alerts and requests (3)' })
  await userEvent.click(first)
  expect(window.location.pathname).toBe('/system')
  await userEvent.click(screen.getByRole('button', { name: 'Alerts and requests (3)' }))
  expect(window.location.pathname).toBe('/')
})
