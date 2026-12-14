import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, expect, test, vi } from 'vitest'
import { fail, server } from '../../../test/server.ts'
import ConsoleApp from '../ConsoleApp.tsx'

const me = (role: string, ...permissions: string[]) => ({ user: { id: 'u1', name: 'Asha Owner', email: 'o@example.com', role }, permissions })
const owner = me('owner', 'console:view', 'health:view', 'system:view')
const row = (key: string, status: string, value: string, over = {}) => ({ key, name: key === 'core.worker' ? 'Worker heartbeat' : 'PostgreSQL', threshold: '< 60 s old', severity: 'critical', everySecs: 60, status, value, detail: status === 'fail' ? 'the worker isn’t running' : '', at: '2026-12-12T09:00:00Z', runbook: 'Start the worker.', ...over })
const report = (worker = 'fail') => ({ body: {
  status: worker, counts: { ok: 1, [worker]: 1 }, lastRun: '2026-12-12T09:00:00Z', full: true,
  groups: [{ key: 'core', status: worker, counts: { ok: 1, [worker]: 1 }, checks: [row('core.worker', worker, worker === 'ok' ? '3 s ago' : 'no heartbeat'), row('core.postgres', 'ok', '2 ms')] }],
} })
const summary = { body: { status: 'warn', counts: { ok: 5, warn: 1 }, lastRun: '2026-12-12T09:00:00Z', full: false, groups: [{ key: 'core', status: 'warn', counts: { ok: 5, warn: 1 } }] } }

function open(routes: Parameters<typeof server>[1] = {}, who: unknown = owner) {
  window.history.replaceState(null, '', '/system')
  const s = server('/api/v1/platform', { 'GET /auth/me': { body: who }, 'GET /syscheck': report(), 'GET /alerts?status=open': { body: { alerts: [] } }, 'GET /syscheck/core.worker/history': { body: { points: [{ at: '2026-12-12T08:59:00Z', status: 'ok', value: '3 s ago' }, { at: '2026-12-12T09:00:00Z', status: 'fail', value: 'no heartbeat' }] } }, ...routes })
  render(<ConsoleApp />)
  return s
}

beforeEach(() => { vi.spyOn(window, 'scrollTo').mockImplementation(() => {}) })

test('a failing check: red banner, the row open with its history and what to do', async () => {
  open()
  await screen.findByText('1 failure')
  const core = screen.getByRole('region', { name: 'Core services' })
  within(core).getByText('Failing')
  within(core).getByText('no heartbeat')
  within(core).getByText('the worker isn’t running')
  within(core).getByText('Start the worker.')
  await within(core).findByRole('img', { name: '2 results in the last 24 hours, 1 not healthy' })
  expect(within(core).getByRole('button', { name: /^PostgreSQL/ }).getAttribute('aria-expanded')).toBe('false')
})

test('Run all checks now: one run for two clicks, and the page shows its results', async () => {
  const s = open({ 'POST /syscheck/run': report('ok') })
  const runAll = await screen.findByRole('button', { name: 'Run all checks now' })
  fireEvent.click(runAll)
  fireEvent.click(runAll)
  await screen.findByText('Checks finished')
  expect(s.calls.filter((c) => c.route === 'POST /syscheck/run')).toHaveLength(1)
  expect(s.calls.find((c) => c.route === 'POST /syscheck/run')?.body).toEqual({})
  await screen.findByText('3 s ago', {}, { timeout: 5000 })
})

test('one check runs on its own; a refused run says why', async () => {
  const s = open({ 'POST /syscheck/run': [report('ok'), fail(429, 'too_soon', 'All checks ran less than a minute ago. Try again in a moment.')] })
  await userEvent.click(await screen.findByRole('button', { name: 'Run “Worker heartbeat” again' }))
  await waitFor(() => expect(s.calls.find((c) => c.route === 'POST /syscheck/run')?.body).toEqual({ key: 'core.worker' }))
  await userEvent.click(screen.getByRole('button', { name: 'Run all checks now' }))
  await screen.findByText('All checks ran less than a minute ago. Try again in a moment.')
})

