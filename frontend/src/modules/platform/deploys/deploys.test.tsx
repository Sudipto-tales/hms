import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, expect, test, vi } from 'vitest'
import { fail, server } from '../../../test/server.ts'
import ConsoleApp from '../ConsoleApp.tsx'

const me = (role: string, ...permissions: string[]) => ({ user: { id: 'u1', name: 'Dev Roy', email: 'd@example.com', role }, permissions })
const dev = me('developer', 'console:view', 'deployment:view', 'system:view', 'health:view')
const run = (version: string) => ({ version, commit: 'abc1234def', host: 'api-1', startedAt: '2026-12-12T09:00:00Z', by: 'ci' })
const deploys = (worker = 'v1.1.0', schema = { version: 23, dirty: false, expected: 23, name: '000023_deployments' }) => ({ body: {
  env: 'production', schema, live: { api: run('v1.1.0'), worker: run(worker) },
  releases: [
    { version: 'v1.1.0', commit: 'abc1234def', env: 'production', firstAt: '2026-12-12T09:00:00Z', lastAt: '2026-12-12T09:00:00Z', by: 'ci', migration: '000023_deployments', starts: 2, status: 'live' },
    { version: 'v1.0.0', commit: '', env: 'production', firstAt: '2026-12-11T09:00:00Z', lastAt: '2026-12-11T09:00:00Z', by: 'ci', migration: '000022_syscheck', starts: 1, status: 'previous' },
  ],
} })

function open(routes: Parameters<typeof server>[1] = {}, who: unknown = dev) {
  window.history.replaceState(null, '', '/deployments')
  const s = server('/api/v1/platform', { 'GET /auth/me': { body: who }, 'GET /deployments': deploys(), 'GET /dashboard': fail(500, 'server_error'), ...routes })
  render(<ConsoleApp />)
  return s
}

beforeEach(() => { vi.spyOn(window, 'scrollTo').mockImplementation(() => {}) })

test('the live version, its services and schema, and the release history', async () => {
  open()
  await screen.findByText('Production')
  expect(screen.getAllByText('v1.1.0').length).toBeGreaterThan(1)
  screen.getByText('abc1234')
  screen.getByText('applied')
  screen.getByText('Previous (rollback target)')
  expect(screen.queryByText(/Restart the worker/)).toBeNull()
})

test('API and worker on different versions, or the database behind: says so', async () => {
  open({ 'GET /deployments': deploys('v1.0.0', { version: 22, dirty: false, expected: 23, name: '000023_deployments' }) })
  await screen.findByText(/The API runs v1.1.0 but the worker runs v1.0.0/)
  screen.getByText('database 22, code 23')
})

test('only Owner and Developer; others see no menu item and no access', async () => {
  const s = open({}, me('support', 'console:view', 'health:view'))
  await screen.findByText('No access')
  expect(screen.queryByRole('link', { name: 'Deployments' })).toBeNull()
  expect(s.count('GET /deployments')).toBe(0)
})

test('a failed load can be retried', async () => {
  open({ 'GET /deployments': [fail(500, 'server_error'), deploys()] })
  await userEvent.click(await screen.findByRole('button', { name: 'Try again' }))
  await screen.findByText('Production')
})
