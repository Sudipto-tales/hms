import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, expect, test, vi } from 'vitest'
import { fail, server } from '../../../test/server.ts'
import ConsoleApp from '../ConsoleApp.tsx'

const me = (role: string, ...permissions: string[]) => ({ user: { id: 'u1', name: 'Asha Owner', email: 'o@example.com', role }, permissions })
const owner = me('owner', 'console:view', 'audit:export')
const viewer = me('viewer', 'console:view')
const row = (seq: number, over = {}) => ({ seq, at: '2026-12-12T09:00:00Z', userId: 'u2', by: 'Ravi Sen', action: 'platform.team.invited', targetType: 'platform_user', targetId: 'abcdef1234567890', ip: '10.0.0.1', details: { role: 'viewer' }, ...over })
const people = [{ id: 'u1', name: 'Asha Owner' }, { id: 'u2', name: 'Ravi Sen' }]
const page = (rows: object[], next = '') => ({ body: { rows, next, people } })

function open(routes: Parameters<typeof server>[1] = {}, who: unknown = owner) {
  window.history.replaceState(null, '', '/audit')
  const s = server('/api/v1/platform', { 'GET /auth/me': { body: who }, 'GET /audit': page([row(2), row(1, { by: '', userId: null, action: 'platform.login.failed', details: {} })]), ...routes })
  render(<ConsoleApp />)
  return s
}

beforeEach(() => { vi.spyOn(window, 'scrollTo').mockImplementation(() => {}) })

test('rows, newest first; the system has no name', async () => {
  open()
  const r = await screen.findByRole('row', { name: /Ravi Sen/ })
  within(r).getByText('platform.team.invited')
  within(r).getByText('platform_user abcdef12 · role: viewer')
  within(r).getByText('#2')
  within(screen.getByRole('row', { name: /platform.login.failed/ })).getByText('System')
  screen.getByText('2 events shown')
  expect(screen.queryByRole('button', { name: 'Show more' })).toBeNull()
})

test('filters ask the server; "to" before "from" shows its message', async () => {
  const s = open({
    'GET /audit?user=u2': page([row(2)]),
    'GET /audit?user=u2&action=platform.team.': page([row(2)]),
    'GET /audit?user=u2&action=platform.team.&from=2026-12-10': fail(422, 'invalid_input', 'Check the form.', { to: 'The end date is before the start.' }),
  })
  await screen.findByText('2 events shown')
  await userEvent.selectOptions(screen.getByLabelText('Person'), 'u2')
  await waitFor(() => expect(s.count('GET /audit?user=u2')).toBe(1))
  await userEvent.selectOptions(screen.getByLabelText('Event type'), 'platform.team.')
  await waitFor(() => expect(s.count('GET /audit?user=u2&action=platform.team.')).toBe(1))
  await userEvent.type(screen.getByLabelText('From date'), '2026-12-10')
  await screen.findByText('The end date is before the start.')
})

test('show more uses the cursor', async () => {
  const s = open({ 'GET /audit': page([row(3), row(2)], '123_2'), 'GET /audit?before=123_2': page([row(1)]) })
  await userEvent.click(await screen.findByRole('button', { name: 'Show more' }))
  await screen.findByText('3 events shown')
  expect(s.count('GET /audit?before=123_2')).toBe(1)
  expect(screen.queryByRole('button', { name: 'Show more' })).toBeNull()
})

test('export downloads the file once, even on a double click', async () => {
  const url = vi.fn(() => 'blob:x')
  vi.stubGlobal('URL', Object.assign(URL, { createObjectURL: url, revokeObjectURL: vi.fn() }))
  const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})
  const s = open({ 'GET /audit.csv': { body: 'Time (IST),By' } })
  const btn = await screen.findByRole('button', { name: 'Export CSV' })
  fireEvent.click(btn)
  fireEvent.click(btn) // before the first one is back
  await screen.findByText('Export ready')
  expect(s.count('GET /audit.csv')).toBe(1)
  expect(click).toHaveBeenCalledTimes(1)
})

test('a failed export says why', async () => {
  open({ 'GET /audit.csv': fail(500, 'server_error', 'Something went wrong') })
  await userEvent.click(await screen.findByRole('button', { name: 'Export CSV' }))
  await screen.findByText('Export failed')
})

test('viewers read the log but can’t export it', async () => {
  open({}, viewer)
  await screen.findByText('2 events shown')
  expect(screen.queryByRole('button', { name: 'Export CSV' })).toBeNull()
  screen.getByRole('link', { name: 'Audit Log' })
})

test('a failed load can be retried; nothing to show says so', async () => {
  const s = open({ 'GET /audit': [fail(500, 'server_error'), fail(500, 'server_error'), fail(500, 'server_error'), page([])] })
  await userEvent.click(await screen.findByRole('button', { name: 'Try again' }, { timeout: 4000 }))
  await screen.findByText('No events match.')
  expect(s.count('GET /audit')).toBe(4)
})