test('Support and Viewer see one status per group, no checks and no Run', async () => {
  open({ 'GET /syscheck': summary }, me('viewer', 'console:view', 'health:view'))
  await screen.findByText('1 warning')
  screen.getByText(/Owners and Developers see each check/)
  screen.getByText('5 healthy · 1 warning')
  expect(screen.queryByRole('button', { name: 'Run all checks now' })).toBeNull()
  expect(screen.queryByText('PostgreSQL')).toBeNull()
})

test('Finance: no menu item and no access', async () => {
  const s = open({}, me('finance', 'console:view', 'account:view'))
  await screen.findByText('No access')
  expect(screen.queryByRole('link', { name: 'System Check' })).toBeNull()
  expect(s.calls.some((c) => c.route === 'GET /syscheck')).toBe(false)
})

test('a failed load can be retried', async () => {
  open({ 'GET /syscheck': [fail(500, 'server_error'), report('ok')] })
  await userEvent.click(await screen.findByRole('button', { name: 'Try again' }))
  await screen.findAllByText('All systems normal')
})

const alert = (over = {}) => ({ id: 'a1', key: 'core.worker', name: 'Worker heartbeat', severity: 'critical', status: 'open', message: 'Worker heartbeat: no heartbeat — the worker isn’t running', openedAt: '2026-12-12T09:00:00Z', ...over })

test('Hospitals tab: problems first, each hospital links to its page; All shows the healthy too', async () => {
  open({ 'GET /syscheck/tenants': { body: { hospitals: [
    { id: 't1', name: 'Moon Clinic', slug: 'moon', status: 'fail', problems: [{ key: 'subscription', status: 'fail', text: 'Subscription expired' }, { key: 'admin', status: 'warn', text: 'Tenant Admin without second check (no security question)' }] },
    { id: 't2', name: 'Sun Hospital', slug: 'sun', status: 'ok', problems: [] },
  ] } } })
  await userEvent.click(await screen.findByRole('button', { name: /Hospitals/ }))
  await screen.findByText('Subscription expired')
  screen.getByText('Tenant Admin without second check (no security question)')
  expect(screen.queryByText('Sun Hospital')).toBeNull()
  expect(screen.getByRole('link', { name: /Moon Clinic/ }).getAttribute('href')).toBe('/tenants/t1')
  await userEvent.click(screen.getByRole('button', { name: /All live/ }))
  screen.getByText('Sun Hospital')
})

test('Alerts tab: acknowledge once for two clicks, resolve; someone else first says so', async () => {
  let acked = false
  const s = open({
    'GET /alerts?status=open': () => ({ body: { alerts: [acked ? alert({ status: 'ack', ackedBy: 'Asha Owner' }) : alert()] } }),
    'POST /alerts/a1/ack': () => { acked = true; return {} }, 'POST /alerts/a1/resolve': fail(409, 'alert_changed', 'Someone already handled this alert. The list has been refreshed.'),
  })
  await userEvent.click(await screen.findByRole('button', { name: /^Alerts\s*\d*$/ }))
  const card = await screen.findByRole('article', { name: 'Worker heartbeat' })
  within(card).getByText('Critical')
  const ack = within(card).getByRole('button', { name: 'Acknowledge' })
  fireEvent.click(ack)
  fireEvent.click(ack)
  await screen.findByText('Acknowledged · Asha Owner')
  expect(s.count('POST /alerts/a1/ack')).toBe(1)
  await userEvent.click(screen.getByRole('button', { name: 'Resolve' }))
  await screen.findByText('Someone already handled this alert. The list has been refreshed.')
})

test('no alerts: says so', async () => {
  open({ 'GET /alerts?status=open': { body: { alerts: [] } } })
  await userEvent.click(await screen.findByRole('button', { name: /^Alerts\s*\d*$/ }))
  await screen.findByText('No alerts here.')
})
